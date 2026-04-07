package kube

import (
	"strings"
	"testing"

	"github.com/offloadml/offload/internal/api"
)

func baseTask() api.TaskSpec {
	task := api.TaskSpec{
		ID:         "tsk-123",
		Source:     api.SourceCommand,
		Mode:       api.ModeJob,
		Namespace:  "offload-system",
		Command:    []string{"sh", "-lc", "echo ok"},
		Resources:  api.Resources{CPU: "250m", Memory: "256Mi"},
		MaxRetries: 2,
		Artifact:   api.ArtifactSpec{Bucket: "offload-artifacts", Prefix: "tasks/tsk-123/", Path: "/offload/artifacts"},
	}
	task.Normalize()
	return task
}

func TestBuildJobSetsLabelsAndName(t *testing.T) {
	task := baseTask()

	job := BuildJob(task, 1, "{}", RunnerConfig{Image: "ghcr.io/offloadml/runner:mvp"})
	if job.Name == "" {
		t.Fatalf("expected job name")
	}
	if got := job.Labels["offload/task-id"]; got != task.ID {
		t.Fatalf("unexpected task label %q", got)
	}
	if got := job.Labels["offload/phase"]; got != "run" {
		t.Fatalf("unexpected phase label %q", got)
	}
	if got := job.Spec.Template.Spec.Containers[0].Name; got != "runner" {
		t.Fatalf("unexpected container name %q", got)
	}
}

func TestBuildKanikoJob(t *testing.T) {
	task := baseTask()
	task.Source = api.SourceBuild
	task.Build = &api.BuildSpec{
		ContextObject:    "tasks/tsk-123/inputs/context.tar.gz",
		Dockerfile:       "Dockerfile",
		DestinationImage: "10.0.0.10:32000/offload-jobs/tsk-123:latest",
	}

	job := BuildKanikoJob(task, 2, "gcr.io/kaniko-project/executor:v1.23.2-debug", RunnerConfig{
		MinIOURL:    "minio.offload-system.svc.cluster.local:9000",
		MinIOAccess: "offload",
		MinIOSecret: "offload-dev-minio",
		MinIOBucket: "offload-artifacts",
	})
	if got := job.Labels["offload/phase"]; got != "build" {
		t.Fatalf("unexpected phase label %q", got)
	}
	if got := job.Spec.Template.Spec.Containers[0].Name; got != "kaniko" {
		t.Fatalf("unexpected build container %q", got)
	}
	args := strings.Join(job.Spec.Template.Spec.Containers[0].Args, " ")
	if !strings.Contains(args, "--destination="+task.Build.DestinationImage) {
		t.Fatalf("expected destination image arg, got %s", args)
	}
}

func TestBuildImageJobContainers(t *testing.T) {
	task := baseTask()
	task.Source = api.SourceImage
	task.Image = "10.0.0.10:32000/offload-jobs/tsk-123:latest"
	task.Command = nil
	task.CmdOverride = []string{"sh", "-lc", "echo hi"}

	job := BuildImageJob(task, 1, task.Image, "{}", RunnerConfig{
		Image:       "offload-runner:mvp",
		MinIOURL:    "minio.offload-system.svc.cluster.local:9000",
		MinIOAccess: "offload",
		MinIOSecret: "offload-dev-minio",
		MinIOBucket: "offload-artifacts",
	})

	if got := len(job.Spec.Template.Spec.Containers); got != 2 {
		t.Fatalf("expected 2 containers, got %d", got)
	}
	if got := job.Spec.Template.Spec.Containers[0].Name; got != "workload" {
		t.Fatalf("unexpected workload container name %q", got)
	}
	if got := job.Spec.Template.Spec.Containers[1].Name; got != "uploader" {
		t.Fatalf("unexpected uploader container name %q", got)
	}
	if got := job.Spec.Template.Spec.ServiceAccountName; got != "offload-workload" {
		t.Fatalf("unexpected service account %q", got)
	}
}

func TestBuildStatefulSetUsesInitRunnerAndHoldContainer(t *testing.T) {
	task := baseTask()
	task.Mode = api.ModeStatefulSet
	task.Replicas = 3

	sts := BuildStatefulSet(task, 1, "{}", RunnerConfig{Image: "offload-runner:mvp"})
	if got := len(sts.Spec.Template.Spec.InitContainers); got != 1 {
		t.Fatalf("expected 1 init container, got %d", got)
	}
	if got := sts.Spec.Template.Spec.InitContainers[0].Name; got != "runner" {
		t.Fatalf("unexpected init container name %q", got)
	}
	if got := len(sts.Spec.Template.Spec.Containers); got != 1 {
		t.Fatalf("expected 1 hold container, got %d", got)
	}
	if got := sts.Spec.Template.Spec.Containers[0].Name; got != "hold" {
		t.Fatalf("unexpected hold container name %q", got)
	}
}

func TestBuildImageStatefulSetUsesInitContainers(t *testing.T) {
	task := baseTask()
	task.Source = api.SourceImage
	task.Mode = api.ModeStatefulSet
	task.Image = "10.0.0.10:32000/offload-jobs/tsk-123:latest"
	task.Command = nil
	task.CmdOverride = []string{"sh", "-lc", "echo hi"}

	sts := BuildImageStatefulSet(task, 1, task.Image, "{}", RunnerConfig{
		Image:       "offload-runner:mvp",
		MinIOURL:    "minio.offload-system.svc.cluster.local:9000",
		MinIOAccess: "offload",
		MinIOSecret: "offload-dev-minio",
		MinIOBucket: "offload-artifacts",
	})

	if got := len(sts.Spec.Template.Spec.InitContainers); got != 2 {
		t.Fatalf("expected 2 init containers, got %d", got)
	}
	if got := sts.Spec.Template.Spec.InitContainers[0].Name; got != "workload" {
		t.Fatalf("unexpected workload init container %q", got)
	}
	if got := sts.Spec.Template.Spec.InitContainers[1].Name; got != "uploader" {
		t.Fatalf("unexpected uploader init container %q", got)
	}
	if got := sts.Spec.Template.Spec.Containers[0].Name; got != "hold" {
		t.Fatalf("unexpected hold container name %q", got)
	}
}
