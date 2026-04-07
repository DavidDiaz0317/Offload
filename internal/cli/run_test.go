package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetermineTaskSource(t *testing.T) {
	cases := []struct {
		name       string
		command    string
		image      string
		context    string
		dockerfile string
		wantErr    bool
		want       string
	}{
		{name: "command", command: "echo ok", want: "command"},
		{name: "image", image: "repo/image:tag", want: "image"},
		{name: "build", context: "./ctx", want: "build"},
		{name: "image and context", image: "repo/image:tag", context: "./ctx", wantErr: true},
		{name: "dockerfile without context", dockerfile: "Dockerfile.custom", wantErr: true},
		{name: "none", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := determineTaskSource(tc.command, tc.image, tc.context, tc.dockerfile)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("expected %s, got %s", tc.want, got)
			}
		})
	}
}

func TestCreateDeterministicContextArchive(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM alpine:3.20\n"), 0o644); err != nil {
		t.Fatalf("write Dockerfile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write main file: %v", err)
	}

	a1, h1, err := createDeterministicContextArchive(dir)
	if err != nil {
		t.Fatalf("archive #1: %v", err)
	}
	defer os.Remove(a1)

	a2, h2, err := createDeterministicContextArchive(dir)
	if err != nil {
		t.Fatalf("archive #2: %v", err)
	}
	defer os.Remove(a2)

	if h1 == "" || h2 == "" {
		t.Fatalf("expected non-empty hashes")
	}
	if h1 != h2 {
		t.Fatalf("expected deterministic archive hash; got %s != %s", h1, h2)
	}
}

func TestValidateBuildContextRequiresDockerfile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write main file: %v", err)
	}

	if err := validateBuildContext(dir, "Dockerfile"); err == nil {
		t.Fatalf("expected missing dockerfile error")
	}
}
