package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/offloadml/offload/internal/cluster"
)

// ClusterConfig stores local metadata for a managed Offload cluster.
type ClusterConfig struct {
	Name          string `yaml:"name"`
	Server        string `yaml:"server"`
	ServerHost    string `yaml:"server_host"`
	SSHKeyPath    string `yaml:"ssh_key_path"`
	Kubeconfig    string `yaml:"kubeconfig"`
	Namespace     string `yaml:"namespace"`
	RegistryAddr  string `yaml:"registry_addr"`
	RedisAddr     string `yaml:"redis_addr"`
	RedisPassword string `yaml:"redis_password"`
	MinIOEndpoint string `yaml:"minio_endpoint"`
	MinIOAccess   string `yaml:"minio_access"`
	MinIOSecret   string `yaml:"minio_secret"`
	MinIOBucket   string `yaml:"minio_bucket"`
}

func offloadHomeDir() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("OFFLOAD_HOME")); custom != "" {
		return filepath.Clean(custom), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".offload"), nil
}

func clusterConfigDir() (string, error) {
	base, err := offloadHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "clusters"), nil
}

func kubeconfigDir() (string, error) {
	base, err := offloadHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "kubeconfigs"), nil
}

func clusterConfigPath(name string) (string, error) {
	dir, err := clusterConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name+".yaml"), nil
}

func ensureLocalDirs() error {
	paths := []func() (string, error){offloadHomeDir, clusterConfigDir, kubeconfigDir, inviteIndexDir}
	for _, p := range paths {
		dir, err := p()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create directory %s: %w", dir, err)
		}
	}
	return nil
}

func saveClusterConfig(cfg ClusterConfig) error {
	if err := ensureLocalDirs(); err != nil {
		return err
	}
	path, err := clusterConfigPath(cfg.Name)
	if err != nil {
		return err
	}
	b, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal cluster config: %w", err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return fmt.Errorf("write cluster config: %w", err)
	}
	return nil
}

func loadClusterConfig(name string) (ClusterConfig, error) {
	path, err := clusterConfigPath(name)
	if err != nil {
		return ClusterConfig{}, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ClusterConfig{}, fmt.Errorf("read cluster config %s: %w", path, err)
	}
	var cfg ClusterConfig
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return ClusterConfig{}, fmt.Errorf("decode cluster config %s: %w", path, err)
	}
	original := cfg
	applyClusterConfigDefaults(&cfg)
	if !reflect.DeepEqual(original, cfg) {
		if migrated, err := yaml.Marshal(cfg); err == nil {
			_ = os.WriteFile(path, migrated, 0o600)
		}
	}
	return cfg, nil
}

func writeKubeconfig(name, content string) (string, error) {
	if err := ensureLocalDirs(); err != nil {
		return "", err
	}
	dir, err := kubeconfigDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name+".yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("write kubeconfig: %w", err)
	}
	return path, nil
}

func applyClusterConfigDefaults(cfg *ClusterConfig) {
	if cfg == nil {
		return
	}
	if strings.TrimSpace(cfg.Namespace) == "" {
		cfg.Namespace = "offload-system"
	}

	host := strings.TrimSpace(cfg.ServerHost)
	if host == "" && strings.TrimSpace(cfg.Server) != "" {
		if target, err := cluster.ParseTarget(cfg.Server); err == nil {
			host = target.Host
			cfg.ServerHost = target.Host
		}
	}

	if strings.TrimSpace(cfg.RegistryAddr) == "" && host != "" {
		cfg.RegistryAddr = fmt.Sprintf("%s:32000", host)
	}
	if strings.TrimSpace(cfg.RedisAddr) == "" && host != "" {
		cfg.RedisAddr = fmt.Sprintf("%s:30379", host)
	}
	if strings.TrimSpace(cfg.RedisPassword) == "" {
		cfg.RedisPassword = "offload-dev-redis"
	}
	if strings.TrimSpace(cfg.MinIOEndpoint) == "" && host != "" {
		cfg.MinIOEndpoint = fmt.Sprintf("%s:30900", host)
	}
	if strings.TrimSpace(cfg.MinIOAccess) == "" {
		cfg.MinIOAccess = "offload"
	}
	if strings.TrimSpace(cfg.MinIOSecret) == "" {
		cfg.MinIOSecret = "offload-dev-minio"
	}
	if strings.TrimSpace(cfg.MinIOBucket) == "" {
		cfg.MinIOBucket = "offload-artifacts"
	}
}
