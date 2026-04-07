package api

import (
	"fmt"
	"regexp"
	"time"
)

// Mode is the workload orchestration type.
type Mode string

const (
	ModeJob         Mode = "job"
	ModeStatefulSet Mode = "statefulset"
)

// Source defines how a task runtime image/command is sourced.
type Source string

const (
	SourceCommand Source = "command"
	SourceImage   Source = "image"
	SourceBuild   Source = "build"
)

var (
	cpuPattern    = regexp.MustCompile(`^[0-9]+m?$`)
	memoryPattern = regexp.MustCompile(`^[0-9]+(Ei|Pi|Ti|Gi|Mi|Ki)?$`)
)

// Resources captures basic CPU and memory requests/limits.
type Resources struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

// ArtifactSpec tells the runner where artifacts are collected and uploaded.
type ArtifactSpec struct {
	Bucket string `json:"bucket"`
	Prefix string `json:"prefix"`
	Path   string `json:"path"`
}

// BuildSpec defines in-cluster image build inputs.
type BuildSpec struct {
	ContextObject    string `json:"context_object"`
	Dockerfile       string `json:"dockerfile"`
	DestinationImage string `json:"destination_image"`
}

// TaskSpec is the queue payload contract consumed by the controller.
type TaskSpec struct {
	ID          string            `json:"id"`
	Source      Source            `json:"source"`
	Mode        Mode              `json:"mode"`
	Namespace   string            `json:"namespace"`
	Command     []string          `json:"command"`
	CmdOverride []string          `json:"cmd_override,omitempty"`
	Image       string            `json:"image,omitempty"`
	Build       *BuildSpec        `json:"build,omitempty"`
	Env         map[string]string `json:"env"`
	Resources   Resources         `json:"resources"`
	Replicas    int32             `json:"replicas"`
	MaxRetries  int               `json:"max_retries"`
	Artifact    ArtifactSpec      `json:"artifact"`
	CreatedAt   time.Time         `json:"created_at"`
}

// Normalize applies default values for omitted fields.
func (t *TaskSpec) Normalize() {
	if t.Source == "" {
		switch {
		case t.Build != nil:
			t.Source = SourceBuild
		case t.Image != "":
			t.Source = SourceImage
		default:
			t.Source = SourceCommand
		}
	}
	if t.Namespace == "" {
		t.Namespace = "offload-system"
	}
	if t.Source == SourceCommand && len(t.Command) == 0 {
		t.Command = []string{"sh", "-lc", "echo missing command"}
	}
	if t.Env == nil {
		t.Env = map[string]string{}
	}
	if t.Replicas == 0 {
		t.Replicas = 1
	}
	if t.MaxRetries == 0 {
		t.MaxRetries = 2
	}
	if t.Artifact.Bucket == "" {
		t.Artifact.Bucket = "offload-artifacts"
	}
	if t.Artifact.Prefix == "" && t.ID != "" {
		t.Artifact.Prefix = fmt.Sprintf("tasks/%s/", t.ID)
	}
	if t.Artifact.Path == "" {
		t.Artifact.Path = "/offload/artifacts"
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
}

// Validate ensures the task contract is coherent.
func (t TaskSpec) Validate() error {
	if t.ID == "" {
		return fmt.Errorf("task id is required")
	}
	if t.Source != SourceCommand && t.Source != SourceImage && t.Source != SourceBuild {
		return fmt.Errorf("source must be %q, %q, or %q", SourceCommand, SourceImage, SourceBuild)
	}
	if t.Mode != ModeJob && t.Mode != ModeStatefulSet {
		return fmt.Errorf("mode must be %q or %q", ModeJob, ModeStatefulSet)
	}
	if t.Namespace == "" {
		return fmt.Errorf("namespace is required")
	}
	switch t.Source {
	case SourceCommand:
		if len(t.Command) == 0 {
			return fmt.Errorf("command is required for source=command")
		}
	case SourceImage:
		if t.Image == "" {
			return fmt.Errorf("image is required for source=image")
		}
	case SourceBuild:
		if t.Build == nil {
			return fmt.Errorf("build is required for source=build")
		}
		if t.Build.ContextObject == "" {
			return fmt.Errorf("build.context_object is required")
		}
		if t.Build.Dockerfile == "" {
			return fmt.Errorf("build.dockerfile is required")
		}
		if t.Build.DestinationImage == "" {
			return fmt.Errorf("build.destination_image is required")
		}
	}
	if t.Resources.CPU != "" && !cpuPattern.MatchString(t.Resources.CPU) {
		return fmt.Errorf("invalid cpu quantity: %s", t.Resources.CPU)
	}
	if t.Resources.Memory != "" && !memoryPattern.MatchString(t.Resources.Memory) {
		return fmt.Errorf("invalid memory quantity: %s", t.Resources.Memory)
	}
	if t.Mode == ModeStatefulSet && t.Replicas < 1 {
		return fmt.Errorf("statefulset replicas must be >= 1")
	}
	if t.MaxRetries < 0 {
		return fmt.Errorf("max_retries cannot be negative")
	}
	if t.Artifact.Bucket == "" {
		return fmt.Errorf("artifact bucket is required")
	}
	if t.Artifact.Prefix == "" {
		return fmt.Errorf("artifact prefix is required")
	}
	if t.Artifact.Path == "" {
		return fmt.Errorf("artifact path is required")
	}
	return nil
}
