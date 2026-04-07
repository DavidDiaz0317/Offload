package kube

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/offloadml/offload/internal/api"
)

const (
	containerRunner   = "runner"
	containerWorkload = "workload"
	containerUploader = "uploader"
	containerKaniko   = "kaniko"
	containerHold     = "hold"
	phaseBuild        = "build"
	phaseRun          = "run"
	offloadWorkloadSA = "offload-workload"
	minioClientImage  = "minio/mc:RELEASE.2024-10-08T09-37-26Z"
	pauseImage        = "registry.k8s.io/pause:3.9"
)

var invalidNameChars = regexp.MustCompile(`[^a-z0-9-]`)

// RunnerConfig captures runtime environment values injected into runner workloads.
type RunnerConfig struct {
	Image       string
	MinIOURL    string
	MinIOAccess string
	MinIOSecret string
	MinIOBucket string
}

func sanitizeName(s string) string {
	s = strings.ToLower(s)
	s = invalidNameChars.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "offload"
	}
	return s
}

func boundedName(name string) string {
	if len(name) <= 63 {
		return name
	}
	return strings.Trim(name[:63], "-")
}

func workloadName(mode api.Mode, taskID string, attempt int) string {
	id := sanitizeName(taskID)
	suffix := fmt.Sprintf("-a%d", attempt)
	switch mode {
	case api.ModeStatefulSet:
		return boundedName("offload-sts-" + id + suffix)
	default:
		return boundedName("offload-job-" + id + suffix)
	}
}

func buildName(taskID string, attempt int) string {
	return boundedName(fmt.Sprintf("offload-build-%s-a%d", sanitizeName(taskID), attempt))
}

func labels(taskID string, mode api.Mode, attempt int, phase string) map[string]string {
	out := map[string]string{
		"app":             "offload",
		"offload/task-id": taskID,
		"offload/mode":    string(mode),
		"offload/attempt": fmt.Sprintf("%d", attempt),
	}
	if phase != "" {
		out["offload/phase"] = phase
	}
	return out
}

func toResourceRequirements(res api.Resources) corev1.ResourceRequirements {
	reqs := corev1.ResourceList{}
	limits := corev1.ResourceList{}
	if res.CPU != "" {
		q, err := resource.ParseQuantity(res.CPU)
		if err == nil {
			reqs[corev1.ResourceCPU] = q
			limits[corev1.ResourceCPU] = q
		}
	}
	if res.Memory != "" {
		q, err := resource.ParseQuantity(res.Memory)
		if err == nil {
			reqs[corev1.ResourceMemory] = q
			limits[corev1.ResourceMemory] = q
		}
	}
	return corev1.ResourceRequirements{Requests: reqs, Limits: limits}
}

func taskEnv(env map[string]string) []corev1.EnvVar {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]corev1.EnvVar, 0, len(keys))
	for _, k := range keys {
		out = append(out, corev1.EnvVar{Name: k, Value: env[k]})
	}
	return out
}

func runnerTaskEnv(taskSpecJSON string, rcfg RunnerConfig) []corev1.EnvVar {
	return []corev1.EnvVar{
		{Name: "OFFLOAD_TASK_SPEC", Value: taskSpecJSON},
		{Name: "MINIO_ENDPOINT", Value: rcfg.MinIOURL},
		{Name: "MINIO_ACCESS_KEY", Value: rcfg.MinIOAccess},
		{Name: "MINIO_SECRET_KEY", Value: rcfg.MinIOSecret},
		{Name: "MINIO_BUCKET", Value: rcfg.MinIOBucket},
		{Name: "MINIO_USE_SSL", Value: "false"},
	}
}

func uploaderEnv(taskSpecJSON string, rcfg RunnerConfig) []corev1.EnvVar {
	env := runnerTaskEnv(taskSpecJSON, rcfg)
	env = append(env,
		corev1.EnvVar{Name: "OFFLOAD_RUNNER_MODE", Value: "upload"},
		corev1.EnvVar{Name: "OFFLOAD_TARGET_CONTAINER", Value: containerWorkload},
		corev1.EnvVar{
			Name: "OFFLOAD_POD_NAME",
			ValueFrom: &corev1.EnvVarSource{
				FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.name"},
			},
		},
		corev1.EnvVar{
			Name: "OFFLOAD_POD_NAMESPACE",
			ValueFrom: &corev1.EnvVarSource{
				FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.namespace"},
			},
		},
	)
	return env
}

