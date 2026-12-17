package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/WangYihang/Platypus/internal/utils/secretfile"
)

// minReplicaSecret is the shortest --replica-secret accepted.
const minReplicaSecret = 32

// resolveReplica loads --replica-secret-file and fills the replica id
// and advertise address defaults.
func (o *Options) resolveReplica() error {
	secret, err := secretfile.Resolve("--replica-secret", o.ReplicaSecret, o.ReplicaSecretFile)
	if err != nil {
		return err
	}
	o.ReplicaSecret = secret
	if !o.Cluster {
		return nil
	}
	host, _ := os.Hostname()
	if o.ReplicaID == "" {
		o.ReplicaID = host
	}
	if o.ReplicaAdvertise == "" && host != "" {
		if _, port, err := net.SplitHostPort(o.ReplicaListen); err == nil {
			o.ReplicaAdvertise = net.JoinHostPort(host, port)
		}
	}
	return nil
}

// IsPostgres reports whether --database-url selects PostgreSQL.
func (o *Options) IsPostgres() bool {
	u := strings.ToLower(strings.TrimSpace(o.DatabaseURL))
	return strings.HasPrefix(u, "postgres://") || strings.HasPrefix(u, "postgresql://")
}

// validateCluster: several replicas share state through PostgreSQL and
// the S3 object store, so --cluster refuses SQLite and local storage.
func (o *Options) validateCluster() error {
	if !o.Cluster {
		return nil
	}
	var errs []error
	if !o.IsPostgres() {
		errs = append(errs, errors.New("--cluster (PLATYPUS_CLUSTER) needs --database-url postgres://...: SQLite is a single-server database"))
	}
	if o.ObjectsBackend != "s3" {
		errs = append(errs, errors.New("--cluster (PLATYPUS_CLUSTER) needs --objects-backend s3: local object storage is not shared between replicas"))
	}
	if len(o.ReplicaSecret) < minReplicaSecret {
		errs = append(errs, fmt.Errorf("--cluster (PLATYPUS_CLUSTER) needs --replica-secret (PLATYPUS_REPLICA_SECRET or _FILE) of at least %d characters, the same on every replica; generate one with: openssl rand -hex 32", minReplicaSecret))
	}
	if strings.TrimSpace(o.ReplicaID) == "" {
		errs = append(errs, errors.New("--replica-id (PLATYPUS_REPLICA_ID) is empty and the hostname is unknown"))
	}
	if err := checkHostPort(o.ReplicaListen, false); err != nil {
		errs = append(errs, fmt.Errorf("--replica-listen (PLATYPUS_REPLICA_LISTEN) %q: %w", o.ReplicaListen, err))
	}
	if err := checkHostPort(o.ReplicaAdvertise, true); err != nil {
		errs = append(errs, fmt.Errorf("--replica-advertise (PLATYPUS_REPLICA_ADVERTISE) %q: %w; example: 10.0.3.7:9444", o.ReplicaAdvertise, err))
	}
	return errors.Join(errs...)
}
