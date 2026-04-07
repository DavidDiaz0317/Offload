package cli

import "testing"

func TestListConfiguredClusters(t *testing.T) {
	t.Setenv("OFFLOAD_HOME", t.TempDir())

	for _, name := range []string{"demo", "alpha"} {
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

	names, err := listConfiguredClusters()
	if err != nil {
		t.Fatalf("listConfiguredClusters returned error: %v", err)
	}
	if len(names) != 2 {
		t.Fatalf("expected 2 clusters, got %d", len(names))
	}
	if names[0] != "alpha" || names[1] != "demo" {
		t.Fatalf("expected sorted cluster names, got %#v", names)
	}
}
