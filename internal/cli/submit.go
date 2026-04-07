package cli

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/offloadml/offload/internal/api"
	"github.com/offloadml/offload/internal/artifacts"
	"github.com/offloadml/offload/internal/queue"
)

func newSubmitCommand() *cobra.Command {
	var (
		name       string
		mode       string
		replicas   int32
		dockerfile string
		command    string
		watch      bool
		fetchDir   string
		envPairs   []string
		cpu        string
		memory     string
		maxRetries int
	)

	cmd := &cobra.Command{
		Use:   "submit <path>",
		Short: "Submit a task directory or manifest",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inputPath := filepath.Clean(args[0])
			flagOptions := runOptions{
				Name:       name,
				Mode:       mode,
				Command:    command,
				Dockerfile: dockerfile,
				EnvPairs:   envPairs,
				CPU:        cpu,
				Memory:     memory,
				Replicas:   replicas,
				MaxRetries: maxRetries,
			}

			info, err := os.Stat(inputPath)
			if err != nil {
				return fmt.Errorf("stat submit path: %w", err)
			}

			opts := flagOptions
			if info.IsDir() {
				opts.ContextDir = inputPath
				applyRunOptionDefaults(&opts)
			} else if isTaskManifestPath(inputPath) {
				manifestOptions, err := loadTaskManifest(inputPath)
				if err != nil {
					return err
				}
				opts, err = mergeRunOptions(manifestOptions, flagOptions, cmd.Flags().Changed)
				if err != nil {
					return err
				}
				if strings.TrimSpace(name) != "" {
					opts.Name = name
				}
			} else {
				return fmt.Errorf("submit path must be a directory or a .yaml/.yml/.json task manifest")
			}
			applyRunOptionDefaults(&opts)

			taskID, err := runTask(opts)
			if err != nil {
				return err
			}
			cmd.Println(taskID)

			cfg, _, err := loadResolvedClusterConfig(name)
			if err != nil {
				return err
			}

			if watch {
				if err := watchTaskStatus(cmd, cfg, taskID); err != nil {
					return err
				}
			}
			if fetchDir != "" {
				if err := fetchTaskArtifacts(context.Background(), cfg, taskID, fetchDir); err != nil {
					return err
				}
				cmd.Printf("Downloaded artifacts for %s to %s\n", taskID, filepath.Clean(fetchDir))
			}
			if watch || fetchDir != "" {
				if err := printTaskCompletionSummary(cmd, cfg, taskID, fetchDir); err != nil {
					return err
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().StringVar(&mode, "mode", string(api.ModeJob), "Task mode: job|statefulset")
	cmd.Flags().Int32Var(&replicas, "replicas", 1, "Replica count for statefulset mode")
	cmd.Flags().StringVar(&dockerfile, "dockerfile", "Dockerfile", "Path to Dockerfile relative to context path")
	cmd.Flags().StringVar(&command, "cmd", "", "Optional command override")
	cmd.Flags().BoolVar(&watch, "watch", true, "Watch status until terminal state")
	cmd.Flags().StringVar(&fetchDir, "fetch", "", "Optional artifact output directory")
	cmd.Flags().StringArrayVar(&envPairs, "env", nil, "Environment variable in KEY=VALUE format (repeatable)")
	cmd.Flags().StringVar(&cpu, "cpu", "500m", "CPU request/limit")
	cmd.Flags().StringVar(&memory, "memory", "512Mi", "Memory request/limit")
	cmd.Flags().IntVar(&maxRetries, "max-retries", 2, "Maximum retries for failed task scheduling/execution")
	return cmd
}

func watchTaskStatus(cmd *cobra.Command, cfg ClusterConfig, taskID string) error {
	q := queue.NewClient(cfg.RedisAddr, cfg.RedisPassword)
	defer q.Close()

	ctx := context.Background()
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
}

func fetchTaskArtifacts(ctx context.Context, cfg ClusterConfig, taskID, outDir string) error {
	outDir = filepath.Clean(outDir)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	prefix := fmt.Sprintf("tasks/%s/", taskID)
	q := queue.NewClient(cfg.RedisAddr, cfg.RedisPassword)
	if status, err := q.GetTaskStatus(ctx, taskID); err == nil {
		if p := status["artifact_prefix"]; p != "" {
			prefix = p
		}
	}
	_ = q.Close()

	artifactClient, err := artifacts.NewClient(ctx, cfg.MinIOEndpoint, cfg.MinIOAccess, cfg.MinIOSecret, false, cfg.MinIOBucket)
	if err != nil {
		return err
	}

	// Preserve the object prefix locally (for example tasks/<job_id>/...).
	localPrefix, err := fetchPrefixLocalPath(prefix)
	if err != nil {
		return err
	}
	targetDir := outDir
	if localPrefix != "" {
		targetDir = filepath.Join(outDir, filepath.FromSlash(localPrefix))
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return fmt.Errorf("create fetch target directory: %w", err)
	}
	return artifactClient.DownloadPrefix(ctx, prefix, targetDir)
}

func fetchPrefixLocalPath(prefix string) (string, error) {
	p := strings.TrimSpace(prefix)
	if p == "" {
		return "", nil
	}
	p = strings.ReplaceAll(p, "\\", "/")
	for _, seg := range strings.Split(strings.Trim(p, "/"), "/") {
		if seg == ".." {
			return "", fmt.Errorf("invalid artifact prefix %q", prefix)
		}
	}
	cleaned := path.Clean("/" + strings.Trim(p, "/"))
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("invalid artifact prefix %q", prefix)
	}
	return cleaned, nil
}
