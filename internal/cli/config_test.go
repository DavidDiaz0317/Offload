package cli

import "testing"

func TestApplyClusterConfigDefaults(t *testing.T) {
	cfg := ClusterConfig{
		Server: "ubuntu@100.64.0.10",
		Name:   "demo",
	}

	applyClusterConfigDefaults(&cfg)

	if cfg.Namespace != "offload-system" {
		t.Fatalf("expected default namespace, got %q", cfg.Namespace)
	}
	if cfg.ServerHost != "100.64.0.10" {
		t.Fatalf("expected server host default, got %q", cfg.ServerHost)
	}
	if cfg.RegistryAddr != "100.64.0.10:32000" {
		t.Fatalf("unexpected registry addr default: %q", cfg.RegistryAddr)
	}
	if cfg.RedisAddr != "100.64.0.10:30379" {
		t.Fatalf("unexpected redis addr default: %q", cfg.RedisAddr)
	}
	if cfg.MinIOEndpoint != "100.64.0.10:30900" {
		t.Fatalf("unexpected minio endpoint default: %q", cfg.MinIOEndpoint)
	}
	if cfg.MinIOAccess != "offload" {
		t.Fatalf("unexpected minio access default: %q", cfg.MinIOAccess)
	}
	if cfg.MinIOSecret != "offload-dev-minio" {
		t.Fatalf("unexpected minio secret default: %q", cfg.MinIOSecret)
	}
	if cfg.MinIOBucket != "offload-artifacts" {
		t.Fatalf("unexpected minio bucket default: %q", cfg.MinIOBucket)
	}
}
