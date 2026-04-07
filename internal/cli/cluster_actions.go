package cli

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/offloadml/offload/internal/cluster"
)

type clusterBootstrapOptions struct {
	Name       string
	Server     string
	SSHKeyPath string
	K3sVersion string
}

func bootstrapCluster(opts clusterBootstrapOptions) error {
	if opts.Name == "" || opts.Server == "" || opts.SSHKeyPath == "" {
		return fmt.Errorf("--name, --server, and --ssh-key are required")
	}
	opts.SSHKeyPath = filepath.Clean(opts.SSHKeyPath)

	target, err := cluster.ParseTarget(opts.Server)
	if err != nil {
		return err
	}
	creds, err := newBootstrapCredentials()
	if err != nil {
		return err
	}

	registryAddr := fmt.Sprintf("%s:32000", target.Host)
	if err := cluster.ConfigureK3sRegistryMirror(target, opts.SSHKeyPath, registryAddr); err != nil {
		return err
	}

	if err := cluster.InstallK3sServer(target, opts.SSHKeyPath, opts.K3sVersion); err != nil {
		return err
	}

	kubeconfig, err := cluster.ServerKubeconfig(target, opts.SSHKeyPath)
	if err != nil {
		return err
	}
	kubeconfig = strings.ReplaceAll(kubeconfig, "127.0.0.1", target.Host)
	kubeconfig = strings.ReplaceAll(kubeconfig, "localhost", target.Host)

	kubeconfigPath, err := writeKubeconfig(opts.Name, kubeconfig)
	if err != nil {
		return err
	}

	if err := applyKustomize(kubeconfigPath, "deploy/k8s"); err != nil {
		return err
	}
	if err := applyBootstrapSecret(kubeconfigPath, "offload-system", creds); err != nil {
		return err
	}
	if err := rolloutRestartDeployments(kubeconfigPath, "offload-system", "redis", "minio"); err != nil {
		return err
	}
	if err := waitForDeploymentRollout(kubeconfigPath, "offload-system", "redis"); err != nil {
		return err
	}
	if err := waitForDeploymentRollout(kubeconfigPath, "offload-system", "minio"); err != nil {
		return err
	}
	if err := setControllerEnv(kubeconfigPath, "offload-system", map[string]string{
		"REGISTRY_ADDR": registryAddr,
	}); err != nil {
		return err
	}
	if err := waitForDeploymentRollout(kubeconfigPath, "offload-system", "offload-controller"); err != nil {
		return err
	}

	cfg := ClusterConfig{
		Name:          opts.Name,
		Server:        opts.Server,
		ServerHost:    target.Host,
		SSHKeyPath:    opts.SSHKeyPath,
		Kubeconfig:    kubeconfigPath,
		Namespace:     "offload-system",
		RegistryAddr:  registryAddr,
		RedisAddr:     fmt.Sprintf("%s:30379", target.Host),
		RedisPassword: creds.RedisPassword,
		MinIOEndpoint: fmt.Sprintf("%s:30900", target.Host),
		MinIOAccess:   creds.MinIOAccessKey,
		MinIOSecret:   creds.MinIOSecretKey,
		MinIOBucket:   "offload-artifacts",
	}
	if err := saveClusterConfig(cfg); err != nil {
		return err
	}
	return setCurrentCluster(opts.Name)
}

type clusterJoinOptions struct {
	Name       string
	Server     string
	Worker     string
	SSHKeyPath string
}

func joinClusterWorker(opts clusterJoinOptions) error {
	if opts.Name == "" || opts.Worker == "" || opts.SSHKeyPath == "" {
		return fmt.Errorf("--name, --worker, and --ssh-key are required")
	}
	opts.SSHKeyPath = filepath.Clean(opts.SSHKeyPath)

	cfg, err := loadClusterConfig(opts.Name)
	if err != nil {
		return err
	}
	if opts.Server == "" {
		opts.Server = cfg.Server
	}

	serverTarget, err := cluster.ParseTarget(opts.Server)
	if err != nil {
		return err
	}
	workerTarget, err := cluster.ParseTarget(opts.Worker)
	if err != nil {
		return err
	}

	token, err := cluster.ServerToken(serverTarget, opts.SSHKeyPath)
	if err != nil {
		return err
	}

	registryAddr := cfg.RegistryAddr
	if registryAddr == "" {
		registryAddr = fmt.Sprintf("%s:32000", serverTarget.Host)
	}
	if err := cluster.ConfigureK3sRegistryMirror(workerTarget, opts.SSHKeyPath, registryAddr); err != nil {
		return err
	}

	return cluster.InstallK3sAgent(workerTarget, opts.SSHKeyPath, serverTarget.Host, token)
}

func ensureLocalCommand(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("required command %q not found in PATH", name)
	}
	return nil
}
