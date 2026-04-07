package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
)

func newFetchCommand() *cobra.Command {
	var (
		name   string
		outDir string
	)

	cmd := &cobra.Command{
		Use:   "fetch [--name <cluster>] <task-id>",
		Short: "Download task artifacts from MinIO",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if outDir == "" {
				return fmt.Errorf("--out is required")
			}
			taskID := args[0]

			cfg, _, err := loadResolvedClusterConfig(name)
			if err != nil {
				return err
			}
			if err := fetchTaskArtifacts(context.Background(), cfg, taskID, outDir); err != nil {
				return err
			}

			cmd.Printf("Downloaded artifacts for %s to %s\n", taskID, outDir)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().StringVar(&outDir, "out", "", "Output directory")
	return cmd
}