func runtimeVolumeAndMount() ([]corev1.Volume, []corev1.VolumeMount) {
	volumes := []corev1.Volume{
		{
			Name: "artifacts",
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		},
	}
	mounts := []corev1.VolumeMount{
		{
			Name:      "artifacts",
			MountPath: "/offload/artifacts",
		},
	}
	return volumes, mounts
}

func holdContainer() corev1.Container {
	return corev1.Container{
		Name:  containerHold,
		Image: pauseImage,
	}
}

// BuildJob creates a batch Job for command-source tasks.
func BuildJob(task api.TaskSpec, attempt int, taskSpecJSON string, rcfg RunnerConfig) *batchv1.Job {
	name := workloadName(api.ModeJob, task.ID, attempt)
	lbls := labels(task.ID, api.ModeJob, attempt, phaseRun)
	zero := int32(0)

	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: task.Namespace,
			Labels:    lbls,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit: &zero,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: lbls},
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers: []corev1.Container{{
						Name:      containerRunner,
						Image:     rcfg.Image,
						Resources: toResourceRequirements(task.Resources),
						Env:       runnerTaskEnv(taskSpecJSON, rcfg),
					}},
				},
			},
		},
	}
}

// BuildImageJob creates a runtime Job for image/build source tasks.
func BuildImageJob(task api.TaskSpec, attempt int, runtimeImage, taskSpecJSON string, rcfg RunnerConfig) *batchv1.Job {
	name := workloadName(api.ModeJob, task.ID, attempt)
	lbls := labels(task.ID, api.ModeJob, attempt, phaseRun)
	zero := int32(0)
	volumes, mounts := runtimeVolumeAndMount()

	workload := corev1.Container{
		Name:         containerWorkload,
		Image:        runtimeImage,
		Resources:    toResourceRequirements(task.Resources),
		Env:          taskEnv(task.Env),
		VolumeMounts: mounts,
	}
	if len(task.CmdOverride) > 0 {
		workload.Command = task.CmdOverride
	}

	uploader := corev1.Container{
		Name:         containerUploader,
		Image:        rcfg.Image,
		Env:          uploaderEnv(taskSpecJSON, rcfg),
		VolumeMounts: mounts,
	}

	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: task.Namespace,
			Labels:    lbls,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit: &zero,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: lbls},
				Spec: corev1.PodSpec{
					ServiceAccountName: offloadWorkloadSA,
					RestartPolicy:      corev1.RestartPolicyNever,
					Volumes:            volumes,
					Containers:         []corev1.Container{workload, uploader},
				},
			},
		},
	}
}

// BuildKanikoJob creates a Job that downloads build context from MinIO and builds an image.
func BuildKanikoJob(task api.TaskSpec, attempt int, kanikoImage string, rcfg RunnerConfig) *batchv1.Job {
	name := buildName(task.ID, attempt)
	lbls := labels(task.ID, task.Mode, attempt, phaseBuild)
	zero := int32(0)

	initScript := "set -euo pipefail; " +
		"mc alias set offload http://${MINIO_ENDPOINT} ${MINIO_ACCESS_KEY} ${MINIO_SECRET_KEY}; " +
		"mc cp offload/${MINIO_BUCKET}/${OFFLOAD_CONTEXT_OBJECT} /workspace/context.tar.gz"

	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: task.Namespace,
			Labels:    lbls,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit: &zero,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: lbls},
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Volumes: []corev1.Volume{
						{
							Name: "workspace",
							VolumeSource: corev1.VolumeSource{
								EmptyDir: &corev1.EmptyDirVolumeSource{},
							},
						},
					},
					InitContainers: []corev1.Container{
						{
							Name:    "context-fetch",
							Image:   minioClientImage,
							Command: []string{"sh", "-lc", initScript},
							Env: []corev1.EnvVar{
								{Name: "MINIO_ENDPOINT", Value: rcfg.MinIOURL},
								{Name: "MINIO_ACCESS_KEY", Value: rcfg.MinIOAccess},
								{Name: "MINIO_SECRET_KEY", Value: rcfg.MinIOSecret},
								{Name: "MINIO_BUCKET", Value: rcfg.MinIOBucket},
								{Name: "OFFLOAD_CONTEXT_OBJECT", Value: task.Build.ContextObject},
							},
							VolumeMounts: []corev1.VolumeMount{
								{Name: "workspace", MountPath: "/workspace"},
							},
						},
					},
					Containers: []corev1.Container{
						{
							Name:  containerKaniko,
							Image: kanikoImage,
							Args: []string{
								"--dockerfile=" + task.Build.Dockerfile,
								"--context=tar:///workspace/context.tar.gz",
								"--destination=" + task.Build.DestinationImage,
								"--insecure",
								"--skip-tls-verify",
								"--insecure-pull",
							},
							VolumeMounts: []corev1.VolumeMount{
								{Name: "workspace", MountPath: "/workspace"},
							},
						},
					},
				},
			},
		},
	}
}

