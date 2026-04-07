package api

import "testing"

func TestTaskSpecValidate(t *testing.T) {
	base := TaskSpec{
		ID:        "tsk-1",
		Source:    SourceCommand,
		Mode:      ModeJob,
		Namespace: "offload-system",
		Command:   []string{"sh", "-lc", "echo ok"},
		Resources: Resources{CPU: "500m", Memory: "512Mi"},
		Replicas:  1,
		Artifact:  ArtifactSpec{Bucket: "offload-artifacts", Prefix: "tasks/tsk-1/", Path: "/offload/artifacts"},
	}

	if err := base.Validate(); err != nil {
		t.Fatalf("expected valid spec, got error: %v", err)
	}

	badMode := base
	badMode.Mode = "other"
	if err := badMode.Validate(); err == nil {
		t.Fatalf("expected invalid mode error")
	}

	badCmd := base
	badCmd.Command = nil
	if err := badCmd.Validate(); err == nil {
		t.Fatalf("expected missing command error")
	}

	badReplicas := base
	badReplicas.Mode = ModeStatefulSet
	badReplicas.Replicas = 0
	if err := badReplicas.Validate(); err == nil {
		t.Fatalf("expected replicas error")
	}
}

func TestTaskSpecValidateImageSource(t *testing.T) {
	task := TaskSpec{
		ID:        "tsk-2",
		Source:    SourceImage,
		Mode:      ModeJob,
		Namespace: "offload-system",
		Image:     "example.registry.local/train:latest",
		Resources: Resources{CPU: "250m", Memory: "256Mi"},
		Artifact:  ArtifactSpec{Bucket: "offload-artifacts", Prefix: "tasks/tsk-2/", Path: "/offload/artifacts"},
	}
	task.Normalize()
	if err := task.Validate(); err != nil {
		t.Fatalf("expected valid image task, got %v", err)
	}

	task.Image = ""
	if err := task.Validate(); err == nil {
		t.Fatalf("expected missing image error")
	}
}

func TestTaskSpecValidateBuildSource(t *testing.T) {
	task := TaskSpec{
		ID:        "tsk-3",
		Source:    SourceBuild,
		Mode:      ModeJob,
		Namespace: "offload-system",
		Build: &BuildSpec{
			ContextObject:    "tasks/tsk-3/inputs/context.tar.gz",
			Dockerfile:       "Dockerfile",
			DestinationImage: "10.0.0.10:32000/offload-jobs/tsk-3:latest",
		},
		Resources: Resources{CPU: "250m", Memory: "256Mi"},
		Artifact:  ArtifactSpec{Bucket: "offload-artifacts", Prefix: "tasks/tsk-3/", Path: "/offload/artifacts"},
	}
	task.Normalize()
	if err := task.Validate(); err != nil {
		t.Fatalf("expected valid build task, got %v", err)
	}

	task.Build.ContextObject = ""
	if err := task.Validate(); err == nil {
		t.Fatalf("expected missing context object error")
	}
}

func TestTaskSpecNormalizeInfersSource(t *testing.T) {
	commandTask := TaskSpec{
		ID:        "tsk-cmd",
		Mode:      ModeJob,
		Namespace: "offload-system",
		Command:   []string{"sh", "-lc", "echo ok"},
		Artifact:  ArtifactSpec{Bucket: "offload-artifacts", Prefix: "tasks/tsk-cmd/", Path: "/offload/artifacts"},
	}
	commandTask.Normalize()
	if commandTask.Source != SourceCommand {
		t.Fatalf("expected command source, got %s", commandTask.Source)
	}

	imageTask := TaskSpec{
		ID:        "tsk-img",
		Mode:      ModeJob,
		Namespace: "offload-system",
		Image:     "img:v1",
		Artifact:  ArtifactSpec{Bucket: "offload-artifacts", Prefix: "tasks/tsk-img/", Path: "/offload/artifacts"},
	}
	imageTask.Normalize()
	if imageTask.Source != SourceImage {
		t.Fatalf("expected image source, got %s", imageTask.Source)
	}

	buildTask := TaskSpec{
		ID:        "tsk-build",
		Mode:      ModeJob,
		Namespace: "offload-system",
		Build: &BuildSpec{
			ContextObject:    "tasks/tsk-build/inputs/context.tar.gz",
			Dockerfile:       "Dockerfile",
			DestinationImage: "10.0.0.10:32000/offload-jobs/tsk-build:latest",
		},
		Artifact: ArtifactSpec{Bucket: "offload-artifacts", Prefix: "tasks/tsk-build/", Path: "/offload/artifacts"},
	}
	buildTask.Normalize()
	if buildTask.Source != SourceBuild {
		t.Fatalf("expected build source, got %s", buildTask.Source)
	}
}
