package cli

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	inviteAPIVersion = "offloadml.dev/v1alpha1"
	inviteKind       = "InviteBundle"
)

// InviteBundle is the portable user onboarding contract.
type InviteBundle struct {
	APIVersion string `yaml:"api_version"`
	Kind       string `yaml:"kind"`

	BundleID    string `yaml:"bundle_id"`
	ClusterName string `yaml:"cluster_name"`
	IssuedAt    string `yaml:"issued_at"`
	ExpiresAt   string `yaml:"expires_at"`
	Namespace   string `yaml:"namespace"`

	RedisAddr     string `yaml:"redis_addr"`
	RedisPassword string `yaml:"redis_password"`

	MinIOEndpoint string `yaml:"minio_endpoint"`
	MinIOAccess   string `yaml:"minio_access"`
	MinIOSecret   string `yaml:"minio_secret"`
	MinIOBucket   string `yaml:"minio_bucket"`

	RegistryAddr      string `yaml:"registry_addr"`
	KubeconfigBase64  string `yaml:"kubeconfig_b64"`
	AllowLogs         bool   `yaml:"allow_logs"`
	TailscaleRequired bool   `yaml:"tailscale_required"`
}

func (b InviteBundle) Validate(now time.Time) error {
	if b.APIVersion != inviteAPIVersion {
		return fmt.Errorf("unsupported api_version %q", b.APIVersion)
	}
	if b.Kind != inviteKind {
		return fmt.Errorf("unsupported kind %q", b.Kind)
	}
	required := map[string]string{
		"bundle_id":      b.BundleID,
		"cluster_name":   b.ClusterName,
		"issued_at":      b.IssuedAt,
		"expires_at":     b.ExpiresAt,
		"namespace":      b.Namespace,
		"redis_addr":     b.RedisAddr,
		"redis_password": b.RedisPassword,
		"minio_endpoint": b.MinIOEndpoint,
		"minio_access":   b.MinIOAccess,
		"minio_secret":   b.MinIOSecret,
		"minio_bucket":   b.MinIOBucket,
		"registry_addr":  b.RegistryAddr,
		"kubeconfig_b64": b.KubeconfigBase64,
	}
	for key, val := range required {
		if strings.TrimSpace(val) == "" {
			return fmt.Errorf("bundle field %q is required", key)
		}
	}

	expiresAt, err := time.Parse(time.RFC3339, b.ExpiresAt)
	if err != nil {
		return fmt.Errorf("parse expires_at: %w", err)
	}
	if now.After(expiresAt) {
		return fmt.Errorf("invite bundle %s expired at %s", b.BundleID, expiresAt.Format(time.RFC3339))
	}

	if _, err := time.Parse(time.RFC3339, b.IssuedAt); err != nil {
		return fmt.Errorf("parse issued_at: %w", err)
	}

	return nil
}

func newInviteBundleID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate invite id: %w", err)
	}
	return "inv-" + hex.EncodeToString(buf), nil
}

func marshalYAML(v any) ([]byte, error) {
	data, err := yaml.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal yaml: %w", err)
	}
	return data, nil
}

type InviteIndex struct {
	ClusterName string              `yaml:"cluster_name"`
	Invites     []InviteIndexRecord `yaml:"invites"`
}

type InviteIndexRecord struct {
	BundleID       string `yaml:"bundle_id"`
	ServiceAccount string `yaml:"service_account"`
	RoleBinding    string `yaml:"role_binding"`
	CreatedAt      string `yaml:"created_at"`
	ExpiresAt      string `yaml:"expires_at"`
	Revoked        bool   `yaml:"revoked"`
}

func inviteIndexDir() (string, error) {
	base, err := offloadHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "invites"), nil
}

func inviteIndexPath(clusterName string) (string, error) {
	dir, err := inviteIndexDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, clusterName+".yaml"), nil
}

func loadInviteIndex(clusterName string) (InviteIndex, error) {
	path, err := inviteIndexPath(clusterName)
	if err != nil {
		return InviteIndex{}, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return InviteIndex{ClusterName: clusterName, Invites: []InviteIndexRecord{}}, nil
	}
	if err != nil {
		return InviteIndex{}, fmt.Errorf("read invite index: %w", err)
	}
	var idx InviteIndex
	if err := yaml.Unmarshal(data, &idx); err != nil {
		return InviteIndex{}, fmt.Errorf("decode invite index: %w", err)
	}
	if idx.ClusterName == "" {
		idx.ClusterName = clusterName
	}
	if idx.Invites == nil {
		idx.Invites = []InviteIndexRecord{}
	}
	return idx, nil
}

func saveInviteIndex(idx InviteIndex) error {
	dir, err := inviteIndexDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create invite index directory: %w", err)
	}
	path, err := inviteIndexPath(idx.ClusterName)
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(idx)
	if err != nil {
		return fmt.Errorf("marshal invite index: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write invite index: %w", err)
	}
	return nil
}

func upsertInviteRecord(idx *InviteIndex, rec InviteIndexRecord) {
	for i := range idx.Invites {
		if idx.Invites[i].BundleID == rec.BundleID {
			idx.Invites[i] = rec
			return
		}
	}
	idx.Invites = append(idx.Invites, rec)
}

func markInviteRevoked(idx *InviteIndex, bundleID string) (InviteIndexRecord, bool) {
	for i := range idx.Invites {
		if idx.Invites[i].BundleID == bundleID {
			idx.Invites[i].Revoked = true
			return idx.Invites[i], true
		}
	}
	return InviteIndexRecord{}, false
}
