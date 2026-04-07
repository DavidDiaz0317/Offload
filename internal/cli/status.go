package cli

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/offloadml/offload/internal/api"
	"github.com/offloadml/offload/internal/queue"
)

func newStatusCommand() *cobra.Command {
	var (
		name  string
		watch bool
	)

	cmd := &cobra.Command{
		Use:   "status [--name <cluster>] <task-id>",
		Short: "Show task status",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			taskID := args[0]

			cfg, _, err := loadResolvedClusterConfig(name)
			if err != nil {
				return err
			}

			q := queue.NewClient(cfg.RedisAddr, cfg.RedisPassword)
			defer q.Close()

			ctx := context.Background()
			if !watch {
				status, err := q.GetTaskStatus(ctx, taskID)
				if err != nil {
					return err
				}
				printStatus(cmd, taskID, status)
				return nil
			}

			for {
				status, err := q.GetTaskStatus(ctx, taskID)
				if err != nil {
					return err
				}
				printStatus(cmd, taskID, status)
				if api.IsTerminalState(status["state"]) {
					return nil
				}
				time.Sleep(2 * time.Second)
			}
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().BoolVar(&watch, "watch", false, "Watch status until terminal state")
	return cmd
}

func printStatus(cmd *cobra.Command, taskID string, status map[string]string) {
	cmd.Printf("task_id=%s\n", taskID)
	for _, key := range sortedKeys(status) {
		cmd.Printf("%s=%s\n", key, status[key])
	}
	cmd.Println("---")
}
