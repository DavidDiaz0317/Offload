package runner

import (
	"testing"

	"github.com/offloadml/offload/internal/api"
)

func TestArtifactPrefixForPodStatefulSetReplica(t *testing.T) {
	t.Setenv("OFFLOAD_POD_NAME", "offload-sts-demo-2")

	task := api.TaskSpec{
		ID:   "tsk-1",
		Mode: api.ModeStatefulSet,
		Artifact: api.ArtifactSpec{
			Prefix: "tasks/tsk-1/",
		},
	}

	got := artifactPrefixForPod(task)
	want := "tasks/tsk-1/replicas/2/"
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestArtifactPrefixForPodJobUnchanged(t *testing.T) {
	task := api.TaskSpec{
		ID:   "tsk-1",
		Mode: api.ModeJob,
		Artifact: api.ArtifactSpec{
			Prefix: "tasks/tsk-1/",
		},
	}

	got := artifactPrefixForPod(task)
	if got != "tasks/tsk-1/" {
		t.Fatalf("expected job prefix unchanged, got %q", got)
	}
}
