package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/offloadml/offload/internal/queue"
)

func printTaskCompletionSummary(cmd *cobra.Command, cfg ClusterConfig, taskID, fetchDir string) error {
	q := queue.NewClient(cfg.RedisAddr, cfg.RedisPassword)
	defer q.Close()

	status, err := q.GetTaskStatus(context.Background(), taskID)
	if err != nil {
		return err
	}

	cmd.Println("summary---")
	cmd.Printf("summary_task_id=%s\n", taskID)
	cmd.Printf("summary_state=%s\n", status["state"])
	if status["source"] != "" {
		cmd.Printf("summary_source=%s\n", status["source"])
	}
	if status["mode"] != "" {
		cmd.Printf("summary_mode=%s\n", status["mode"])
	}
	if status["runtime_image"] != "" {
		cmd.Printf("summary_runtime_image=%s\n", status["runtime_image"])
	}
	if status["attempt"] != "" || status["max_retries"] != "" {
		cmd.Printf("summary_attempt=%s/%s\n", status["attempt"], status["max_retries"])
	}
	if status["message"] != "" {
		cmd.Printf("summary_message=%s\n", status["message"])
	}

	var taskRoot string
	if strings.TrimSpace(fetchDir) != "" {
		taskRoot, err = localFetchedTaskPath(fetchDir, status["artifact_prefix"], taskID)
		if err != nil {
			return err
		}
		cmd.Printf("summary_artifacts=%s\n", taskRoot)
	}

	if taskRoot != "" {
		metricsFiles, err := findMetricsFiles(taskRoot)
		if err != nil {
			return err
		}
		if len(metricsFiles) > 0 {
			cmd.Printf("summary_metrics_files=%d\n", len(metricsFiles))
			cmd.Printf("summary_metrics_file=%s\n", metricsFiles[0])
			metrics, err := parseMetricsSummary(metricsFiles[0])
			if err == nil {
				if metrics.Status != "" {
					cmd.Printf("summary_metrics_status=%s\n", metrics.Status)
				}
				if metrics.Objective != "" {
					cmd.Printf("summary_metrics_objective=%s\n", metrics.Objective)
				}
			}
		}
	}
	cmd.Println("summary---")
	return nil
}

func localFetchedTaskPath(fetchDir, artifactPrefix, taskID string) (string, error) {
	prefix := strings.TrimSpace(artifactPrefix)
	if prefix == "" {
		prefix = fmt.Sprintf("tasks/%s/", taskID)
	}
	localPrefix, err := fetchPrefixLocalPath(prefix)
	if err != nil {
		return "", err
	}
	if localPrefix == "" {
		return filepath.Clean(fetchDir), nil
	}
	return filepath.Join(filepath.Clean(fetchDir), filepath.FromSlash(localPrefix)), nil
}

func findMetricsFiles(root string) ([]string, error) {
	files := make([]string, 0, 4)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), "metrics.json") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan metrics files: %w", err)
	}
	sort.Strings(files)
	return files, nil
}

type metricsSummary struct {
	Status    string
	Objective string
}

func parseMetricsSummary(path string) (metricsSummary, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return metricsSummary{}, fmt.Errorf("read metrics file %s: %w", path, err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return metricsSummary{}, fmt.Errorf("decode metrics file %s: %w", path, err)
	}

	out := metricsSummary{}
	if status, ok := raw["status"].(string); ok {
		out.Status = status
	}
	if objective, ok := raw["objective"]; ok {
		out.Objective = fmt.Sprintf("%v", objective)
	}
	return out, nil
}
