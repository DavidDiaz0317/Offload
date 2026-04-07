package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalFetchedTaskPath(t *testing.T) {
	got, err := localFetchedTaskPath("out", "tasks/tsk-123/", "tsk-123")
	if err != nil {
		t.Fatalf("localFetchedTaskPath returned error: %v", err)
	}
	want := filepath.Join("out", "tasks", "tsk-123")
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestFindMetricsFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "tasks", "tsk-1", "replicas", "0", "outputs")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir outputs: %v", err)
	}
	metricsPath := filepath.Join(path, "metrics.json")
	if err := os.WriteFile(metricsPath, []byte(`{"status":"succeeded","objective":0.9}`), 0o644); err != nil {
		t.Fatalf("write metrics: %v", err)
	}

	files, err := findMetricsFiles(root)
	if err != nil {
		t.Fatalf("findMetricsFiles returned error: %v", err)
	}
	if len(files) != 1 || files[0] != metricsPath {
		t.Fatalf("unexpected metrics files: %#v", files)
	}
}
