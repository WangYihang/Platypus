package config_test

import (
	"strings"
	"testing"
)

// --cluster refuses to start without a replica secret of at least 32
// bytes: the replica channel listens on every interface by default.
func TestClusterNeedsLongReplicaSecret(t *testing.T) {
	base := map[string]string{
		"PLATYPUS_EXTERNAL_ADDR":   "platypus.example:9443",
		"PLATYPUS_CLUSTER":         "true",
		"PLATYPUS_DATABASE_URL":    "postgres://u:p@db:5432/platypus",
		"PLATYPUS_OBJECTS_BACKEND": "s3",
		"PLATYPUS_REPLICA_ID":      "r1",
	}
	with := func(secret string) map[string]string {
		env := map[string]string{"PLATYPUS_REPLICA_SECRET": secret}
		for k, v := range base {
			env[k] = v
		}
		return env
	}
	for _, bad := range []string{"", "short", strings.Repeat("x", 31)} {
		_, err := parseFromEnv(t, with(bad))
		if err == nil || !strings.Contains(err.Error(), "--replica-secret") {
			t.Errorf("secret of %d bytes: err = %v, want a --replica-secret error", len(bad), err)
		}
	}
	_, err := parseFromEnv(t, with(strings.Repeat("x", 32)))
	if err != nil && strings.Contains(err.Error(), "--replica-secret") {
		t.Errorf("32-byte secret refused: %v", err)
	}
}
