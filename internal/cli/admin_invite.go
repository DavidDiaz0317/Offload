package cli

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	authv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/spf13/cobra"

	"github.com/offloadml/offload/internal/kube"
)

func newAdminInviteCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "invite",
		Short: "Create and revoke user invite bundles",
	}
	cmd.AddCommand(newAdminInviteCreateCommand())
	cmd.AddCommand(newAdminInviteRevokeCommand())
	return cmd
}

func newAdminInviteCreateCommand() *cobra.Command {
	var (
		name      string
		outPath   string
		expires   time.Duration
		allowLogs bool
	)

	cmd := &cobra.Command{
		Use:   "create",
		Short: "Generate a time-bound user invite bundle",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, resolvedName, err := loadResolvedClusterConfig(name)
			if err != nil {
				return err
			}
			name = resolvedName
			if outPath == "" {
				outPath = fmt.Sprintf("./offload-invite-%s.yaml", name)
			}
			outPath = filepath.Clean(outPath)

			clientset, _, err := kube.ClientsetFromKubeconfig(cfg.Kubeconfig)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			if err := ensureOffloadUserRoles(ctx, clientset, cfg.Namespace); err != nil {
				return err
			}

			bundleID, err := newInviteBundleID()
			if err != nil {
				return err
			}
			suffix := strings.TrimPrefix(bundleID, "inv-")
			saName := "offload-invite-" + suffix
			roleBindingName := "offload-invite-" + suffix
			roleName := "offload-user-client"
			if !allowLogs {
				roleName = "offload-user-client-nologs"
			}

			if err := createInviteServiceAccount(ctx, clientset, cfg.Namespace, saName); err != nil {
				return err
			}
			if err := createInviteRoleBinding(ctx, clientset, cfg.Namespace, roleBindingName, saName, roleName); err != nil {
				return err
			}

			if expires <= 0 {
				expires = 168 * time.Hour
			}
			expirationSeconds := int64(expires.Seconds())
			tokenResp, err := clientset.CoreV1().ServiceAccounts(cfg.Namespace).CreateToken(ctx, saName, &authv1.TokenRequest{
				Spec: authv1.TokenRequestSpec{
					ExpirationSeconds: &expirationSeconds,
				},
			}, metav1.CreateOptions{})
			if err != nil {
				return fmt.Errorf("create service account token: %w", err)
			}

			kubeconfigData, err := renderInviteKubeconfig(cfg.Kubeconfig, tokenResp.Status.Token)
			if err != nil {
				return err
			}

			now := time.Now().UTC()
			bundle := InviteBundle{
				APIVersion: inviteAPIVersion,
				Kind:       inviteKind,

				BundleID:          bundleID,
				ClusterName:       name,
				IssuedAt:          now.Format(time.RFC3339),
				ExpiresAt:         now.Add(expires).Format(time.RFC3339),
				Namespace:         cfg.Namespace,
				RedisAddr:         cfg.RedisAddr,
				RedisPassword:     cfg.RedisPassword,
				MinIOEndpoint:     cfg.MinIOEndpoint,
				MinIOAccess:       cfg.MinIOAccess,
				MinIOSecret:       cfg.MinIOSecret,
				MinIOBucket:       cfg.MinIOBucket,
				RegistryAddr:      cfg.RegistryAddr,
				KubeconfigBase64:  base64.StdEncoding.EncodeToString(kubeconfigData),
				AllowLogs:         allowLogs,
				TailscaleRequired: true,
			}
			if err := bundle.Validate(now); err != nil {
				return err
			}

			data, err := marshalYAML(bundle)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
				return fmt.Errorf("create invite output directory: %w", err)
			}
			if err := os.WriteFile(outPath, data, 0o600); err != nil {
				return fmt.Errorf("write invite bundle: %w", err)
			}

			idx, err := loadInviteIndex(name)
			if err != nil {
				return err
			}
			upsertInviteRecord(&idx, InviteIndexRecord{
				BundleID:       bundleID,
				ServiceAccount: saName,
				RoleBinding:    roleBindingName,
				CreatedAt:      now.Format(time.RFC3339),
				ExpiresAt:      now.Add(expires).Format(time.RFC3339),
				Revoked:        false,
			})
			if err := saveInviteIndex(idx); err != nil {
				return err
			}

			cmd.Printf("bundle_id=%s\n", bundleID)
			cmd.Printf("invite=%s\n", outPath)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().StringVar(&outPath, "out", "", "Output invite bundle path")
	cmd.Flags().DurationVar(&expires, "expires", 168*time.Hour, "Invite expiry duration (e.g. 168h)")
	cmd.Flags().BoolVar(&allowLogs, "allow-logs", true, "Allow users to stream logs")
	return cmd
}

