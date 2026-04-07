package controller

import (
	"os"
	"strconv"
	"time"
)

// Config holds runtime settings for the controller deployment.
type Config struct {
	Namespace       string
	RedisAddr       string
	RedisPassword   string
	RunnerImage     string
	KanikoImage     string
	RegistryAddr    string
	MinIOEndpoint   string
	MinIOAccessKey  string
	MinIOSecretKey  string
	MinIOBucket     string
	PollSeconds     int
	JobTimeout      time.Duration
	BuildJobTimeout time.Duration
}

func envOrDefault(key, fallback string) string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	return v
}

func intOrDefault(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func durationOrDefault(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

// LoadConfigFromEnv reads controller configuration from environment variables.
func LoadConfigFromEnv() Config {
	return Config{
		Namespace:       envOrDefault("OFFLOAD_NAMESPACE", "offload-system"),
		RedisAddr:       envOrDefault("REDIS_ADDR", "redis.offload-system.svc.cluster.local:6379"),
		RedisPassword:   envOrDefault("REDIS_PASSWORD", "offload-dev-redis"),
		RunnerImage:     envOrDefault("RUNNER_IMAGE", "ghcr.io/offloadml/runner:mvp"),
		KanikoImage:     envOrDefault("KANIKO_IMAGE", "gcr.io/kaniko-project/executor:v1.23.2-debug"),
		RegistryAddr:    envOrDefault("REGISTRY_ADDR", "127.0.0.1:32000"),
		MinIOEndpoint:   envOrDefault("MINIO_ENDPOINT", "minio.offload-system.svc.cluster.local:9000"),
		MinIOAccessKey:  envOrDefault("MINIO_ACCESS_KEY", "offload"),
		MinIOSecretKey:  envOrDefault("MINIO_SECRET_KEY", "offload-dev-minio"),
		MinIOBucket:     envOrDefault("MINIO_BUCKET", "offload-artifacts"),
		PollSeconds:     intOrDefault("QUEUE_POLL_SECONDS", 5),
		JobTimeout:      durationOrDefault("JOB_TIMEOUT", 2*time.Hour),
		BuildJobTimeout: durationOrDefault("BUILD_JOB_TIMEOUT", 30*time.Minute),
	}
}
