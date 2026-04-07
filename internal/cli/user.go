package cli

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/spf13/cobra"
)

func newUserCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "user",
		Short: "User onboarding helpers",
	}
	cmd.AddCommand(newUserConnectCommand())
	return cmd
}

func newUserConnectCommand() *cobra.Command {
	var (
		bundlePath string
		name       string
	)

	cmd := &cobra.Command{
		Use:   "connect",
		Short: "Import an invite bundle and configure local access",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(bundlePath) == "" {
				return fmt.Errorf("--bundle is required")
			}
			bundlePath = filepath.Clean(bundlePath)

			data, err := os.ReadFile(bundlePath)
			if err != nil {
				return fmt.Errorf("read bundle %s: %w", bundlePath, err)
			}

			var bundle InviteBundle
			if err := yaml.Unmarshal(data, &bundle); err != nil {
				return fmt.Errorf("decode invite bundle: %w", err)
			}
			if err := bundle.Validate(time.Now().UTC()); err != nil {
				return err
			}

			clusterName := strings.TrimSpace(name)
			if clusterName == "" {
				clusterName = bundle.ClusterName
			}

			kubeconfigData, err := base64.StdEncoding.DecodeString(bundle.KubeconfigBase64)
			if err != nil {
				return fmt.Errorf("decode kubeconfig_b64: %w", err)
			}
			kubePath, err := writeKubeconfig(clusterName+"-user", string(kubeconfigData))
			if err != nil {
				return err
			}

			cfg := ClusterConfig{
				Name:          clusterName,
				Kubeconfig:    kubePath,
				Namespace:     bundle.Namespace,
				RegistryAddr:  bundle.RegistryAddr,
				RedisAddr:     bundle.RedisAddr,
				RedisPassword: bundle.RedisPassword,
				MinIOEndpoint: bundle.MinIOEndpoint,
				MinIOAccess:   bundle.MinIOAccess,
				MinIOSecret:   bundle.MinIOSecret,
				MinIOBucket:   bundle.MinIOBucket,
			}
			applyClusterConfigDefaults(&cfg)

			if err := saveClusterConfig(cfg); err != nil {
				return err
			}

			checks := runUserPreflight(cfg)
			if failed := printDiagnostics(cmd, checks); failed {
				return fmt.Errorf("connectivity checks failed")
			}
			if err := setCurrentCluster(clusterName); err != nil {
				return err
			}

			cmd.Printf("connected_cluster=%s\n", clusterName)
			cmd.Printf("current_cluster=%s\n", clusterName)
			cmd.Printf("config=%s\n", mustClusterConfigPath(clusterName))
			cmd.Printf("kubeconfig=%s\n", kubePath)
			return nil
		},
	}

	cmd.Flags().StringVar(&bundlePath, "bundle", "", "Path to invite bundle YAML")
	cmd.Flags().StringVar(&name, "name", "", "Optional local cluster name override")
	return cmd
}

func mustClusterConfigPath(name string) string {
	path, err := clusterConfigPath(name)
	if err != nil {
		return name
	}
	return path
}
