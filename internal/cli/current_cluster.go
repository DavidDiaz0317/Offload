package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func currentClusterPath() (string, error) {
	base, err := offloadHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "current-cluster"), nil
}

func setCurrentCluster(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("current cluster name is required")
	}
	if err := ensureLocalDirs(); err != nil {
		return err
	}
	path, err := currentClusterPath()
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(name+"\n"), 0o600); err != nil {
		return fmt.Errorf("write current cluster: %w", err)
	}
	return nil
}

func readCurrentCluster() (string, error) {
	path, err := currentClusterPath()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func listConfiguredClusters() ([]string, error) {
	dir, err := clusterConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read cluster config directory: %w", err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if filepath.Ext(name) != ".yaml" {
			continue
		}
		names = append(names, strings.TrimSuffix(name, ".yaml"))
	}
	sort.Strings(names)
	return names, nil
}

func resolveClusterName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name != "" {
		return name, nil
	}

	if envName := strings.TrimSpace(os.Getenv("OFFLOAD_CLUSTER")); envName != "" {
		return envName, nil
	}

	if current, err := readCurrentCluster(); err == nil && current != "" {
		if _, loadErr := loadClusterConfig(current); loadErr == nil {
			return current, nil
		}
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}

	names, err := listConfiguredClusters()
	if err != nil {
		return "", err
	}
	switch len(names) {
	case 0:
		return "", fmt.Errorf("no configured clusters found; pass --name or connect to a cluster first")
	case 1:
		return names[0], nil
	default:
		return "", fmt.Errorf("multiple clusters are configured; pass --name or set OFFLOAD_CLUSTER")
	}
}

func loadResolvedClusterConfig(name string) (ClusterConfig, string, error) {
	resolved, err := resolveClusterName(name)
	if err != nil {
		return ClusterConfig{}, "", err
	}
	cfg, err := loadClusterConfig(resolved)
	if err != nil {
		return ClusterConfig{}, "", err
	}
	return cfg, resolved, nil
}
