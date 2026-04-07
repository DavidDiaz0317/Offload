package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/offloadml/offload/internal/api"
	"github.com/offloadml/offload/internal/artifacts"
	"github.com/offloadml/offload/internal/kube"
)

// Result captures command execution details uploaded with artifacts.
type Result struct {
	TaskID     string    `json:"task_id"`
	Command    []string  `json:"command"`
	ExitCode   int       `json:"exit_code"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	Error      string    `json:"error,omitempty"`
}

func envOrDefault(key, fallback string) string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	return v
}

func boolEnv(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func loadTaskFromEnv() (api.TaskSpec, error) {
	taskJSON := os.Getenv("OFFLOAD_TASK_SPEC")
	if taskJSON == "" {
		return api.TaskSpec{}, fmt.Errorf("OFFLOAD_TASK_SPEC is required")
	}

	var task api.TaskSpec
	if err := json.Unmarshal([]byte(taskJSON), &task); err != nil {
		return api.TaskSpec{}, fmt.Errorf("decode OFFLOAD_TASK_SPEC: %w", err)
	}
	task.Normalize()
	if err := task.Validate(); err != nil {
		return api.TaskSpec{}, fmt.Errorf("validate task spec: %w", err)
	}
	return task, nil
}

func uploadArtifacts(ctx context.Context, task api.TaskSpec) error {
	client, err := artifacts.NewClient(
		ctx,
		envOrDefault("MINIO_ENDPOINT", "minio.offload-system.svc.cluster.local:9000"),
		envOrDefault("MINIO_ACCESS_KEY", "offload"),
		envOrDefault("MINIO_SECRET_KEY", "offload-dev-minio"),
		boolEnv("MINIO_USE_SSL", false),
		envOrDefault("MINIO_BUCKET", task.Artifact.Bucket),
	)
	if err != nil {
		return fmt.Errorf("create minio artifacts client: %w", err)
	}

	if err := client.UploadDir(ctx, task.Artifact.Path, artifactPrefixForPod(task)); err != nil {
		return fmt.Errorf("upload artifact directory: %w", err)
	}
	return nil
}

func artifactPrefixForPod(task api.TaskSpec) string {
	prefix := task.Artifact.Prefix
	if task.Mode != api.ModeStatefulSet {
		return prefix
	}

	host := strings.TrimSpace(envOrDefault("OFFLOAD_POD_NAME", os.Getenv("HOSTNAME")))
	ordinal := ""
	if idx := strings.LastIndex(host, "-"); idx >= 0 && idx < len(host)-1 {
		ordinal = host[idx+1:]
	}
	if ordinal == "" {
		return prefix
	}
	return path.Join(strings.TrimSuffix(prefix, "/"), "replicas", ordinal) + "/"
}

func writeResultFile(task api.TaskSpec, result Result) error {
	resultPath := filepath.Join(task.Artifact.Path, "result.json")
	resultBytes, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal result: %w", err)
	}
	if err := os.WriteFile(resultPath, resultBytes, 0o644); err != nil {
		return fmt.Errorf("write result file: %w", err)
	}
	return nil
}

// Run executes the runner operation.
func Run(ctx context.Context) error {
	mode := envOrDefault("OFFLOAD_RUNNER_MODE", "execute")
	switch mode {
	case "upload":
		return runUploadMode(ctx)
	default:
		return runExecuteMode(ctx)
	}
}

func runExecuteMode(ctx context.Context) error {
	task, err := loadTaskFromEnv()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(task.Artifact.Path, 0o755); err != nil {
		return fmt.Errorf("create artifact dir: %w", err)
	}

	cmd := exec.CommandContext(ctx, task.Command[0], task.Command[1:]...)
	cmd.Env = os.Environ()
	for k, v := range task.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = io.MultiWriter(os.Stdout, &stdout)
	cmd.Stderr = io.MultiWriter(os.Stderr, &stderr)

	result := Result{
		TaskID:    task.ID,
		Command:   task.Command,
		StartedAt: time.Now().UTC(),
	}

	runErr := cmd.Run()
	result.FinishedAt = time.Now().UTC()
	result.ExitCode = 0
	if runErr != nil {
		result.ExitCode = 1
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
		}
		result.Error = runErr.Error()
	}

	if err := writeResultFile(task, result); err != nil {
		return err
	}
	if err := uploadArtifacts(ctx, task); err != nil {
		return err
	}

	if runErr != nil {
		return fmt.Errorf("task command failed: %w", runErr)
	}
	return nil
}

func runUploadMode(ctx context.Context) error {
	task, err := loadTaskFromEnv()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(task.Artifact.Path, 0o755); err != nil {
		return fmt.Errorf("create artifact dir: %w", err)
	}

	podName := envOrDefault("OFFLOAD_POD_NAME", os.Getenv("HOSTNAME"))
	namespace := envOrDefault("OFFLOAD_POD_NAMESPACE", task.Namespace)
	targetContainer := envOrDefault("OFFLOAD_TARGET_CONTAINER", "workload")

	exitCode, start, finished, exitErr := waitForContainerTermination(ctx, namespace, podName, targetContainer)
	result := Result{
		TaskID:     task.ID,
		Command:    task.CmdOverride,
		ExitCode:   exitCode,
		StartedAt:  start,
		FinishedAt: finished,
	}
	if len(result.Command) == 0 {
		result.Command = task.Command
	}
	if exitErr != nil {
		result.Error = exitErr.Error()
	}

	if err := writeResultFile(task, result); err != nil {
		return err
	}
	if err := uploadArtifacts(ctx, task); err != nil {
		return err
	}

	if exitErr != nil {
		return exitErr
	}
	if exitCode != 0 {
		return fmt.Errorf("workload container exited with code %d", exitCode)
	}
	return nil
}

func waitForContainerTermination(parent context.Context, namespace, podName, containerName string) (int, time.Time, time.Time, error) {
	if podName == "" {
		return 1, time.Now().UTC(), time.Now().UTC(), fmt.Errorf("pod name is required in upload mode")
	}
	if namespace == "" {
		return 1, time.Now().UTC(), time.Now().UTC(), fmt.Errorf("namespace is required in upload mode")
	}

	clientset, _, err := kube.InClusterClientset()
	if err != nil {
		now := time.Now().UTC()
		return 1, now, now, fmt.Errorf("load in-cluster client: %w", err)
	}

	start := time.Now().UTC()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-parent.Done():
			now := time.Now().UTC()
			return 1, start, now, fmt.Errorf("wait for workload termination canceled: %w", parent.Err())
		case <-ticker.C:
			pod, err := clientset.CoreV1().Pods(namespace).Get(parent, podName, metav1.GetOptions{})
			if err != nil {
				return 1, start, time.Now().UTC(), fmt.Errorf("get pod %s: %w", podName, err)
			}
			code, s, f, done, waitErr := extractContainerTermination(pod, containerName)
			if waitErr != nil {
				return code, s, f, waitErr
			}
			if done {
				return code, s, f, nil
			}
		}
	}
}

func extractContainerTermination(pod *corev1.Pod, containerName string) (int, time.Time, time.Time, bool, error) {
	if code, started, finished, done, err := extractContainerTerminationFromStatuses(pod.Status.ContainerStatuses, containerName); done || err != nil {
		return code, started, finished, done, err
	}
	return extractContainerTerminationFromStatuses(pod.Status.InitContainerStatuses, containerName)
}

func extractContainerTerminationFromStatuses(statuses []corev1.ContainerStatus, containerName string) (int, time.Time, time.Time, bool, error) {
	for _, st := range statuses {
		if st.Name != containerName {
			continue
		}

		started := time.Now().UTC()
		finished := time.Now().UTC()
		if st.State.Terminated != nil {
			if !st.State.Terminated.StartedAt.IsZero() {
				started = st.State.Terminated.StartedAt.Time.UTC()
			}
			if !st.State.Terminated.FinishedAt.IsZero() {
				finished = st.State.Terminated.FinishedAt.Time.UTC()
			}
			if st.State.Terminated.ExitCode != 0 {
				return int(st.State.Terminated.ExitCode), started, finished, true, fmt.Errorf("workload container %s exited with code %d: %s", containerName, st.State.Terminated.ExitCode, st.State.Terminated.Message)
			}
			return int(st.State.Terminated.ExitCode), started, finished, true, nil
		}

		if st.LastTerminationState.Terminated != nil && !st.Ready {
			if !st.LastTerminationState.Terminated.StartedAt.IsZero() {
				started = st.LastTerminationState.Terminated.StartedAt.Time.UTC()
			}
			if !st.LastTerminationState.Terminated.FinishedAt.IsZero() {
				finished = st.LastTerminationState.Terminated.FinishedAt.Time.UTC()
			}
			if st.LastTerminationState.Terminated.ExitCode != 0 {
				return int(st.LastTerminationState.Terminated.ExitCode), started, finished, true, fmt.Errorf("workload container %s exited with code %d: %s", containerName, st.LastTerminationState.Terminated.ExitCode, st.LastTerminationState.Terminated.Message)
			}
			return int(st.LastTerminationState.Terminated.ExitCode), started, finished, true, nil
		}

		if st.State.Running != nil && !st.State.Running.StartedAt.IsZero() {
			started = st.State.Running.StartedAt.Time.UTC()
		}
		return 0, started, time.Time{}, false, nil
	}
	return 0, time.Now().UTC(), time.Time{}, false, nil
}
