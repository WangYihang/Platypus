package alerts

import (
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// What alerts cost on a fleet of 5,000 hosts, per host:
//
//	go test ./internal/alerts -run '^$' -bench . -benchtime 1x
//
// (PLATYPUS_TEST_DB=postgres for PostgreSQL). record is the
// write that ends a collection, with and without the trigger; the rest is the engine's work.

const benchHosts = 5000

func BenchmarkFleet(b *testing.B) {
	db := storagetest.OpenDB(b)
	hosts := storagetest.SeedFleet(b, db, 1, benchHosts).Hosts[0]
	e := NewEngine(db, slog.New(slog.DiscardHandler))
	ctx := b.Context()
	must := func(err error) {
		if err != nil {
			b.Helper()
			b.Fatal(err)
		}
	}
	exec := func(q string) {
		_, err := db.ExecContext(ctx, q)
		must(err)
	}
	must(e.Timer(ctx))
	at := e.now().Unix()
	per := func(name string, f func()) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				f()
			}
			b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N*benchHosts), "µs/host")
		})
	}
	record := func() {
		at++
		for _, h := range hosts {
			must(db.InventoryStatuses().Record(ctx, h.ID, h.ProjectID, storage.InventoryKindSSHAudit, storage.InventoryTriggerSchedule, at, "", nil))
		}
	}
	poll := func() { must(e.Poll(ctx)) }

	for i, h := range hosts {
		keys := make([]*storage.SSHKey, 20)
		for k := range keys {
			keys[k] = &storage.SSHKey{Kind: storage.SSHKeyAuthorized, User: fmt.Sprint("user", k%5), Path: "/k", KeyType: "ssh-ed25519", Fingerprint: fmt.Sprintf("SHA256:%043d", i*100+k)}
		}
		must(db.SSHAudits().Save(ctx, &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: at, Payload: []byte(`{"rules_version":1}`), ContentHash: "a"},
			keys, func(storage.SharedKeys) []*storage.AuditFinding { return nil }))
	}
	open := func(kind string, want int) {
		n, err := db.Alerts().OpenBySeverity(ctx, hosts[0].ProjectID, []string{kind})
		must(err)
		if got := n[storage.SeverityHigh] + n[storage.SeverityMedium]; got != want {
			b.Fatalf("%d open %s alerts, want %d", got, kind, want)
		}
	}
	record()
	per("first evaluation", poll)
	per("record", record)
	per("unchanged", poll)
	exec(`UPDATE host_ssh_keys SET fingerprint = 'new' || host_id WHERE seq = 0`)
	exec(`UPDATE host_ssh_audits SET content_hash = 'b'`)
	record()
	open(storage.AlertSSHKeyAdded, 0)
	per("one new key each", poll)
	open(storage.AlertSSHKeyAdded, benchHosts)

	_, err := db.ExecContext(ctx, `UPDATE hosts SET last_seen_at = ?`, e.now().Add(-time.Hour).UTC())
	must(err)
	exec(`UPDATE alert_rules SET enabled = 1, active_from = 0`)
	per("all offline", func() { must(e.Timer(ctx)) })
	open(storage.AlertHostOffline, benchHosts)
	per("still offline", func() { must(e.Timer(ctx)) })

	// Every host has a full disk: the first round reads 15 minutes of each.
	exec(`UPDATE alert_rules SET enabled = 0 WHERE kind <> '` + storage.AlertUsageHigh + `'`)
	for m := range 15 {
		rows := make([]storage.UsageRow, len(hosts))
		for i, h := range hosts {
			rows[i] = storage.UsageRow{HostID: h.ID, HostUsage: storage.HostUsage{At: e.now().Truncate(time.Minute).Add(-time.Duration(m) * time.Minute), Disks: map[string]float64{"/": 95, "/a": 10, "/b": 20}}}
		}
		must(db.HostUsage().Insert(ctx, storage.UsageMinutes, rows))
	}
	per("all disks full", func() { must(e.Timer(ctx)) })
	open(storage.AlertUsageHigh, benchHosts)
	per("still full", func() { must(e.Timer(ctx)) })

	// 5 failed logins an hour on every host for the last week: more than
	// a preview reads.
	const week = 7 * 24
	if storagetest.Engine() == "postgres" {
		exec(`INSERT INTO host_auth_events (id, event_key, host_id, project_id, source, kind, ts_us, remote_ip, times, collected_at_unix)
			SELECT h.id || '-' || n, CAST(n AS TEXT), h.id, h.project_id, 'journal', 'login_failed', EXTRACT(EPOCH FROM now())::BIGINT * 1000000 - n * 3600000000::BIGINT, '203.0.113.9', 5, 0
			  FROM hosts h, generate_series(1, ` + fmt.Sprint(week) + `) n`)
	} else {
		exec(`WITH RECURSIVE s(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM s WHERE n < ` + fmt.Sprint(week) + `)
			INSERT INTO host_auth_events (id, event_key, host_id, project_id, source, kind, ts_us, remote_ip, times, collected_at_unix)
			SELECT h.id || '-' || n, CAST(n AS TEXT), h.id, h.project_id, 'journal', 'login_failed', unixepoch() * 1000000 - n * 3600000000, '203.0.113.9', 5, 0 FROM hosts h, s`)
	}
	for _, k := range Kinds {
		per("preview "+k.Name, func() {
			_, err := PreviewRule(ctx, db, NewRule(hosts[0].ProjectID, &k, k.Params, storage.AlertScope{}), e.now(), time.Minute)
			must(err)
		})
	}

	on := ""
	if storagetest.Engine() == "postgres" {
		on = " ON host_inventory_status"
	}
	exec(`DROP TRIGGER alert_source_inventory_update` + on)
	per("record without trigger", record)
}
