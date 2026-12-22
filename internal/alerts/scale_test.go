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

	on := ""
	if storagetest.Engine() == "postgres" {
		on = " ON host_inventory_status"
	}
	exec(`DROP TRIGGER alert_source_inventory_update` + on)
	per("record without trigger", record)
}
