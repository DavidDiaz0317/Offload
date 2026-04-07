package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"path"
	"strconv"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/offloadml/offload/internal/api"
	"github.com/offloadml/offload/internal/artifacts"
	"github.com/offloadml/offload/internal/kube"
	"github.com/offloadml/offload/internal/queue"
)

// Service coordinates queue consumption and workload execution.
type Service struct {
	cfg       Config
	queue     *queue.Client
	clientset *kubernetes.Clientset
}

func NewService(cfg Config) (*Service, error) {
	queueClient := queue.NewClient(cfg.RedisAddr, cfg.RedisPassword)
	if err := queueClient.Ping(context.Background()); err != nil {
		return nil, err
	}
	clientset, _, err := kube.InClusterClientset()
	if err != nil {
		return nil, err
	}
	return &Service{cfg: cfg, queue: queueClient, clientset: clientset}, nil
}

func (s *Service) Close() error {
	return s.queue.Close()
}

// Run starts the consume/process loop.
func (s *Service) Run(ctx context.Context) error {
	poll := time.Duration(s.cfg.PollSeconds) * time.Second
	if poll <= 0 {
		poll = 5 * time.Second
	}

	if err := s.recoverProcessingQueue(ctx); err != nil {
		log.Printf("processing recovery error: %v", err)
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		payload, err := s.queue.NextPendingTask(ctx, poll)
		if err != nil {
			log.Printf("queue consume error: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		if payload == "" {
			continue
		}

		if err := s.handlePayload(ctx, payload); err != nil {
			log.Printf("task handling error: %v", err)
		}
	}
}

func (s *Service) recoverProcessingQueue(ctx context.Context) error {
	payloads, err := s.queue.ListProcessingPayloads(ctx)
	if err != nil {
		return err
	}
	if len(payloads) == 0 {
		return nil
	}

	for _, payload := range payloads {
		var task api.TaskSpec
		if err := json.Unmarshal([]byte(payload), &task); err != nil {
			continue
		}
		task.Normalize()
		fields := map[string]any{
			"state":   api.StateQueued,
			"message": "controller restart detected; task requeued from processing",
		}
		if task.Source == api.SourceBuild {
			fields["build_message"] = fields["message"]
		}
		_ = s.queue.UpdateTaskStatus(ctx, task.ID, fields)
	}

	count, err := s.queue.RecoverProcessingQueue(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		log.Printf("requeued %d in-flight task(s) from processing", count)
	}
	return nil
}

func (s *Service) handlePayload(ctx context.Context, payload string) error {
	var task api.TaskSpec
	if err := json.Unmarshal([]byte(payload), &task); err != nil {
		_ = s.queue.AckProcessing(ctx, payload)
		return fmt.Errorf("decode task payload: %w", err)
	}

	task.Normalize()
	if err := task.Validate(); err != nil {
		_ = s.queue.UpdateTaskStatus(ctx, task.ID, map[string]any{
			"state":       api.StateFailed,
			"message":     "invalid task payload: " + err.Error(),
			"finished_at": time.Now().UTC().Format(time.RFC3339),
		})
		_ = s.queue.AckProcessing(ctx, payload)
		return fmt.Errorf("invalid task payload: %w", err)
	}

	attemptPrev, err := s.queue.GetAttempt(ctx, task.ID)
	if err != nil {
		_ = s.queue.AckProcessing(ctx, payload)
		return fmt.Errorf("read task attempt: %w", err)
	}
	attempt := attemptPrev + 1
	startedAt := time.Now().UTC().Format(time.RFC3339)

	runtimeImage := task.Image
	if task.Source == api.SourceCommand {
		runtimeImage = s.cfg.RunnerImage
	}

	if err := s.queue.UpdateTaskStatus(ctx, task.ID, map[string]any{
		"state":         api.StateCreating,
		"attempt":       strconv.Itoa(attempt),
		"max_retries":   strconv.Itoa(task.MaxRetries),
		"message":       "creating workload",
		"started_at":    startedAt,
		"source":        string(task.Source),
		"runtime_image": runtimeImage,
	}); err != nil {
		_ = s.queue.AckProcessing(ctx, payload)
		return fmt.Errorf("update status creating: %w", err)
	}

	runnerCfg := kube.RunnerConfig{
		Image:       s.cfg.RunnerImage,
		MinIOURL:    s.cfg.MinIOEndpoint,
		MinIOAccess: s.cfg.MinIOAccessKey,
		MinIOSecret: s.cfg.MinIOSecretKey,
		MinIOBucket: s.cfg.MinIOBucket,
	}

	taskSpecJSONBytes, err := json.Marshal(task)
	if err != nil {
		_ = s.queue.AckProcessing(ctx, payload)
		return fmt.Errorf("marshal task for runner env: %w", err)
	}
	taskSpecJSON := string(taskSpecJSONBytes)

	if task.Source == api.SourceBuild {
		if task.Build == nil {
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("build source task missing build config"))
		}
		buildJob := kube.BuildKanikoJob(task, attempt, s.cfg.KanikoImage, runnerCfg)

		if _, err := s.clientset.BatchV1().Jobs(task.Namespace).Create(ctx, buildJob, metav1.CreateOptions{}); err != nil {
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("create build job: %w", err))
		}

		if err := s.queue.UpdateTaskStatus(ctx, task.ID, map[string]any{
			"state":            api.StateBuilding,
			"build_k8s_kind":   "Job",
			"build_k8s_name":   buildJob.Name,
			"build_message":    "building runtime image",
			"build_started_at": time.Now().UTC().Format(time.RFC3339),
			"runtime_image":    task.Build.DestinationImage,
		}); err != nil {
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("update building status: %w", err))
		}

		buildPodName, err := s.waitJobCompletion(ctx, task.Namespace, buildJob.Name, s.cfg.BuildJobTimeout)
		if err != nil {
			_ = s.uploadBuildLog(ctx, task, buildPodName)
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("build failed: %w", err))
		}
		_ = s.uploadBuildLog(ctx, task, buildPodName)

		runtimeImage = task.Build.DestinationImage
		if err := s.queue.UpdateTaskStatus(ctx, task.ID, map[string]any{
			"state":             api.StateCreating,
			"message":           "build complete, creating runtime workload",
			"build_message":     "build completed",
			"build_finished_at": time.Now().UTC().Format(time.RFC3339),
			"runtime_image":     runtimeImage,
		}); err != nil {
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("update build completion status: %w", err))
		}
	}

	var k8sKind string
	var k8sName string
	var podName string

	switch task.Mode {
	case api.ModeJob:
		k8sKind = "Job"
		var job *batchv1.Job
		if task.Source == api.SourceCommand {
			job = kube.BuildJob(task, attempt, taskSpecJSON, runnerCfg)
		} else {
			job = kube.BuildImageJob(task, attempt, runtimeImage, taskSpecJSON, runnerCfg)
		}
		k8sName = job.Name
		if _, err := s.clientset.BatchV1().Jobs(task.Namespace).Create(ctx, job, metav1.CreateOptions{}); err != nil {
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("create job: %w", err))
		}

		if err := s.queue.UpdateTaskStatus(ctx, task.ID, map[string]any{
			"state":         api.StateRunning,
			"k8s_kind":      k8sKind,
			"k8s_name":      k8sName,
			"message":       "job running",
			"runtime_image": runtimeImage,
		}); err != nil {
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("update running status: %w", err))
		}

		podName, err = s.waitJobCompletion(ctx, task.Namespace, job.Name, s.cfg.JobTimeout)
		if err != nil {
			return s.handleFailure(ctx, payload, task, attempt, err)
		}

	case api.ModeStatefulSet:
		k8sKind = "StatefulSet"
		svc := kube.BuildStatefulSetService(task, attempt)
		k8sName = svc.Name
		if _, err := s.clientset.CoreV1().Services(task.Namespace).Create(ctx, svc, metav1.CreateOptions{}); err != nil && !kerrors.IsAlreadyExists(err) {
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("create statefulset service: %w", err))
		}

		if task.Source == api.SourceCommand {
			stsObj := kube.BuildStatefulSet(task, attempt, taskSpecJSON, runnerCfg)
			k8sName = stsObj.Name
			if _, err := s.clientset.AppsV1().StatefulSets(task.Namespace).Create(ctx, stsObj, metav1.CreateOptions{}); err != nil {
				return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("create statefulset: %w", err))
			}
		} else {
			stsObj := kube.BuildImageStatefulSet(task, attempt, runtimeImage, taskSpecJSON, runnerCfg)
			k8sName = stsObj.Name
			if _, err := s.clientset.AppsV1().StatefulSets(task.Namespace).Create(ctx, stsObj, metav1.CreateOptions{}); err != nil {
				return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("create statefulset: %w", err))
			}
		}

		if err := s.queue.UpdateTaskStatus(ctx, task.ID, map[string]any{
			"state":         api.StateRunning,
			"k8s_kind":      k8sKind,
			"k8s_name":      k8sName,
			"message":       "statefulset provisioning",
			"runtime_image": runtimeImage,
		}); err != nil {
			return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("update running status: %w", err))
		}

		podName, err = s.waitStatefulSetReady(ctx, task.Namespace, k8sName)
		if err != nil {
			return s.handleFailure(ctx, payload, task, attempt, err)
		}

	default:
		return s.handleFailure(ctx, payload, task, attempt, fmt.Errorf("unsupported task mode: %s", task.Mode))
	}

	if err := s.queue.UpdateTaskStatus(ctx, task.ID, map[string]any{
		"state":         api.StateSucceeded,
		"k8s_kind":      k8sKind,
		"k8s_name":      k8sName,
		"pod_name":      podName,
		"message":       "task completed",
		"finished_at":   time.Now().UTC().Format(time.RFC3339),
		"runtime_image": runtimeImage,
	}); err != nil {
		_ = s.queue.AckProcessing(ctx, payload)
		return fmt.Errorf("update succeeded status: %w", err)
	}

	if err := s.queue.AckProcessing(ctx, payload); err != nil {
		return err
	}
	return nil
}

