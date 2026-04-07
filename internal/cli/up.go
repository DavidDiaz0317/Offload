package cli

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
)

func newUpCommand() *cobra.Command {
	var (
		name       string
		server     string
		sshKeyPath string
		k3sVersion string
	)

	cmd := &cobra.Command{
		Use:   "up",
		Short: "Bootstrap k3s server and deploy Offload services",
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.Printf("Configuring and installing cluster %s...\n", name)
			if err := bootstrapCluster(clusterBootstrapOptions{
				Name:       name,
				Server:     server,
				SSHKeyPath: sshKeyPath,
				K3sVersion: k3sVersion,
			}); err != nil {
				return err
			}
			cmd.Printf("Cluster %s is ready.\n", name)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name")
	cmd.Flags().StringVar(&server, "server", "", "Server host in user@ip format")
	cmd.Flags().StringVar(&sshKeyPath, "ssh-key", "", "SSH private key path")
	cmd.Flags().StringVar(&k3sVersion, "k3s-version", "v1.30.4+k3s1", "k3s version")
	return cmd
}

func applyKustomize(kubeconfigPath, kustomizeDir string) error {
	c := exec.Command("kubectl", "--kubeconfig", kubeconfigPath, "apply", "-k", kustomizeDir)
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("kubectl apply -k failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func setControllerEnv(kubeconfigPath, namespace string, env map[string]string) error {
	args := []string{"--kubeconfig", kubeconfigPath, "-n", namespace, "set", "env", "deployment/offload-controller"}
	for k, v := range env {
		args = append(args, fmt.Sprintf("%s=%s", k, v))
	}
	c := exec.Command("kubectl", args...)
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("kubectl set env failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
