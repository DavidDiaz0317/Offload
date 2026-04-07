package cluster

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Target is a remote SSH host.
type Target struct {
	User string
	Host string
}

func (t Target) String() string {
	return fmt.Sprintf("%s@%s", t.User, t.Host)
}

// ParseTarget parses values like user@host.
func ParseTarget(input string) (Target, error) {
	parts := strings.Split(input, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return Target{}, fmt.Errorf("invalid ssh target %q, expected user@host", input)
	}
	return Target{User: parts[0], Host: parts[1]}, nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func heredocQuote(content string) string {
	return strings.ReplaceAll(content, "\r", "")
}

func offloadHomeDir() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("OFFLOAD_HOME")); custom != "" {
		return filepath.Clean(custom), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".offload"), nil
}

func knownHostsPath() (string, error) {
	base, err := offloadHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "ssh", "known_hosts"), nil
}

func ensureKnownHostsFile() (string, error) {
	path, err := knownHostsPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create ssh state directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE, 0o600)
	if err != nil {
		return "", fmt.Errorf("create known_hosts file: %w", err)
	}
	if closeErr := f.Close(); closeErr != nil {
		return "", fmt.Errorf("close known_hosts file: %w", closeErr)
	}
	_ = os.Chmod(path, 0o600)
	return path, nil
}

// ExecSSH runs a command over ssh and returns stdout.
func ExecSSH(target Target, sshKeyPath, command string) (string, error) {
	knownHosts, err := ensureKnownHostsFile()
	if err != nil {
		return "", err
	}

	args := []string{
		"-i", sshKeyPath,
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile=" + knownHosts,
		"-o", "UpdateHostKeys=yes",
		"-o", "BatchMode=yes",
		target.String(),
		command,
	}
	cmd := exec.Command("ssh", args...)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("ssh %s: %w: %s", target.String(), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// InstallK3sServer installs a k3s server on the target host.
func InstallK3sServer(target Target, sshKeyPath, version string) error {
	if version == "" {
		version = "v1.30.4+k3s1"
	}
	cmd := fmt.Sprintf("sudo sh -c \"curl -sfL https://get.k3s.io | INSTALL_K3S_VERSION=%s sh -\"", shellQuote(version))
	if _, err := ExecSSH(target, sshKeyPath, cmd); err != nil {
		return fmt.Errorf("install k3s server: %w", err)
	}
	return nil
}

// ServerToken fetches the k3s server join token.
func ServerToken(target Target, sshKeyPath string) (string, error) {
	out, err := ExecSSH(target, sshKeyPath, "sudo cat /var/lib/rancher/k3s/server/node-token")
	if err != nil {
		return "", fmt.Errorf("read server token: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// ServerKubeconfig fetches the server kubeconfig.
func ServerKubeconfig(target Target, sshKeyPath string) (string, error) {
	out, err := ExecSSH(target, sshKeyPath, "sudo cat /etc/rancher/k3s/k3s.yaml")
	if err != nil {
		return "", fmt.Errorf("read server kubeconfig: %w", err)
	}
	return out, nil
}

// InstallK3sAgent installs a worker agent on target.
func InstallK3sAgent(target Target, sshKeyPath, serverHost, token string) error {
	cmd := fmt.Sprintf("sudo sh -c \"curl -sfL https://get.k3s.io | K3S_URL=%s K3S_TOKEN=%s sh -\"", shellQuote("https://"+serverHost+":6443"), shellQuote(token))
	if _, err := ExecSSH(target, sshKeyPath, cmd); err != nil {
		return fmt.Errorf("install k3s agent: %w", err)
	}
	return nil
}

// ConfigureK3sRegistryMirror writes /etc/rancher/k3s/registries.yaml so k3s
// nodes can pull from an insecure local registry endpoint.
func ConfigureK3sRegistryMirror(target Target, sshKeyPath, registryAddr string) error {
	if strings.TrimSpace(registryAddr) == "" {
		return fmt.Errorf("registry address is required")
	}
	content := fmt.Sprintf(`mirrors:
  "%s":
    endpoint:
      - "http://%s"
configs:
  "%s":
    tls:
      insecure_skip_verify: true
`, registryAddr, registryAddr, registryAddr)

	cmd := fmt.Sprintf("sudo mkdir -p /etc/rancher/k3s && cat <<'EOF' | sudo tee /etc/rancher/k3s/registries.yaml >/dev/null\n%sEOF", heredocQuote(content))
	if _, err := ExecSSH(target, sshKeyPath, cmd); err != nil {
		return fmt.Errorf("configure k3s registries on %s: %w", target.String(), err)
	}
	return nil
}
