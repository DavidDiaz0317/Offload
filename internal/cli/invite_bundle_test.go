package cli

import (
	"testing"
	"time"
)

func TestInviteBundleValidate(t *testing.T) {
	now := time.Date(2026, 2, 26, 0, 0, 0, 0, time.UTC)
	bundle := InviteBundle{
		APIVersion:        inviteAPIVersion,
		Kind:              inviteKind,
		BundleID:          "inv-abc123",
		ClusterName:       "demo",
		IssuedAt:          now.Add(-time.Minute).Format(time.RFC3339),
		ExpiresAt:         now.Add(time.Hour).Format(time.RFC3339),
		Namespace:         "offload-system",
		RedisAddr:         "100.100.100.10:30379",
		RedisPassword:     "secret",
		MinIOEndpoint:     "100.100.100.10:30900",
		MinIOAccess:       "offload",
		MinIOSecret:       "secret",
		MinIOBucket:       "offload-artifacts",
		RegistryAddr:      "100.100.100.10:32000",
		KubeconfigBase64:  "ZHVtbXk=",
		AllowLogs:         true,
		TailscaleRequired: true,
	}
	if err := bundle.Validate(now); err != nil {
		t.Fatalf("expected bundle to validate, got error: %v", err)
	}
}

func TestInviteBundleValidateExpired(t *testing.T) {
	now := time.Date(2026, 2, 26, 0, 0, 0, 0, time.UTC)
	bundle := InviteBundle{
		APIVersion:        inviteAPIVersion,
		Kind:              inviteKind,
		BundleID:          "inv-abc123",
		ClusterName:       "demo",
		IssuedAt:          now.Add(-2 * time.Hour).Format(time.RFC3339),
		ExpiresAt:         now.Add(-time.Hour).Format(time.RFC3339),
		Namespace:         "offload-system",
		RedisAddr:         "100.100.100.10:30379",
		RedisPassword:     "secret",
		MinIOEndpoint:     "100.100.100.10:30900",
		MinIOAccess:       "offload",
		MinIOSecret:       "secret",
		MinIOBucket:       "offload-artifacts",
		RegistryAddr:      "100.100.100.10:32000",
		KubeconfigBase64:  "ZHVtbXk=",
		AllowLogs:         true,
		TailscaleRequired: true,
	}
	if err := bundle.Validate(now); err == nil {
		t.Fatalf("expected expired bundle validation error")
	}
}
