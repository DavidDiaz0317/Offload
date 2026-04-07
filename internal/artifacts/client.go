package artifacts

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Client wraps MinIO operations needed by Offload CLI/runner.
type Client struct {
	mc     *minio.Client
	bucket string
}

func NewClient(ctx context.Context, endpoint, accessKey, secretKey string, useSSL bool, bucket string) (*Client, error) {
	mc, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client: %w", err)
	}

	exists, err := mc.BucketExists(ctx, bucket)
	if err != nil {
		return nil, fmt.Errorf("check bucket %s: %w", bucket, err)
	}
	if !exists {
		if err := mc.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			return nil, fmt.Errorf("create bucket %s: %w", bucket, err)
		}
	}

	return &Client{mc: mc, bucket: bucket}, nil
}

func normalizeObjectName(path string) string {
	return strings.TrimLeft(strings.ReplaceAll(path, "\\", "/"), "/")
}

// UploadDir uploads all files from localDir under the prefix.
func (c *Client) UploadDir(ctx context.Context, localDir, prefix string) error {
	prefix = normalizeObjectName(prefix)
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	return filepath.Walk(localDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(localDir, path)
		if err != nil {
			return fmt.Errorf("build relative path: %w", err)
		}
		objectName := prefix + normalizeObjectName(rel)

		_, err = c.mc.FPutObject(ctx, c.bucket, objectName, path, minio.PutObjectOptions{})
		if err != nil {
			return fmt.Errorf("upload object %s: %w", objectName, err)
		}
		return nil
	})
}

// DownloadPrefix downloads all objects below prefix into outDir.
func (c *Client) DownloadPrefix(ctx context.Context, prefix, outDir string) error {
	prefix = normalizeObjectName(prefix)
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	for obj := range c.mc.ListObjects(ctx, c.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if obj.Err != nil {
			return fmt.Errorf("list objects: %w", obj.Err)
		}
		rel := strings.TrimPrefix(obj.Key, prefix)
		if rel == "" {
			continue
		}
		localPath := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
			return fmt.Errorf("create output dir: %w", err)
		}
		if err := c.mc.FGetObject(ctx, c.bucket, obj.Key, localPath, minio.GetObjectOptions{}); err != nil {
			return fmt.Errorf("download object %s: %w", obj.Key, err)
		}
	}

	return nil
}

// UploadFile uploads an io.Reader as a single object.
func (c *Client) UploadFile(ctx context.Context, objectName string, reader io.Reader, size int64) error {
	objectName = normalizeObjectName(objectName)
	_, err := c.mc.PutObject(ctx, c.bucket, objectName, reader, size, minio.PutObjectOptions{})
	if err != nil {
		return fmt.Errorf("upload object %s: %w", objectName, err)
	}
	return nil
}
