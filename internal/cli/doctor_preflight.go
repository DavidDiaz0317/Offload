package cli

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/offloadml/offload/internal/cluster"
	"github.com/offloadml/offload/internal/kube"
	"github.com/offloadml/offload/internal/queue"
)

type diagnosticCheck struct {
	Name   string
	Passed bool
	Detail string
}

func printDiagnostics(cmd *cobra.Command, checks []diagnosticCheck) bool {
	hasFailure := false
	for _, c := range checks {
		status := "PASS"
		if !c.Passed {
			status = "FAIL"
			hasFailure = true
		}
		cmd.Printf("[%s] %s", status, c.Name)
		if strings.TrimSpace(c.Detail) != "" {
			cmd.Printf(": %s", c.Detail)
		}
		cmd.Println()
	}
	return hasFailure
}

func runAdminPreflight(server string, workers []string, sshKeyPath string, requireTailscale bool) []diagnosticCheck {
	checks := make([]diagnosticCheck, 0, 8+len(workers)*2)

	checks = append(checks, commandCheck("ssh"), commandCheck("kubectl"))
	if requireTailscale {
		checks = append(checks, commandCheck("tailscale"))
	}
	checks = append(checks, fileReadableCheck("ssh key", sshKeyPath))

	targets := append([]string{server}, workers...)
	for _, raw := range targets {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		target, err := cluster.ParseTarget(raw)
		if err != nil {
			checks = append(checks, diagnosticCheck{
				Name:   fmt.Sprintf("target format %s", raw),
				Passed: false,
				Detail: err.Error(),
			})
			continue
		}

		if requireTailscale {
			checks = append(checks, diagnosticCheck{
				Name:   fmt.Sprintf("tailscale host %s", target.Host),
				Passed: isLikelyTailscaleHost(target.Host),
				Detail: "expected 100.x.y.z, .ts.net, or tailscale IPv6",
			})
		}

		if strings.TrimSpace(sshKeyPath) == "" {
			continue
		}
		_, err = cluster.ExecSSH(target, filepath.Clean(sshKeyPath), "echo offload-preflight")
		checks = append(checks, diagnosticCheck{
			Name:   fmt.Sprintf("ssh batch to %s", target.String()),
			Passed: err == nil,
			Detail: errorString(err),
		})
	}

	return checks
}

func runNodePreflight(targetArg, sshKeyPath string, requireTailscale bool) []diagnosticCheck {
	checks := make([]diagnosticCheck, 0, 10)
	checks = append(checks, commandCheck("ssh"))
	checks = append(checks, fileReadableCheck("ssh key", sshKeyPath))

	target, err := cluster.ParseTarget(targetArg)
	if err != nil {
		checks = append(checks, diagnosticCheck{
			Name:   "target format",
			Passed: false,
			Detail: err.Error(),
		})
		return checks
	}

	if requireTailscale {
		checks = append(checks, diagnosticCheck{
			Name:   fmt.Sprintf("tailscale host %s", target.Host),
			Passed: isLikelyTailscaleHost(target.Host),
			Detail: "expected 100.x.y.z, .ts.net, or tailscale IPv6",
		})
	}

	sshKeyPath = filepath.Clean(sshKeyPath)
	_, err = cluster.ExecSSH(target, sshKeyPath, "echo offload-preflight")
	checks = append(checks, diagnosticCheck{
		Name:   "ssh batch connectivity",
		Passed: err == nil,
		Detail: errorString(err),
	})
	if err != nil {
		return checks
	}

	remoteCmds := []struct {
		name string
		cmd  string
	}{
		{name: "remote sudo", cmd: "command -v sudo >/dev/null"},
		{name: "remote curl", cmd: "command -v curl >/dev/null"},
		{name: "remote openssh-server", cmd: "systemctl is-enabled ssh >/dev/null 2>&1 || systemctl is-enabled sshd >/dev/null 2>&1"},
		{name: "remote tailscale", cmd: "command -v tailscale >/dev/null"},
	}
	for _, rc := range remoteCmds {
		_, rcErr := cluster.ExecSSH(target, sshKeyPath, rc.cmd)
		checks = append(checks, diagnosticCheck{
			Name:   rc.name,
			Passed: rcErr == nil,
			Detail: errorString(rcErr),
		})
	}

	return checks
}

