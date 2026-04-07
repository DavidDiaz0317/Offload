package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/offloadml/offload/internal/api"
	"github.com/offloadml/offload/internal/artifacts"
	"github.com/offloadml/offload/internal/queue"
)

type runOptions struct {
	Name       string
	Mode       string
	Command    string
	Image      string
	ContextDir string
	Dockerfile string
	EnvPairs   []string
	CPU        string
	Memory     string
	Replicas   int32
	MaxRetries int
}

func runTask(opts runOptions) (string, error) {
	source, err := determineTaskSource(opts.Command, opts.Image, opts.ContextDir, opts.Dockerfile)
	if err != nil {
		return "", err
	}

	cfg, resolvedName, err := loadResolvedClusterConfig(opts.Name)
	if err != nil {
		return "", err
	}
	opts.Name = resolvedName

	envMap, err := parseEnvPairs(opts.EnvPairs)
	if err != nil {
		return "", err
	}

	taskID, err := api.NewTaskID()
	if err != nil {
		return "", err
	}

	task := api.TaskSpec{
		ID:         taskID,
		Source:     source,
		Mode:       api.Mode(opts.Mode),
		Namespace:  cfg.Namespace,
		Env:        envMap,
		Resources:  api.Resources{CPU: opts.CPU, Memory: opts.Memory},
		Replicas:   opts.Replicas,
		MaxRetries: opts.MaxRetries,
		Artifact: api.ArtifactSpec{
			Bucket: cfg.MinIOBucket,
			Prefix: fmt.Sprintf("tasks/%s/", taskID),
			Path:   "/offload/artifacts",
		},
		CreatedAt: time.Now().UTC(),
	}

	if strings.TrimSpace(opts.Command) != "" {
		cmdParts := []string{"sh", "-lc", opts.Command}
		if source == api.SourceCommand {
			task.Command = cmdParts
		} else {
			task.CmdOverride = cmdParts
		}
	}

	switch source {
	case api.SourceImage:
		task.Image = strings.TrimSpace(opts.Image)
	case api.SourceBuild:
		if strings.TrimSpace(cfg.RegistryAddr) == "" {
			return "", fmt.Errorf("cluster config is missing registry_addr; re-run offload up/join or patch ~/.offload/clusters/%s.yaml", opts.Name)
		}
		contextDir := filepath.Clean(opts.ContextDir)
		dockerfile := normalizeDockerfilePath(opts.Dockerfile)

		if err := validateBuildContext(contextDir, dockerfile); err != nil {
			return "", err
		}

		ctx := context.Background()
		buildMeta, err := uploadBuildInputs(ctx, cfg, task.Artifact.Prefix, contextDir, dockerfile)
		if err != nil {
			return "", err
		}

		task.Build = &api.BuildSpec{
			ContextObject:    buildMeta.ContextObject,
			Dockerfile:       buildMeta.Dockerfile,
			DestinationImage: fmt.Sprintf("%s/offload-jobs/%s:latest", cfg.RegistryAddr, taskID),
		}
		task.Image = task.Build.DestinationImage

		if err := uploadBuildDescriptor(ctx, cfg, task, buildMeta.SHA256); err != nil {
			return "", err
		}
	}

	task.Normalize()
	if err := task.Validate(); err != nil {
		return "", err
	}
	if task.Mode == api.ModeJob {
		task.Replicas = 1
	}

	q := queue.NewClient(cfg.RedisAddr, cfg.RedisPassword)
	defer q.Close()
	ctx := context.Background()

	if err := q.Ping(ctx); err != nil {
		return "", err
	}
	if err := q.SeedTaskStatus(ctx, task); err != nil {
		return "", err
	}
	if err := q.EnqueueTask(ctx, task); err != nil {
		return "", err
	}

	return taskID, nil
}

