package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadTaskManifest(t *testing.T) {
	base := t.TempDir()
	manifestPath := filepath.Join(base, "job.yaml")
	contextDir := filepath.Join(base, "ctx")
	if err := os.MkdirAll(contextDir, 0o755); err != nil {
		t.Fatalf("mkdir context: %v", err)
	}

	data := []byte(`apiVersion: offloadml.dev/v1alpha1
kind: Task
mode: statefulset
cmd: python /app/train.py
context: ./ctx
dockerfile: Dockerfile.custom
env:
  SHARD_COUNT: "4"
resources:
  cpu: "750m"
  memory: "1Gi"
replicas: 4
max_retries: 5
`)
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	got, err := loadTaskManifest(manifestPath)
	if err != nil {
		t.Fatalf("loadTaskManifest returned error: %v", err)
	}
	if got.Mode != "statefulset" {
		t.Fatalf("expected mode statefulset, got %q", got.Mode)
	}
	if got.ContextDir != contextDir {
		t.Fatalf("expected resolved context dir %q, got %q", contextDir, got.ContextDir)
	}
	if got.Dockerfile != "Dockerfile.custom" {
		t.Fatalf("expected dockerfile override, got %q", got.Dockerfile)
	}
	if got.CPU != "750m" || got.Memory != "1Gi" {
		t.Fatalf("unexpected resources: cpu=%q memory=%q", got.CPU, got.Memory)
	}
	if got.Replicas != 4 || got.MaxRetries != 5 {
		t.Fatalf("unexpected replicas/maxRetries: %+v", got)
	}
	if len(got.EnvPairs) != 1 || got.EnvPairs[0] != "SHARD_COUNT=4" {
		t.Fatalf("unexpected env pairs: %#v", got.EnvPairs)
	}
}

func TestMergeRunOptions(t *testing.T) {
	base := runOptions{
		Mode:       "job",
		Command:    "echo from-manifest",
		ContextDir: "ctx",
		Dockerfile: "Dockerfile",
		EnvPairs:   []string{"A=1"},
		CPU:        "250m",
		Memory:     "256Mi",
		Replicas:   1,
		MaxRetries: 2,
	}
	override := runOptions{
		Command:    "echo override",
		EnvPairs:   []string{"B=2", "A=3"},
		Replicas:   3,
		MaxRetries: 4,
	}

	changed := func(name string) bool {
		switch name {
		case "cmd", "env", "replicas", "max-retries":
			return true
		default:
			return false
		}
	}

	got, err := mergeRunOptions(base, override, changed)
	if err != nil {
		t.Fatalf("mergeRunOptions returned error: %v", err)
	}
	if got.Command != "echo override" {
		t.Fatalf("expected overridden command, got %q", got.Command)
	}
	if got.Replicas != 3 || got.MaxRetries != 4 {
		t.Fatalf("unexpected replicas/maxRetries: %+v", got)
	}
	if len(got.EnvPairs) != 2 {
		t.Fatalf("expected merged env pairs, got %#v", got.EnvPairs)
	}
}