func runUserPreflight(cfg ClusterConfig) []diagnosticCheck {
	checks := make([]diagnosticCheck, 0, 8)
	checks = append(checks, fileReadableCheck("kubeconfig", cfg.Kubeconfig))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	clientset, _, err := kube.ClientsetFromKubeconfig(cfg.Kubeconfig)
	if err != nil {
		checks = append(checks, diagnosticCheck{
			Name:   "kubernetes client",
			Passed: false,
			Detail: err.Error(),
		})
	} else {
		_, nsErr := clientset.CoreV1().Pods(cfg.Namespace).List(ctx, metav1.ListOptions{Limit: 1})
		checks = append(checks, diagnosticCheck{
			Name:   fmt.Sprintf("kubernetes namespace %s access", cfg.Namespace),
			Passed: nsErr == nil,
			Detail: errorString(nsErr),
		})
	}

	q := queue.NewClient(cfg.RedisAddr, cfg.RedisPassword)
	pingErr := q.Ping(ctx)
	_ = q.Close()
	checks = append(checks, diagnosticCheck{
		Name:   fmt.Sprintf("redis %s", cfg.RedisAddr),
		Passed: pingErr == nil,
		Detail: errorString(pingErr),
	})

	minioErr := checkMinIOBucket(ctx, cfg)
	checks = append(checks, diagnosticCheck{
		Name:   fmt.Sprintf("minio %s", cfg.MinIOEndpoint),
		Passed: minioErr == nil,
		Detail: errorString(minioErr),
	})

	if strings.TrimSpace(cfg.RegistryAddr) != "" {
		conn, err := net.DialTimeout("tcp", cfg.RegistryAddr, 4*time.Second)
		if conn != nil {
			_ = conn.Close()
		}
		checks = append(checks, diagnosticCheck{
			Name:   fmt.Sprintf("registry %s reachable", cfg.RegistryAddr),
			Passed: err == nil,
			Detail: errorString(err),
		})
	}

	return checks
}

func checkMinIOBucket(ctx context.Context, cfg ClusterConfig) error {
	mc, err := minio.New(cfg.MinIOEndpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.MinIOAccess, cfg.MinIOSecret, ""),
		Secure: false,
	})
	if err != nil {
		return fmt.Errorf("create minio client: %w", err)
	}
	exists, err := mc.BucketExists(ctx, cfg.MinIOBucket)
	if err != nil {
		return fmt.Errorf("bucket check: %w", err)
	}
	if !exists {
		return fmt.Errorf("bucket %q does not exist", cfg.MinIOBucket)
	}
	return nil
}

func commandCheck(name string) diagnosticCheck {
	err := ensureLocalCommand(name)
	return diagnosticCheck{
		Name:   fmt.Sprintf("local command %s", name),
		Passed: err == nil,
		Detail: errorString(err),
	}
}

func fileReadableCheck(label, path string) diagnosticCheck {
	if strings.TrimSpace(path) == "" {
		return diagnosticCheck{Name: label, Passed: false, Detail: "path is empty"}
	}
	p := filepath.Clean(path)
	if _, err := os.Stat(p); err != nil {
		return diagnosticCheck{Name: label, Passed: false, Detail: err.Error()}
	}
	return diagnosticCheck{Name: label, Passed: true, Detail: p}
}

func isLikelyTailscaleHost(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" {
		return false
	}
	if strings.HasSuffix(host, ".ts.net") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4[0] == 100
	}
	return strings.HasPrefix(host, "fd7a:115c:a1e0:")
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