func newRunCommand() *cobra.Command {
	var (
		name       string
		mode       string
		manifest   string
		command    string
		image      string
		contextDir string
		dockerfile string
		envPairs   []string
		cpu        string
		memory     string
		replicas   int32
		maxRetries int
	)

	cmd := &cobra.Command{
		Use:   "run",
		Short: "Submit a task to Offload queue",
		RunE: func(cmd *cobra.Command, args []string) error {
			flagOptions := runOptions{
				Name:       name,
				Mode:       mode,
				Command:    command,
				Image:      image,
				ContextDir: contextDir,
				Dockerfile: dockerfile,
				EnvPairs:   envPairs,
				CPU:        cpu,
				Memory:     memory,
				Replicas:   replicas,
				MaxRetries: maxRetries,
			}

			opts := flagOptions
			if strings.TrimSpace(manifest) != "" {
				manifestOptions, err := loadTaskManifest(manifest)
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
			}
			applyRunOptionDefaults(&opts)

			taskID, err := runTask(runOptions{
				Name:       opts.Name,
				Mode:       opts.Mode,
				Command:    opts.Command,
				Image:      opts.Image,
				ContextDir: opts.ContextDir,
				Dockerfile: opts.Dockerfile,
				EnvPairs:   opts.EnvPairs,
				CPU:        opts.CPU,
				Memory:     opts.Memory,
				Replicas:   opts.Replicas,
				MaxRetries: opts.MaxRetries,
			})
			if err != nil {
				return err
			}
			cmd.Println(taskID)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().StringVar(&mode, "mode", string(api.ModeJob), "Task mode: job|statefulset")
	cmd.Flags().StringVarP(&manifest, "file", "f", "", "Task manifest path (YAML or JSON)")
	cmd.Flags().StringVar(&command, "cmd", "", "Command to execute (required for source=command, optional override for image/build)")
	cmd.Flags().StringVar(&image, "image", "", "Prebuilt runtime image reference")
	cmd.Flags().StringVar(&contextDir, "context", "", "Docker build context directory")
	cmd.Flags().StringVar(&dockerfile, "dockerfile", "Dockerfile", "Path to Dockerfile relative to --context")
	cmd.Flags().StringArrayVar(&envPairs, "env", nil, "Environment variable in KEY=VALUE format (repeatable)")
	cmd.Flags().StringVar(&cpu, "cpu", "500m", "CPU request/limit")
	cmd.Flags().StringVar(&memory, "memory", "512Mi", "Memory request/limit")
	cmd.Flags().Int32Var(&replicas, "replicas", 1, "Replica count for statefulset mode")
	cmd.Flags().IntVar(&maxRetries, "max-retries", 2, "Maximum retries for failed task scheduling/execution")
	return cmd
}

func determineTaskSource(command, image, contextDir, dockerfile string) (api.Source, error) {
	hasCmd := strings.TrimSpace(command) != ""
	hasImage := strings.TrimSpace(image) != ""
	hasContext := strings.TrimSpace(contextDir) != ""
	hasDockerfile := strings.TrimSpace(dockerfile) != "" && strings.TrimSpace(dockerfile) != "Dockerfile"

	switch {
	case hasImage && hasContext:
		return "", fmt.Errorf("--image and --context are mutually exclusive")
	case hasDockerfile && !hasContext:
		return "", fmt.Errorf("--dockerfile requires --context")
	case hasContext:
		return api.SourceBuild, nil
	case hasImage:
		return api.SourceImage, nil
	case hasCmd:
		return api.SourceCommand, nil
	default:
		return "", fmt.Errorf("one of --cmd, --image, or --context is required")
	}
}

func normalizeDockerfilePath(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "Dockerfile"
	}
	return filepath.ToSlash(filepath.Clean(v))
}

func validateBuildContext(contextDir, dockerfile string) error {
	info, err := os.Stat(contextDir)
	if err != nil {
		return fmt.Errorf("stat --context path: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("--context must be a directory")
	}

	absContext, err := filepath.Abs(contextDir)
	if err != nil {
		return fmt.Errorf("resolve --context path: %w", err)
	}
	dockerfilePath := filepath.Join(absContext, filepath.FromSlash(dockerfile))
	if _, err := os.Stat(dockerfilePath); err != nil {
		return fmt.Errorf("dockerfile %s not found under context: %w", dockerfile, err)
	}
	return nil
}

type buildContextMeta struct {
	ContextObject string
	Dockerfile    string
	SHA256        string
}

func uploadBuildInputs(ctx context.Context, cfg ClusterConfig, prefix, contextDir, dockerfile string) (buildContextMeta, error) {
	client, err := artifacts.NewClient(ctx, cfg.MinIOEndpoint, cfg.MinIOAccess, cfg.MinIOSecret, false, cfg.MinIOBucket)
	if err != nil {
		return buildContextMeta{}, err
	}

	archivePath, hash, err := createDeterministicContextArchive(contextDir)
	if err != nil {
		return buildContextMeta{}, err
	}
	defer os.Remove(archivePath)

	f, err := os.Open(archivePath)
	if err != nil {
		return buildContextMeta{}, fmt.Errorf("open context archive: %w", err)
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return buildContextMeta{}, fmt.Errorf("stat context archive: %w", err)
	}

	object := filepath.ToSlash(filepath.Join(prefix, "inputs", "context.tar.gz"))
	if err := client.UploadFile(ctx, object, f, stat.Size()); err != nil {
		return buildContextMeta{}, err
	}

	return buildContextMeta{
		ContextObject: object,
		Dockerfile:    dockerfile,
		SHA256:        hash,
	}, nil
}

func uploadBuildDescriptor(ctx context.Context, cfg ClusterConfig, task api.TaskSpec, sourceHash string) error {
	client, err := artifacts.NewClient(ctx, cfg.MinIOEndpoint, cfg.MinIOAccess, cfg.MinIOSecret, false, cfg.MinIOBucket)
	if err != nil {
		return err
	}

	body := map[string]string{
		"task_id":           task.ID,
		"context_object":    task.Build.ContextObject,
		"dockerfile":        task.Build.Dockerfile,
		"destination_image": task.Build.DestinationImage,
		"source_sha256":     sourceHash,
		"created_at":        time.Now().UTC().Format(time.RFC3339),
	}
	b, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal build descriptor: %w", err)
	}

	object := filepath.ToSlash(filepath.Join(task.Artifact.Prefix, "build", "build.json"))
	return client.UploadFile(ctx, object, bytes.NewReader(b), int64(len(b)))
}

func createDeterministicContextArchive(contextDir string) (string, string, error) {
	absContext, err := filepath.Abs(contextDir)
	if err != nil {
		return "", "", fmt.Errorf("resolve context directory: %w", err)
	}

	files := make([]string, 0, 64)
	err = filepath.WalkDir(absContext, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == absContext {
			return nil
		}
		rel, err := filepath.Rel(absContext, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", "", fmt.Errorf("walk context directory: %w", err)
	}
	sort.Strings(files)

	tmp, err := os.CreateTemp("", "offload-context-*.tar.gz")
	if err != nil {
		return "", "", fmt.Errorf("create temp archive: %w", err)
	}
	defer tmp.Close()

	hasher := sha256.New()
	mw := io.MultiWriter(tmp, hasher)
	gz := gzip.NewWriter(mw)
	gz.Name = ""
	gz.ModTime = time.Unix(0, 0)
	tw := tar.NewWriter(gz)

	epoch := time.Unix(0, 0)
	for _, rel := range files {
		path := filepath.Join(absContext, filepath.FromSlash(rel))
		info, err := os.Lstat(path)
		if err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return "", "", fmt.Errorf("stat context entry %s: %w", rel, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			_ = tw.Close()
			_ = gz.Close()
			return "", "", fmt.Errorf("symlink %s is not supported in build context", rel)
		}

		name := rel
		if info.IsDir() && !strings.HasSuffix(name, "/") {
			name += "/"
		}

		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return "", "", fmt.Errorf("create tar header for %s: %w", rel, err)
		}
		hdr.Name = name
		hdr.ModTime = epoch
		hdr.AccessTime = epoch
		hdr.ChangeTime = epoch
		hdr.Uid = 0
		hdr.Gid = 0
		hdr.Uname = ""
		hdr.Gname = ""

		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return "", "", fmt.Errorf("write tar header for %s: %w", rel, err)
		}
		if info.IsDir() {
			continue
		}

		f, err := os.Open(path)
		if err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return "", "", fmt.Errorf("open context file %s: %w", rel, err)
		}
		if _, err := io.Copy(tw, f); err != nil {
			_ = f.Close()
			_ = tw.Close()
			_ = gz.Close()
			return "", "", fmt.Errorf("archive context file %s: %w", rel, err)
		}
		_ = f.Close()
	}

	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return "", "", fmt.Errorf("close tar writer: %w", err)
	}
	if err := gz.Close(); err != nil {
		return "", "", fmt.Errorf("close gzip writer: %w", err)
	}

	return tmp.Name(), hex.EncodeToString(hasher.Sum(nil)), nil
}