func (s *Service) handleFailure(ctx context.Context, payload string, task api.TaskSpec, attempt int, cause error) error {
	message := cause.Error()
	if attempt <= task.MaxRetries {
		fields := map[string]any{
			"state":   api.StateQueued,
			"message": fmt.Sprintf("attempt %d failed, retrying: %s", attempt, message),
		}
		if task.Source == api.SourceBuild {
			fields["build_message"] = fields["message"]
		}
		if err := s.queue.UpdateTaskStatus(ctx, task.ID, fields); err != nil {
			_ = s.queue.AckProcessing(ctx, payload)
			return fmt.Errorf("update retry status: %w", err)
		}
		if err := s.queue.RequeuePayload(ctx, payload); err != nil {
			return fmt.Errorf("requeue payload: %w", err)
		}
		return fmt.Errorf("retry scheduled: %w", cause)
	}

	fields := map[string]any{
		"state":       api.StateFailed,
		"message":     fmt.Sprintf("attempt %d failed: %s", attempt, message),
		"finished_at": time.Now().UTC().Format(time.RFC3339),
	}
	if task.Source == api.SourceBuild {
		fields["build_message"] = fields["message"]
		fields["build_finished_at"] = time.Now().UTC().Format(time.RFC3339)
	}
	if err := s.queue.UpdateTaskStatus(ctx, task.ID, fields); err != nil {
		_ = s.queue.AckProcessing(ctx, payload)
		return fmt.Errorf("update failed status: %w", err)
	}

	if err := s.queue.AckProcessing(ctx, payload); err != nil {
		return err
	}

	return fmt.Errorf("task failed permanently: %w", cause)
}

