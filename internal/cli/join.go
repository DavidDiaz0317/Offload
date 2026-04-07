package cli

import (
	"path/filepath"

	"github.com/spf13/cobra"
)

func newJoinCommand() *cobra.Command {
	var (
		name       string
		server     string
		worker     string
		sshKeyPath string
	)

	cmd := &cobra.Command{
		Use:   "join --worker <user@ip>",
		Short: "Join a worker node to the k3s cluster",
		RunE: func(cmd *cobra.Command, args []string) error {
			resolvedName, err := resolveClusterName(name)
			if err != nil {
				return err
			}
			name = resolvedName
			cmd.Printf("Joining worker %s to cluster %s...\n", worker, name)
			if err := joinClusterWorker(clusterJoinOptions{
				Name:       name,
				Server:     server,
				Worker:     worker,
				SSHKeyPath: filepath.Clean(sshKeyPath),
			}); err != nil {
				return err
			}
			cmd.Printf("Worker %s joined successfully.\n", worker)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().StringVar(&server, "server", "", "Server host in user@ip format (defaults to cluster config)")
	cmd.Flags().StringVar(&worker, "worker", "", "Worker host in user@ip format")
	cmd.Flags().StringVar(&sshKeyPath, "ssh-key", "", "SSH private key path")
	return cmd
}
