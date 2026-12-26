package inventory

import (
	"context"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestCollectServices(t *testing.T) {
	ctx := context.Background()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-services"
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	repo := db.HostAudits(storage.InventoryKindServices)
	collect := func(handle func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse) error {
		t.Helper()
		_, _, err := RefreshAudit(ctx, fakePluginAgent(t, host.AgentID, handle), db, host, storage.InventoryKindServices, storage.InventoryTriggerManual)
		return err
	}
	units := func(restarts int, active string) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return auditAgent(hostServices, item{"manager": "systemd", "items": []item{
			{"name": "db.service", "load": "loaded", "active": active, "sub": "x", "result": "exit-code", "restarts": 0, "exit_code": 2},
		}}, item{"manager": "systemd", "items": []item{
			{"name": "web.service", "load": "loaded", "active": "active", "sub": "running", "result": "success", "restarts": restarts},
			{"name": "web.timer", "load": "loaded", "active": "active", "sub": "waiting", "triggers": "web.service"},
		}})
	}
	problems := func() string {
		t.Helper()
		rows, err := db.QueryContext(ctx, `SELECT problem, name FROM host_problems WHERE host_id = ? ORDER BY problem`, host.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close() //nolint:errcheck // a test
		var out []string
		for rows.Next() {
			var problem, name string
			if err := rows.Scan(&problem, &name); err != nil {
				t.Fatal(err)
			}
			out = append(out, problem+" "+name)
		}
		return strings.Join(out, ", ")
	}

	for i, st := range []struct {
		restarts     int
		active, want string
	}{
		{0, "active", ""}, {4, "failed", "service_failed db.service, service_looping web.service"}, {4, "active", "service_looping web.service"},
	} {
		if err := collect(units(st.restarts, st.active)); err != nil {
			t.Fatal(err)
		}
		if got := problems(); got != st.want {
			t.Errorf("collection %d: %q, want %q", i, got, st.want)
		}
	}
	if _, _, total, err := repo.List(ctx, storage.AuditItemFilter{HostID: host.ID, Types: []string{"timer"}}, storage.PageOpts{}); err != nil || total != 1 {
		t.Errorf("timers: %d, %v", total, err)
	}

	// What says nothing about the services is an error, and keeps what is known.
	for want, handle := range map[string]func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse{
		"not_available: neither systemd nor OpenRC": auditAgent(hostServices, item{"manager": "", "unavailable": "neither systemd nor OpenRC", "items": []item{}}),
		"plugin_too_old: " + ServicesPluginID: func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
			return &v2pb.PluginCallResponse{Error: "method_not_declared: collect_services"}
		},
	} {
		if err := collect(handle); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("error %v, want %q", err, want)
		}
		if got := problems(); got != "service_looping web.service" {
			t.Errorf("after %q: %q", want, got)
		}
		if st, err := db.InventoryStatuses().ListByHost(ctx, host.ID); err != nil || !strings.HasPrefix(st[storage.InventoryKindServices].LastError, want) {
			t.Errorf("status = %+v, %v", st[storage.InventoryKindServices], err)
		}
	}
}

// 5,000 hosts are asked every 5 minutes, so a collection that found nothing
// new may not write every service again.
func TestUnchangedServicesWriteLittle(t *testing.T) {
	t.Setenv(pgtest.EnvBackend, "") // it counts the writes in the way of SQLite
	ctx := context.Background()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-services"
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	page := func(restarts int) item {
		items := []item{{"name": "a-loop.service", "active": "active", "restarts": restarts}}
		for i := range 200 {
			items = append(items, item{"name": "b" + string(rune('a'+i/26)) + string(rune('a'+i%26)) + ".service", "active": "active", "restarts": 0})
		}
		return item{"manager": "systemd", "items": items}
	}
	written := func(restarts int) (items, all int) {
		t.Helper()
		var before, after int
		if _, err := db.ExecContext(ctx, `DELETE FROM item_writes`); err != nil {
			t.Fatal(err)
		}
		changes := func(n *int) {
			if err := db.QueryRowContext(ctx, `SELECT total_changes()`).Scan(n); err != nil {
				t.Fatal(err)
			}
		}
		changes(&before)
		if _, _, err := RefreshAudit(ctx, fakePluginAgent(t, host.AgentID, auditAgent(hostServices, page(restarts))), db, host,
			storage.InventoryKindServices, storage.InventoryTriggerSchedule); err != nil {
			t.Fatal(err)
		}
		changes(&after)
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM item_writes`).Scan(&items); err != nil {
			t.Fatal(err)
		}
		return items, after - before - items
	}
	for _, q := range []string{
		`CREATE TABLE item_writes (n INTEGER)`,
		`CREATE TRIGGER item_insert AFTER INSERT ON host_audit_items BEGIN INSERT INTO item_writes VALUES (1); END`,
		`CREATE TRIGGER item_update AFTER UPDATE ON host_audit_items BEGIN INSERT INTO item_writes VALUES (1); END`,
		`CREATE TRIGGER item_delete AFTER DELETE ON host_audit_items BEGIN INSERT INTO item_writes VALUES (1); END`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if items, _ := written(0); items != 201 {
		t.Errorf("the first collection wrote %d items", items)
	}
	hostList := func() (n int64) {
		if err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(rev), 0) FROM host_list_revs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	rev := hostList()
	items, all := written(0)
	t.Logf("an unchanged collection writes %d items and %d other rows", items, all)
	if items != 0 || all > 4 {
		t.Errorf("an unchanged collection wrote %d items and %d other rows", items, all)
	}
	if items, _ := written(1); items != 1 {
		t.Errorf("one more restart wrote %d items, want 1", items)
	}
	if got := hostList(); got != rev {
		t.Errorf("the host list is new: %d, was %d", got, rev)
	}
	var history int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_inventory_changes`).Scan(&history); err != nil || history != 0 {
		t.Errorf("%d changes in the history, %v", history, err)
	}
}
