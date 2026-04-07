package cluster

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureKnownHostsFileUsesOffloadHome(t *testing.T) {
	base := t.TempDir()
	t.Setenv("OFFLOAD_HOME", base)

	path, err := ensureKnownHostsFile()
	if err != nil {
		t.Fatalf("ensureKnownHostsFile returned error: %v", err)
	}

	want := filepath.Join(base, "ssh", "known_hosts")
	if path != want {
		t.Fatalf("expected known_hosts path %q, got %q", want, path)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected known_hosts file to exist: %v", err)
	}
}