// BuildStatefulSetService creates the headless service required by StatefulSet.
func BuildStatefulSetService(task api.TaskSpec, attempt int) *corev1.Service {
	name := boundedName("offload-sts-" + sanitizeName(task.ID) + fmt.Sprintf("-a%d", attempt))
	lbls := labels(task.ID, api.ModeStatefulSet, attempt, phaseRun)
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: task.Namespace,
			Labels:    lbls,
		},
		Spec: corev1.ServiceSpec{
			ClusterIP: "None",
			Selector:  lbls,
		},
	}
}

// BuildStatefulSet creates a StatefulSet for command-source tasks.
func BuildStatefulSet(task api.TaskSpec, attempt int, taskSpecJSON string, rcfg RunnerConfig) *appsv1.StatefulSet {
	name := workloadName(api.ModeStatefulSet, task.ID, attempt)
	lbls := labels(task.ID, api.ModeStatefulSet, attempt, phaseRun)
	volumes, mounts := runtimeVolumeAndMount()

	runner := corev1.Container{
		Name:         containerRunner,
		Image:        rcfg.Image,
		Resources:    toResourceRequirements(task.Resources),
		Env:          runnerTaskEnv(taskSpecJSON, rcfg),
		VolumeMounts: mounts,
	}

	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: task.Namespace,
			Labels:    lbls,
		},
		Spec: appsv1.StatefulSetSpec{
			ServiceName: name,
			Replicas:    &task.Replicas,
			Selector:    &metav1.LabelSelector{MatchLabels: lbls},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: lbls},
				Spec: corev1.PodSpec{
					Volumes:        volumes,
					InitContainers: []corev1.Container{runner},
					Containers:     []corev1.Container{holdContainer()},
				},
			},
		},
	}
}

// BuildImageStatefulSet creates a StatefulSet for image/build source tasks.
func BuildImageStatefulSet(task api.TaskSpec, attempt int, runtimeImage, taskSpecJSON string, rcfg RunnerConfig) *appsv1.StatefulSet {
	name := workloadName(api.ModeStatefulSet, task.ID, attempt)
	lbls := labels(task.ID, api.ModeStatefulSet, attempt, phaseRun)
	volumes, mounts := runtimeVolumeAndMount()

	workload := corev1.Container{
		Name:         containerWorkload,
		Image:        runtimeImage,
		Resources:    toResourceRequirements(task.Resources),
		Env:          taskEnv(task.Env),
		VolumeMounts: mounts,
	}
	if len(task.CmdOverride) > 0 {
		workload.Command = task.CmdOverride
	}

	uploader := corev1.Container{
		Name:         containerUploader,
		Image:        rcfg.Image,
		Env:          uploaderEnv(taskSpecJSON, rcfg),
		VolumeMounts: mounts,
	}

	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: task.Namespace,
			Labels:    lbls,
		},
		Spec: appsv1.StatefulSetSpec{
			ServiceName: name,
			Replicas:    &task.Replicas,
			Selector:    &metav1.LabelSelector{MatchLabels: lbls},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: lbls},
				Spec: corev1.PodSpec{
					ServiceAccountName: offloadWorkloadSA,
					Volumes:            volumes,
					InitContainers:     []corev1.Container{workload, uploader},
					Containers:         []corev1.Container{holdContainer()},
				},
			},
		},
	}
}

func WorkloadName(mode api.Mode, taskID string, attempt int) string {
	return workloadName(mode, taskID, attempt)
}