func (s *Service) waitJobCompletion(parent context.Context, namespace, jobName string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 2 * time.Hour
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()

	podName := ""

	for {
		select {
		case <-ctx.Done():
			return podName, fmt.Errorf("wait for job completion timed out: %w", ctx.Err())
		case <-ticker.C:
			job, err := s.clientset.BatchV1().Jobs(namespace).Get(ctx, jobName, metav1.GetOptions{})
			if err != nil {
				return podName, fmt.Errorf("get job %s: %w", jobName, err)
			}
			if name := s.findPodForJob(ctx, namespace, jobName); name != "" {
				podName = name
			}
			if isJobSucceeded(job) {
				return podName, nil
			}
			if isJobFailed(job) {
				return podName, fmt.Errorf("job %s failed", jobName)
			}
		}
	}
}

func (s *Service) uploadBuildLog(ctx context.Context, task api.TaskSpec, podName string) error {
	if podName == "" {
		return nil
	}

	logReq := s.clientset.CoreV1().Pods(task.Namespace).GetLogs(podName, &corev1.PodLogOptions{Container: "kaniko"})
	stream, err := logReq.Stream(ctx)
	if err != nil {
		return fmt.Errorf("open build log stream: %w", err)
	}
	defer stream.Close()

	data, err := io.ReadAll(stream)
	if err != nil {
		return fmt.Errorf("read build log stream: %w", err)
	}

	client, err := artifacts.NewClient(ctx, s.cfg.MinIOEndpoint, s.cfg.MinIOAccessKey, s.cfg.MinIOSecretKey, false, s.cfg.MinIOBucket)
	if err != nil {
		return err
	}

	objectName := path.Join(task.Artifact.Prefix, "logs", "build.log")
	if err := client.UploadFile(ctx, objectName, bytes.NewReader(data), int64(len(data))); err != nil {
		return err
	}
	return nil
}

func isJobSucceeded(job *batchv1.Job) bool {
	return job.Status.Succeeded > 0
}

func isJobFailed(job *batchv1.Job) bool {
	if job.Status.Failed > 0 {
		return true
	}
	for _, cond := range job.Status.Conditions {
		if cond.Type == batchv1.JobFailed && cond.Status == "True" {
			return true
		}
	}
	return false
}

func (s *Service) waitStatefulSetReady(parent context.Context, namespace, stsName string) (string, error) {
	timeout := s.cfg.JobTimeout
	if timeout <= 0 {
		timeout = 2 * time.Hour
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("wait for statefulset ready timed out: %w", ctx.Err())
		case <-ticker.C:
			sts, err := s.clientset.AppsV1().StatefulSets(namespace).Get(ctx, stsName, metav1.GetOptions{})
			if err != nil {
				return "", fmt.Errorf("get statefulset %s: %w", stsName, err)
			}
			if sts.Spec.Replicas != nil && sts.Status.ReadyReplicas >= *sts.Spec.Replicas {
				pods, err := kube.PodsByTaskIDAndPhase(ctx, s.clientset, namespace, sts.Labels["offload/task-id"], "run")
				if err == nil && len(pods) > 0 {
					return pods[0].Name, nil
				}
				return "", nil
			}
		}
	}
}

func (s *Service) findPodForJob(ctx context.Context, namespace, jobName string) string {
	pods, err := s.clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: "job-name=" + jobName})
	if err != nil || len(pods.Items) == 0 {
		return ""
	}
	return pods.Items[0].Name
}
