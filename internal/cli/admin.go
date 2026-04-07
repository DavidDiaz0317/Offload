package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"
)

func newAdminCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "admin",
		Short: "Admin onboarding and cluster management helpers",
	}
	cmd.AddCommand(newAdminInitCommand())
	cmd.AddCommand(newAdminAddNodeCommand())
	cmd.AddCommand(newAdminInviteCommand())
	return cmd
}

func newAdminInitCommand() *cobra.Command {
	var (
		name             string
		server           string
		sshKeyPath       string
		k3sVersion       string
		workers          []string
		requireTailscale bool
	)

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Bootstrap control-plane and optionally join workers in one command",
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" || server == "" || sshKeyPath == "" {
				return fmt.Errorf("--name, --server, and --ssh-key are required")
			}
			sshKeyPath = filepath.Clean(sshKeyPath)

			checks := runAdminPreflight(server, workers, sshKeyPath, requireTailscale)
			if failed := printDiagnostics(cmd, checks); failed {
				return fmt.Errorf("preflight checks failed")
			}

			if err := bootstrapCluster(clusterBootstrapOptions{
				Name:       name,
				Server:     server,
				SSHKeyPath: sshKeyPath,
				K3sVersion: k3sVersion,
			}); err != nil {
				return err
			}

			for _, worker := range workers {
				if err := joinClusterWorker(clusterJoinOptions{
					Name:       name,
					Server:     server,
					Worker:     worker,
					SSHKeyPath: sshKeyPath,
				}); err != nil {
					return fmt.Errorf("join worker %s: %w", worker, err)
				}
			}

			cmd.Printf("Cluster %s initialized successfully.\n", name)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().StringVar(&server, "server", "", "Server host in user@host format")
	cmd.Flags().StringVar(&sshKeyPath, "ssh-key", "", "SSH private key path")
	cmd.Flags().StringArrayVar(&workers, "worker", nil, "Worker host in user@host format (repeatable)")
	cmd.Flags().StringVar(&k3sVersion, "k3s-version", "v1.30.4+k3s1", "k3s version")
	cmd.Flags().BoolVar(&requireTailscale, "require-tailscale", true, "Require Tailscale-style addresses and local tailscale binary")
	return cmd
}

func newAdminAddNodeCommand() *cobra.Command {
	var (
		name             string
		server           string
		worker           string
		sshKeyPath       string
		requireTailscale bool
	)

	cmd := &cobra.Command{
		Use:   "add-node",
		Short: "Run preflight checks and join one worker node",
		RunE: func(cmd *cobra.Command, args []string) error {
			if worker == "" || sshKeyPath == "" {
				return fmt.Errorf("--worker and --ssh-key are required")
			}
			sshKeyPath = filepath.Clean(sshKeyPath)

			resolvedName, err := resolveClusterName(name)
			if err != nil {
				return err
			}
			name = resolvedName

			if server == "" {
				cfg, err := loadClusterConfig(name)
				if err != nil {
					return err
				}
				server = cfg.Server
			}
			if server == "" {
				return fmt.Errorf("server could not be resolved; pass --server or set it in cluster config")
			}

			checks := runAdminPreflight(server, []string{worker}, sshKeyPath, requireTailscale)
			if failed := printDiagnostics(cmd, checks); failed {
				return fmt.Errorf("preflight checks failed")
			}

			if err := joinClusterWorker(clusterJoinOptions{
				Name:       name,
				Server:     server,
				Worker:     worker,
				SSHKeyPath: sshKeyPath,
			}); err != nil {
				return err
			}
			cmd.Printf("Worker %s joined cluster %s.\n", worker, name)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name")
	cmd.Flags().StringVar(&server, "server", "", "Server host in user@host format (defaults to cluster config)")
	cmd.Flags().StringVar(&worker, "worker", "", "Worker host in user@host format")
	cmd.Flags().StringVar(&sshKeyPath, "ssh-key", "", "SSH private key path")
	cmd.Flags().BoolVar(&requireTailscale, "require-tailscale", true, "Require Tailscale-style addresses and local tailscale binary")
	return cmd
}
