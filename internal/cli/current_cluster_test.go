package cli

import (
	"strings"
	"testing"
)

func TestResolveClusterNameUsesCurrentCluster(t *testing.T) {
	t.Setenv("OFFLOAD_HOME", t.TempDir())

	cfg := ClusterConfig{
		Name:          "demo",
		Server:        "ubuntu@100.64.0.10",
		Kubeconfig:    "demo-kubeconfig",
		Namespace:     "offload-system",
		RegistryAddr:  "100.64.0.10:32000",
		RedisAddr:     "100.64.0.10:30379",
		RedisPassword: "redis-secret",
		MinIOEndpoint: "100.64.0.10:30900",
		MinIOAccess:   "offload",
		MinIOSecret:   "minio-secret",
		MinIOBucket:   "offload-artifacts",
	}
	if err := saveClusterConfig(cfg); err != nil {
		t.Fatalf("saveClusterConfig failed: %v", err)
	}
	if err := setCurrentCluster("demo"); err != nil {
		t.Fatalf("setCurrentCluster failed: %v", err)
	}

	got, err := resolveClusterName("")
	if err != nil {
		t.Fatalf("resolveClusterName returned error: %v", err)
	}
	if got != "demo" {
		t.Fatalf("expected current cluster demo, got %q", got)
	}
}

func TestResolveClusterNameSingleConfigFallback(t *testing.T) {
	t.Setenv("OFFLOAD_HOME", t.TempDir())

	cfg := ClusterConfig{
		Name:          "solo",
		Server:        "ubuntu@100.64.0.11",
		Kubeconfig:    "solo-kubeconfig",
		Namespace:     "offload-system",
		RegistryAddr:  "100.64.0.11:32000",
		RedisAddr:     "100.64.0.11:30379",
		RedisPassword: "redis-secret",
		MinIOEndpoint: "100.64.0.11:30900",
		MinIOAccess:   "offload",
		MinIOSecret:   "minio-secret",
		MinIOBucket:   "offload-artifacts",
	}
	if err := saveClusterConfig(cfg); err != nil {
		t.Fatalf("saveClusterConfig failed: %v", err)
	}

	got, err := resolveClusterName("")
	if err != nil {
		t.Fatalf("resolveClusterName returned error: %v", err)
	}
	if got != "solo" {
		t.Fatalf("expected single configured cluster solo, got %q", got)
	}
}

func TestResolveClusterNameMultipleRequireSelection(t *testing.T) {
	t.Setenv("OFFLOAD_HOME", t.TempDir())

	for _, name := range []string{"alpha", "beta"} {
		cfg := ClusterConfig{
			Name:          name,
			Server:        "ubuntu@100.64.0.10",
			Kubeconfig:    name + "-kubeconfig",
			Namespace:     "offload-system",
			RegistryAddr:  "100.64.0.10:32000",
			RedisAddr:     "100.64.0.10:30379",
			RedisPassword: "redis-secret",
			MinIOEndpoint: "100.64.0.10:30900",
			MinIOAccess:   "offload",
			MinIOSecret:   "minio-secret",
			MinIOBucket:   "offload-artifacts",
		}
		if err := saveClusterConfig(cfg); err != nil {
			t.Fatalf("saveClusterConfig(%s) failed: %v", name, err)
		}
	}

	_, err := resolveClusterName("")
	if err == nil {
		t.Fatalf("expected error when multiple clusters exist without a current cluster")
	}
	if !strings.Contains(err.Error(), "multiple clusters") {
		t.Fatalf("expected multiple clusters error, got %v", err)
	}
}
