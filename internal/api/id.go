package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// NewTaskID creates a k8s-compatible task identifier.
func NewTaskID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return fmt.Sprintf("tsk-%d-%s", time.Now().UTC().Unix(), hex.EncodeToString(b)), nil
}
