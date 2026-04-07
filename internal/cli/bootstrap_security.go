package cli

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"
)

type bootstrapCredentials struct {
	RedisPassword  string
	MinIOAccessKey string
	MinIOSecretKey string
}

func newBootstrapCredentials() (bootstrapCredentials, error) {
	redisSuffix, err := randomHex(12)
	if err != nil {
		return bootstrapCredentials{}, fmt.Errorf("generate redis password: %w", err)
	}
	accessSuffix, err := randomHex(6)
	if err != nil {
		return bootstrapCredentials{}, fmt.Errorf("generate minio access key: %w", err)
	}
	secretSuffix, err := randomHex(16)
	if err != nil {
		return bootstrapCredentials{}, fmt.Errorf("generate minio secret key: %w", err)
	}

	return bootstrapCredentials{
		RedisPassword:  "redis-" + redisSuffix,
		MinIOAccessKey: "offload" + accessSuffix,
		MinIOSecretKey: "minio-" + secretSuffix,
	}, nil
}

func randomHex(numBytes int) (string, error) {
	if numBytes <= 0 {
		return "", fmt.Errorf("numBytes must be > 0")
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func applyBootstrapSecret(kubeconfigPath, namespace string, creds bootstrapCredentials) error {
	manifest := fmt.Sprintf(`apiVersion: v1
kind: Secret
metadata:
  name: offload-secrets
  namespace: %s
type: Opaque
stringData:
  REDIS_PASSWORD: %s
  MINIO_ROOT_USER: %s
  MINIO_ROOT_PASSWORD: %s
`, namespace, creds.RedisPassword, creds.MinIOAccessKey, creds.MinIOSecretKey)

	return kubectlApplyStdin(kubeconfigPath, manifest)
}

func kubectlApplyStdin(kubeconfigPath, manifest string) error {
	cmd := exec.Command("kubectl", "--kubeconfig", kubeconfigPath, "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(manifest)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("kubectl apply -f - failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func rolloutRestartDeployments(kubeconfigPath, namespace string, names ...string) error {
	if len(names) == 0 {
		return nil
	}

	args := []string{"--kubeconfig", kubeconfigPath, "-n", namespace, "rollout", "restart"}
	for _, name := range names {
		args = append(args, "deployment/"+name)
	}
	cmd := exec.Command("kubectl", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("kubectl rollout restart failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func waitForDeploymentRollout(kubeconfigPath, namespace, name string) error {
	cmd := exec.Command("kubectl", "--kubeconfig", kubeconfigPath, "-n", namespace, "rollout", "status", "deployment/"+name, "--timeout=180s")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("kubectl rollout status failed for %s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}
