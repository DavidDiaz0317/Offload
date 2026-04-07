package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/spf13/cobra"

	"github.com/offloadml/offload/internal/kube"
	"github.com/offloadml/offload/internal/queue"
)

func newLogsCommand() *cobra.Command {
	var (
		name   string
		follow bool
		phase  string
	)

	cmd := &cobra.Command{
		Use:   "logs [--name <cluster>] <task-id>",
		Short: "Stream logs for the task pod",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			taskID := args[0]

			cfg, _, err := loadResolvedClusterConfig(name)
			if err != nil {
				return err
			}
			if phase != "run" && phase != "build" {
				return fmt.Errorf("--phase must be build or run")
			}

			clientset, _, err := kube.ClientsetFromKubeconfig(cfg.Kubeconfig)
			if err != nil {
				return err
			}

			statusSource := ""
			q := queue.NewClient(cfg.RedisAddr, cfg.RedisPassword)
			if status, err := q.GetTaskStatus(context.Background(), taskID); err == nil {
				statusSource = status["source"]
			}
			_ = q.Close()

			container := "runner"
			if phase == "build" {
				container = "kaniko"
			} else if statusSource == "image" || statusSource == "build" {
				container = "workload"
			}

			ctx := context.Background()
			pod, err := waitForTaskPod(ctx, clientset, cfg.Namespace, taskID, phase, 60*time.Second)
			if err != nil {
				return err
			}

			logReq := clientset.CoreV1().Pods(cfg.Namespace).GetLogs(pod.Name, &corev1.PodLogOptions{
				Container: container,
				Follow:    follow,
			})
			stream, err := logReq.Stream(ctx)
			if err != nil && phase == "run" && container == "workload" {
				// Legacy command tasks use the "runner" container.
				logReq = clientset.CoreV1().Pods(cfg.Namespace).GetLogs(pod.Name, &corev1.PodLogOptions{
					Container: "runner",
					Follow:    follow,
				})
				stream, err = logReq.Stream(ctx)
			}
			if err != nil {
				return fmt.Errorf("open log stream: %w", err)
			}
			defer stream.Close()
			if _, err := io.Copy(cmd.OutOrStdout(), stream); err != nil {
				return fmt.Errorf("stream logs: %w", err)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Follow log stream")
	cmd.Flags().StringVar(&phase, "phase", "run", "Log phase: run|build")
	return cmd
}

func waitForTaskPod(ctx context.Context, clientset *kubernetes.Clientset, namespace, taskID, phase string, timeout time.Duration) (corev1.Pod, error) {
	deadline := time.Now().Add(timeout)
	for {
		pods, err := kube.PodsByTaskIDAndPhase(ctx, clientset, namespace, taskID, phase)
		if err == nil && len(pods) > 0 {
			return pods[0], nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return corev1.Pod{}, err
			}
			return corev1.Pod{}, fmt.Errorf("no pods found for task %s (phase=%s)", taskID, phase)
		}
		time.Sleep(2 * time.Second)
	}
}
