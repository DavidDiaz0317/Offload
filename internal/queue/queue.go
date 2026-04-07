package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/offloadml/offload/internal/api"
)

const (
	PendingQueueKey    = "offload:queue:pending"
	ProcessingQueueKey = "offload:queue:processing"
	TaskIndexKey       = "offload:tasks"
)

// Client wraps Redis operations used by Offload.
type Client struct {
	rdb *redis.Client
}

func NewClient(addr, password string) *Client {
	return &Client{
		rdb: redis.NewClient(&redis.Options{
			Addr:     addr,
			Password: password,
			DB:       0,
		}),
	}
}

func (c *Client) Close() error {
	return c.rdb.Close()
}

func (c *Client) Ping(ctx context.Context) error {
	if err := c.rdb.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	return nil
}

func TaskStatusKey(taskID string) string {
	return fmt.Sprintf("offload:task:%s", taskID)
}

func (c *Client) SeedTaskStatus(ctx context.Context, task api.TaskSpec) error {
	runtimeImage := ""
	switch task.Source {
	case api.SourceImage:
		runtimeImage = task.Image
	case api.SourceBuild:
		if task.Build != nil {
			runtimeImage = task.Build.DestinationImage
		}
	}

	fields := map[string]any{
		"state":       api.StateQueued,
		"attempt":     "0",
		"max_retries": strconv.Itoa(task.MaxRetries),
		"k8s_kind":    "",
		"k8s_name":    "",
		"pod_name":    "",
		"message":     "task queued",
		"started_at":  "",
		"finished_at": "",

		"artifact_prefix":   task.Artifact.Prefix,
		"mode":              string(task.Mode),
		"source":            string(task.Source),
		"runtime_image":     runtimeImage,
		"build_k8s_kind":    "",
		"build_k8s_name":    "",
		"build_message":     "",
		"build_started_at":  "",
		"build_finished_at": "",
	}
	if err := c.rdb.HSet(ctx, TaskStatusKey(task.ID), fields).Err(); err != nil {
		return fmt.Errorf("seed task status: %w", err)
	}
	if err := c.rdb.SAdd(ctx, TaskIndexKey, task.ID).Err(); err != nil {
		return fmt.Errorf("index task: %w", err)
	}
	return nil
}

func (c *Client) EnqueueTask(ctx context.Context, task api.TaskSpec) error {
	payload, err := json.Marshal(task)
	if err != nil {
		return fmt.Errorf("marshal task: %w", err)
	}
	if err := c.rdb.LPush(ctx, PendingQueueKey, payload).Err(); err != nil {
		return fmt.Errorf("enqueue task: %w", err)
	}
	return nil
}

func (c *Client) NextPendingTask(ctx context.Context, timeout time.Duration) (string, error) {
	payload, err := c.rdb.BRPopLPush(ctx, PendingQueueKey, ProcessingQueueKey, timeout).Result()
	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("consume pending queue: %w", err)
	}
	return payload, nil
}

func (c *Client) AckProcessing(ctx context.Context, payload string) error {
	if err := c.rdb.LRem(ctx, ProcessingQueueKey, 1, payload).Err(); err != nil {
		return fmt.Errorf("ack processing queue: %w", err)
	}
	return nil
}

func (c *Client) RequeuePayload(ctx context.Context, payload string) error {
	pipe := c.rdb.TxPipeline()
	pipe.LPush(ctx, PendingQueueKey, payload)
	pipe.LRem(ctx, ProcessingQueueKey, 1, payload)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("requeue payload: %w", err)
	}
	return nil
}

func (c *Client) ListProcessingPayloads(ctx context.Context) ([]string, error) {
	items, err := c.rdb.LRange(ctx, ProcessingQueueKey, 0, -1).Result()
	if err != nil {
		return nil, fmt.Errorf("list processing queue: %w", err)
	}
	return items, nil
}

func (c *Client) RecoverProcessingQueue(ctx context.Context) (int, error) {
	items, err := c.ListProcessingPayloads(ctx)
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}

	pipe := c.rdb.TxPipeline()
	values := make([]any, 0, len(items))
	for i := len(items) - 1; i >= 0; i-- {
		values = append(values, items[i])
	}
	pipe.LPush(ctx, PendingQueueKey, values...)
	pipe.Del(ctx, ProcessingQueueKey)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, fmt.Errorf("recover processing queue: %w", err)
	}
	return len(items), nil
}

func (c *Client) GetTaskStatus(ctx context.Context, taskID string) (map[string]string, error) {
	m, err := c.rdb.HGetAll(ctx, TaskStatusKey(taskID)).Result()
	if err != nil {
		return nil, fmt.Errorf("get task status: %w", err)
	}
	if len(m) == 0 {
		return nil, fmt.Errorf("task %s not found", taskID)
	}
	return m, nil
}

func (c *Client) UpdateTaskStatus(ctx context.Context, taskID string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	if err := c.rdb.HSet(ctx, TaskStatusKey(taskID), fields).Err(); err != nil {
		return fmt.Errorf("update task status: %w", err)
	}
	return nil
}

func (c *Client) GetAttempt(ctx context.Context, taskID string) (int, error) {
	attemptStr, err := c.rdb.HGet(ctx, TaskStatusKey(taskID), "attempt").Result()
	if err == redis.Nil {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read attempt field: %w", err)
	}
	attempt, convErr := strconv.Atoi(attemptStr)
	if convErr != nil {
		return 0, fmt.Errorf("parse attempt %q: %w", attemptStr, convErr)
	}
	return attempt, nil
}
