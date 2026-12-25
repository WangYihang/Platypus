package operations

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// What the answer for a big screen costs with many hosts, an hour of usage and
// an alert on each tenth:
//
//	go test ./internal/operations -run '^$' -bench Display -benchtime 5x
//
// (PLATYPUS_TEST_DB=postgres for PostgreSQL). "new" has a new average hour, as
// once a minute, "same hour" is the answer after ten seconds.
func BenchmarkDisplay(b *testing.B) {
	for _, hosts := range []int{1000, 5000} {
		db := storagetest.OpenDB(b)
		fleet := storagetest.SeedFleet(b, db, 1, hosts)
		seedUsageHour(b, db, fleet.Hosts[0])
		svc := New(Deps{DB: db})
		c := &Caller{UserID: fleet.Admin.ID, Username: "scale"}
		c.Role = user.RoleAdmin
		call, err := svc.ProjectDisplay.authorized(context.Background(), c, &ProjectRequest{Project: "p000"})
		if err != nil {
			b.Fatal(err)
		}
		kinds, err := svc.visibleAlertKinds(b.Context(), call)
		if err != nil {
			b.Fatal(err)
		}
		var last *Display
		b.Run(fmt.Sprint(hosts, " new"), func(b *testing.B) {
			for b.Loop() {
				if last, err = svc.makeDisplay(b.Context(), call, kinds, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprint(hosts, " same hour"), func(b *testing.B) {
			for b.Loop() {
				if _, err = svc.makeDisplay(b.Context(), call, kinds, last); err != nil {
					b.Fatal(err)
				}
			}
		})
		if last.Usage.CPU.Hosts != hosts || len(last.Usage.Hour) < 58 || last.Alerts.Open != hosts/10 {
			b.Errorf("%d hosts with usage, %d minutes, %d alerts", last.Usage.CPU.Hosts, len(last.Usage.Hour), last.Alerts.Open)
		}
	}
}

func seedUsageHour(b *testing.B, db *storage.DB, hosts []*storage.Host) {
	b.Helper()
	now := time.Now().UTC().Truncate(time.Minute)
	for m := range 62 {
		rows := make([]storage.UsageRow, len(hosts))
		for i, h := range hosts {
			v := &storage.UsageValue{Avg: float64((i*7 + m) % 100), Max: 100}
			rows[i] = storage.UsageRow{HostID: h.ID, HostUsage: storage.HostUsage{At: now.Add(time.Duration(m-61) * time.Minute), Disks: map[string]float64{"/": 40, "/boot": 30, "/data": float64(i % 100)}}}
			rows[i].Values[storage.UsageCPU], rows[i].Values[storage.UsageMemory] = v, v
		}
		for from := 0; from < len(rows); from += 100 {
			if err := db.HostUsage().Insert(b.Context(), storage.UsageMinutes, rows[from:min(from+100, len(rows))]); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := db.Alerts().EnsureBuiltinRules(b.Context(), "", alerts.BuiltinRules(), now); err != nil {
		b.Fatal(err)
	}
	rules, err := db.Alerts().EnabledRules(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	var raise []storage.AlertRaise
	for i := 0; i < len(hosts); i += 10 {
		raise = append(raise, storage.AlertRaise{Rule: rules[0], HostID: hosts[i].ID, Subject: hosts[i].ID, Severity: []string{"high", "medium", "low"}[i/10%3], Title: "t"})
	}
	if err := db.Alerts().Apply(b.Context(), storage.AlertChanges{Raise: raise}, now); err != nil {
		b.Fatal(err)
	}
}
