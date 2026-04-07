package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newDoctorCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Run onboarding diagnostics",
	}
	cmd.AddCommand(newDoctorAdminCommand())
	cmd.AddCommand(newDoctorUserCommand())
	cmd.AddCommand(newDoctorNodeCommand())
	return cmd
}

func newDoctorAdminCommand() *cobra.Command {
	var (
		name             string
		requireTailscale bool
	)

	cmd := &cobra.Command{
		Use:   "admin",
		Short: "Run admin-side preflight checks for an existing cluster",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := loadResolvedClusterConfig(name)
			if err != nil {
				return err
			}

			checks := runAdminPreflight(cfg.Server, nil, cfg.SSHKeyPath, requireTailscale)
			checks = append(checks, runUserPreflight(cfg)...)
			if failed := printDiagnostics(cmd, checks); failed {
				return fmt.Errorf("doctor admin found failures")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().BoolVar(&requireTailscale, "require-tailscale", true, "Require Tailscale-style addresses")
	return cmd
}

func newDoctorUserCommand() *cobra.Command {
	var name string

	cmd := &cobra.Command{
		Use:   "user",
		Short: "Run user connectivity checks",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := loadResolvedClusterConfig(name)
			if err != nil {
				return err
			}
			checks := runUserPreflight(cfg)
			if failed := printDiagnostics(cmd, checks); failed {
				return fmt.Errorf("doctor user found failures")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	return cmd
}

func newDoctorNodeCommand() *cobra.Command {
	var (
		target           string
		sshKeyPath       string
		requireTailscale bool
	)

	cmd := &cobra.Command{
		Use:   "node",
		Short: "Run worker-node target checks over SSH",
		RunE: func(cmd *cobra.Command, args []string) error {
			if target == "" || sshKeyPath == "" {
				return fmt.Errorf("--target and --ssh-key are required")
			}
			checks := runNodePreflight(target, sshKeyPath, requireTailscale)
			if failed := printDiagnostics(cmd, checks); failed {
				return fmt.Errorf("doctor node found failures")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&target, "target", "", "Node target in user@host format")
	cmd.Flags().StringVar(&sshKeyPath, "ssh-key", "", "SSH private key path")
	cmd.Flags().BoolVar(&requireTailscale, "require-tailscale", true, "Require Tailscale-style addresses")
	return cmd
}
