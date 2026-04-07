package cli

import (
	"strings"
	"testing"
)

func TestNewBootstrapCredentials(t *testing.T) {
	creds, err := newBootstrapCredentials()
	if err != nil {
		t.Fatalf("newBootstrapCredentials returned error: %v", err)
	}

	if !strings.HasPrefix(creds.RedisPassword, "redis-") {
		t.Fatalf("expected redis password prefix, got %q", creds.RedisPassword)
	}
	if !strings.HasPrefix(creds.MinIOAccessKey, "offload") {
		t.Fatalf("expected minio access key prefix, got %q", creds.MinIOAccessKey)
	}
	if !strings.HasPrefix(creds.MinIOSecretKey, "minio-") {
		t.Fatalf("expected minio secret key prefix, got %q", creds.MinIOSecretKey)
	}
	if creds.RedisPassword == "" || creds.MinIOAccessKey == "" || creds.MinIOSecretKey == "" {
		t.Fatalf("expected all generated credentials to be non-empty: %+v", creds)
	}
}

func TestRandomHex(t *testing.T) {
	got, err := randomHex(8)
	if err != nil {
		t.Fatalf("randomHex returned error: %v", err)
	}
	if len(got) != 16 {
		t.Fatalf("expected 16 hex chars, got %d (%q)", len(got), got)
	}

	if _, err := randomHex(0); err == nil {
		t.Fatalf("expected error for zero-length randomHex")
	}
}
