package inventory

import (
	"context"
	"errors"
	"hash/fnv"
	"time"

	"github.com/WangYihang/Platypus/internal/autostart"
	"github.com/WangYihang/Platypus/internal/containers"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// retryBase is the first retry delay after a failed collection; it
// doubles per consecutive failure up to the schedule interval.
const retryBase = 5 * time.Minute

// RefreshEnvironment collects the host's environment and records the
// attempt in host_inventory_status (#461).
func RefreshEnvironment(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, trigger string,
) (*Snapshot, error) {
	snap, err := CollectEnvironment(ctx, svc, db, host)
	// The snapshot carries its own notes (Snapshot.Errors).
	recordAttempt(db, host, storage.InventoryKindEnv, trigger, err, nil)
	return snap, err
}

// RefreshCommandHistory collects the host's command history and
// records the attempt, with the collector's warnings, in
// host_inventory_status (#461, #512).
func RefreshCommandHistory(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, trigger string,
) (HistoryCollection, error) {
	res, err := CollectCommandHistoryResult(ctx, svc, db, host)
	recordAttempt(db, host, storage.InventoryKindHistory, trigger, err, res.Warnings)
	return res, err
}

// RefreshSSHAudit collects the host's SSH audit and records the
// attempt, with the notes it also returns, in host_inventory_status
// (#444).
func RefreshSSHAudit(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, trigger string,
) (*sshaudit.Audit, []string, error) {
	audit, err := CollectSSHAudit(ctx, svc, db, host)
	warnings := sshStatusWarnings(audit)
	recordAttempt(db, host, storage.InventoryKindSSHAudit, trigger, err, warnings)
	return audit, warnings, err
}

// RefreshAutostart collects what starts by itself on the host and
// records the attempt, with the notes it also returns (#443).
func RefreshAutostart(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, trigger string,
) (*autostart.Audit, []string, error) {
	audit, err := CollectAutostart(ctx, svc, db, host)
	warnings := autostartStatusWarnings(audit)
	recordAttempt(db, host, storage.InventoryKindAutostart, trigger, err, warnings)
	return audit, warnings, err
}

// RefreshContainers collects the host's containers and images and records
// the attempt, with the notes it also returns (#446).
func RefreshContainers(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, trigger string,
) (*containers.Audit, []string, error) {
	audit, err := CollectContainers(ctx, svc, db, host)
	warnings := containersStatusWarnings(audit)
	recordAttempt(db, host, storage.InventoryKindContainers, trigger, err, warnings)
	return audit, warnings, err
}

// RefreshAuthEvents collects the host's login events and records the
// attempt, with the warnings it also returns, in host_inventory_status
// (#445).
func RefreshAuthEvents(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, trigger string,
) (AuthCollection, error) {
	res, err := CollectAuthEvents(ctx, svc, db, host)
	recordAttempt(db, host, storage.InventoryKindAuthEvents, trigger, err, res.Warnings)
	return res, err
}

// Offline reports whether err means the agent was not reachable, which
// is not recorded as a failed collection.
func Offline(err error) bool {
	var nc *core.ErrAgentNotConnected
	return errors.As(err, &nc) || errors.Is(err, ErrNoAgent)
}

// recordAttempt stores the outcome. It uses its own context so a
// collection cancelled by its deadline is still recorded as failed.
func recordAttempt(db *storage.DB, host *storage.Host, kind, trigger string, err error, warnings []string) {
	if host == nil || Offline(err) {
		return
	}
	msg := ""
	if err != nil {
		msg = hostaudit.OneLine(err.Error()) // with what the agent answered
	}
	// A failure that is not recorded is not retried, so try again when the
	// database is busy.
	var rerr error
	for range recordTries {
		if rerr = record(db, host, kind, trigger, msg, warnings); rerr == nil {
			return
		}
	}
	log.L.Warn("host inventory: record status failed", "host_id", host.ID, "kind", kind, "error", rerr.Error())
}

const recordTries = 3

func record(db *storage.DB, host *storage.Host, kind, trigger, msg string, warnings []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	version := ""
	switch p, err := db.HostPlugins().Get(ctx, host.ID, PluginFor(kind, host.OS)); {
	case err == nil:
		version = p.Version
	case !errors.Is(err, storage.ErrNotFound):
		return err
	}
	return db.InventoryStatuses().RecordFrom(ctx, host.ID, host.ProjectID, kind, trigger, time.Now().UTC().Unix(), msg, warnings, version)
}

// NextRun is when the scheduler next collects kind on hostID given the
// last attempt st (nil when never collected) and the schedule
// interval: never collected is due now (0); after a failure, a
// backoff from the last attempt; otherwise the host's next turn. Every
// host and kind has its turn at a time of its own within the interval,
// so the fleet is spread over it however the hosts connected. A turn
// that comes within a tenth of the interval of the last success is
// left out.
func NextRun(st *storage.InventoryStatus, hostID, kind string, interval time.Duration) int64 {
	if st == nil || st.LastAttemptUnix == 0 {
		return 0
	}
	if st.ConsecutiveFailures > 0 {
		return st.LastAttemptUnix + int64(backoff(st.ConsecutiveFailures, interval).Seconds())
	}
	every := int64(interval.Seconds())
	h := fnv.New64a()
	_, _ = h.Write([]byte(hostID + "/" + kind))
	turn := int64(h.Sum64() % uint64(every))
	from := st.LastSuccessUnix + every/10
	return from + ((turn-from)%every+every)%every
}

func backoff(failures int, interval time.Duration) time.Duration {
	d := retryBase
	for i := 1; i < failures && d < interval; i++ {
		d *= 2
	}
	return min(d, interval)
}
