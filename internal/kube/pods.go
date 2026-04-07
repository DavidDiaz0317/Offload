package kube

import (
	"context"
	"fmt"
	"sort"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// PodsByTaskID returns pods sorted by name for a task.
func PodsByTaskID(ctx context.Context, clientset *kubernetes.Clientset, namespace, taskID string) ([]corev1.Pod, error) {
	return PodsByTaskIDAndPhase(ctx, clientset, namespace, taskID, "")
}

// PodsByTaskIDAndPhase returns pods sorted by name for a task and optional phase.
func PodsByTaskIDAndPhase(ctx context.Context, clientset *kubernetes.Clientset, namespace, taskID, phase string) ([]corev1.Pod, error) {
	labelSelector := fmt.Sprintf("offload/task-id=%s", taskID)
	if phase != "" {
		labelSelector = fmt.Sprintf("%s,offload/phase=%s", labelSelector, phase)
	}
	pods, err := clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: labelSelector})
	if err != nil {
		return nil, fmt.Errorf("list pods by task id: %w", err)
	}
	items := pods.Items
	sort.Slice(items, func(i, j int) bool {
		return items[i].Name < items[j].Name
	})
	return items, nil
}
