package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/offloadml/offload/internal/api"
)

const (
	taskManifestAPIVersion = "offloadml.dev/v1alpha1"
	taskManifestKind       = "Task"
)

type taskManifest struct {
	APIVersion string            `yaml:"apiVersion" json:"apiVersion"`
	Kind       string            `yaml:"kind" json:"kind"`
	Mode       string            `yaml:"mode" json:"mode"`
	Command    string            `yaml:"cmd" json:"cmd"`
	Image      string            `yaml:"image" json:"image"`
	Context    string            `yaml:"context" json:"context"`
	Dockerfile string            `yaml:"dockerfile" json:"dockerfile"`
	Env        map[string]string `yaml:"env" json:"env"`
	Resources  api.Resources     `yaml:"resources" json:"resources"`
	Replicas   int32             `yaml:"replicas" json:"replicas"`
	MaxRetries int               `yaml:"max_retries" json:"max_retries"`
}

func loadTaskManifest(path string) (runOptions, error) {
	path = filepath.Clean(path)
	data, err := os.ReadFile(path)
	if err != nil {
		return runOptions{}, fmt.Errorf("read task manifest %s: %w", path, err)
	}

	var manifest taskManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return runOptions{}, fmt.Errorf("decode task manifest %s: %w", path, err)
	}

	if manifest.APIVersion != "" && manifest.APIVersion != taskManifestAPIVersion {
		return runOptions{}, fmt.Errorf("unsupported task manifest apiVersion %q", manifest.APIVersion)
	}
	if manifest.Kind != "" && manifest.Kind != taskManifestKind {
		return runOptions{}, fmt.Errorf("unsupported task manifest kind %q", manifest.Kind)
	}

	baseDir := filepath.Dir(path)
	contextDir := strings.TrimSpace(manifest.Context)
	if contextDir != "" && !filepath.IsAbs(contextDir) {
		contextDir = filepath.Join(baseDir, contextDir)
	}

	opts := runOptions{
		Mode:       strings.TrimSpace(manifest.Mode),
		Command:    strings.TrimSpace(manifest.Command),
		Image:      strings.TrimSpace(manifest.Image),
		ContextDir: contextDir,
		Dockerfile: strings.TrimSpace(manifest.Dockerfile),
		EnvPairs:   envMapToPairs(manifest.Env),
		CPU:        strings.TrimSpace(manifest.Resources.CPU),
		Memory:     strings.TrimSpace(manifest.Resources.Memory),
		Replicas:   manifest.Replicas,
		MaxRetries: manifest.MaxRetries,
	}
	applyRunOptionDefaults(&opts)
	return opts, nil
}

func envMapToPairs(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, fmt.Sprintf("%s=%s", k, env[k]))
	}
	return pairs
}

func mergeEnvPairs(base, overrides []string) ([]string, error) {
	baseMap, err := parseEnvPairs(base)
	if err != nil {
		return nil, err
	}
	overrideMap, err := parseEnvPairs(overrides)
	if err != nil {
		return nil, err
	}
	if len(baseMap) == 0 && len(overrideMap) == 0 {
		return nil, nil
	}
	for k, v := range overrideMap {
		baseMap[k] = v
	}
	return envMapToPairs(baseMap), nil
}

func applyRunOptionDefaults(opts *runOptions) {
	if opts == nil {
		return
	}
	if strings.TrimSpace(opts.Mode) == "" {
		opts.Mode = string(api.ModeJob)
	}
	if strings.TrimSpace(opts.Dockerfile) == "" {
		opts.Dockerfile = "Dockerfile"
	}
	if strings.TrimSpace(opts.CPU) == "" {
		opts.CPU = "500m"
	}
	if strings.TrimSpace(opts.Memory) == "" {
		opts.Memory = "512Mi"
	}
	if opts.Replicas == 0 {
		opts.Replicas = 1
	}
	if opts.MaxRetries == 0 {
		opts.MaxRetries = 2
	}
}

func mergeRunOptions(base, overrides runOptions, changed func(string) bool) (runOptions, error) {
	out := base
	if changed("name") && strings.TrimSpace(overrides.Name) != "" {
		out.Name = overrides.Name
	}
	if changed("mode") {
		out.Mode = overrides.Mode
	}
	if changed("cmd") {
		out.Command = overrides.Command
	}
	if changed("image") {
		out.Image = overrides.Image
	}
	if changed("context") {
		out.ContextDir = overrides.ContextDir
	}
	if changed("dockerfile") {
		out.Dockerfile = overrides.Dockerfile
	}
	if changed("env") {
		merged, err := mergeEnvPairs(out.EnvPairs, overrides.EnvPairs)
		if err != nil {
			return runOptions{}, err
		}
		out.EnvPairs = merged
	}
	if changed("cpu") {
		out.CPU = overrides.CPU
	}
	if changed("memory") {
		out.Memory = overrides.Memory
	}
	if changed("replicas") {
		out.Replicas = overrides.Replicas
	}
	if changed("max-retries") {
		out.MaxRetries = overrides.MaxRetries
	}
	applyRunOptionDefaults(&out)
	return out, nil
}

func isTaskManifestPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	return ext == ".yaml" || ext == ".yml" || ext == ".json"
}