func newAdminInviteRevokeCommand() *cobra.Command {
	var (
		name     string
		bundleID string
	)

	cmd := &cobra.Command{
		Use:   "revoke",
		Short: "Revoke an existing invite bundle",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(bundleID) == "" {
				return fmt.Errorf("--bundle-id is required")
			}

			resolvedName, err := resolveClusterName(name)
			if err != nil {
				return err
			}
			name = resolvedName

			idx, err := loadInviteIndex(name)
			if err != nil {
				return err
			}
			rec, ok := markInviteRevoked(&idx, bundleID)
			if !ok {
				return fmt.Errorf("bundle id %s not found in local invite index", bundleID)
			}

			cfg, err := loadClusterConfig(name)
			if err != nil {
				return err
			}
			clientset, _, err := kube.ClientsetFromKubeconfig(cfg.Kubeconfig)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			if rec.RoleBinding != "" {
				err := clientset.RbacV1().RoleBindings(cfg.Namespace).Delete(ctx, rec.RoleBinding, metav1.DeleteOptions{})
				if err != nil && !kerrors.IsNotFound(err) {
					return fmt.Errorf("delete rolebinding %s: %w", rec.RoleBinding, err)
				}
			}
			if rec.ServiceAccount != "" {
				err := clientset.CoreV1().ServiceAccounts(cfg.Namespace).Delete(ctx, rec.ServiceAccount, metav1.DeleteOptions{})
				if err != nil && !kerrors.IsNotFound(err) {
					return fmt.Errorf("delete service account %s: %w", rec.ServiceAccount, err)
				}
			}

			if err := saveInviteIndex(idx); err != nil {
				return err
			}

			cmd.Printf("revoked=%s\n", bundleID)
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Cluster name (defaults to current cluster)")
	cmd.Flags().StringVar(&bundleID, "bundle-id", "", "Invite bundle id to revoke")
	return cmd
}

func ensureOffloadUserRoles(ctx context.Context, clientset *kubernetes.Clientset, namespace string) error {
	roles := []*rbacv1.Role{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "offload-user-client",
				Namespace: namespace,
			},
			Rules: []rbacv1.PolicyRule{
				{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get", "list", "watch"}},
				{APIGroups: []string{""}, Resources: []string{"pods/log"}, Verbs: []string{"get"}},
				{APIGroups: []string{"batch"}, Resources: []string{"jobs"}, Verbs: []string{"get", "list", "watch"}},
				{APIGroups: []string{"apps"}, Resources: []string{"statefulsets"}, Verbs: []string{"get", "list", "watch"}},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "offload-user-client-nologs",
				Namespace: namespace,
			},
			Rules: []rbacv1.PolicyRule{
				{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get", "list", "watch"}},
				{APIGroups: []string{"batch"}, Resources: []string{"jobs"}, Verbs: []string{"get", "list", "watch"}},
				{APIGroups: []string{"apps"}, Resources: []string{"statefulsets"}, Verbs: []string{"get", "list", "watch"}},
			},
		},
	}
	for _, role := range roles {
		if _, err := clientset.RbacV1().Roles(namespace).Create(ctx, role, metav1.CreateOptions{}); err != nil && !kerrors.IsAlreadyExists(err) {
			return fmt.Errorf("create role %s: %w", role.Name, err)
		}
	}
	return nil
}

func createInviteServiceAccount(ctx context.Context, clientset *kubernetes.Clientset, namespace, name string) error {
	_, err := clientset.CoreV1().ServiceAccounts(namespace).Create(ctx, &corev1.ServiceAccount{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
	}, metav1.CreateOptions{})
	if err != nil && !kerrors.IsAlreadyExists(err) {
		return fmt.Errorf("create service account %s: %w", name, err)
	}
	return nil
}

func createInviteRoleBinding(ctx context.Context, clientset *kubernetes.Clientset, namespace, roleBindingName, serviceAccountName, roleName string) error {
	_, err := clientset.RbacV1().RoleBindings(namespace).Create(ctx, &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: roleBindingName, Namespace: namespace},
		Subjects: []rbacv1.Subject{
			{
				Kind:      "ServiceAccount",
				Name:      serviceAccountName,
				Namespace: namespace,
			},
		},
		RoleRef: rbacv1.RoleRef{
			APIGroup: "rbac.authorization.k8s.io",
			Kind:     "Role",
			Name:     roleName,
		},
	}, metav1.CreateOptions{})
	if err != nil && !kerrors.IsAlreadyExists(err) {
		return fmt.Errorf("create rolebinding %s: %w", roleBindingName, err)
	}
	return nil
}

func renderInviteKubeconfig(adminKubeconfigPath, bearerToken string) ([]byte, error) {
	cfg, err := clientcmd.LoadFromFile(adminKubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("load admin kubeconfig: %w", err)
	}

	if cfg.CurrentContext == "" {
		for name := range cfg.Contexts {
			cfg.CurrentContext = name
			break
		}
	}
	ctxCfg := cfg.Contexts[cfg.CurrentContext]
	if ctxCfg == nil {
		return nil, fmt.Errorf("admin kubeconfig has no current context")
	}
	clusterCfg := cfg.Clusters[ctxCfg.Cluster]
	if clusterCfg == nil {
		return nil, fmt.Errorf("admin kubeconfig missing cluster %q", ctxCfg.Cluster)
	}
	caData := clusterCfg.CertificateAuthorityData
	if len(caData) == 0 && strings.TrimSpace(clusterCfg.CertificateAuthority) != "" {
		readData, err := os.ReadFile(clusterCfg.CertificateAuthority)
		if err != nil {
			return nil, fmt.Errorf("read cluster certificate-authority file: %w", err)
		}
		caData = readData
	}

	restricted := clientcmdapi.Config{
		Kind:           "Config",
		APIVersion:     "v1",
		CurrentContext: "offload-user",
		Clusters: map[string]*clientcmdapi.Cluster{
			"offload-cluster": {
				Server:                   clusterCfg.Server,
				CertificateAuthorityData: caData,
				InsecureSkipTLSVerify:    clusterCfg.InsecureSkipTLSVerify,
			},
		},
		AuthInfos: map[string]*clientcmdapi.AuthInfo{
			"offload-user": {
				Token: bearerToken,
			},
		},
		Contexts: map[string]*clientcmdapi.Context{
			"offload-user": {
				Cluster:  "offload-cluster",
				AuthInfo: "offload-user",
			},
		},
	}

	data, err := clientcmd.Write(restricted)
	if err != nil {
		return nil, fmt.Errorf("serialize invite kubeconfig: %w", err)
	}
	return data, nil
}
