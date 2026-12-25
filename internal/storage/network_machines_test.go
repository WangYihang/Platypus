package storage_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func seen(mac string, at int64, addresses ...string) storage.SeenMachine {
	m := storage.SeenMachine{MAC: mac, SeenUnix: at}
	for _, a := range addresses {
		m.Addresses = append(m.Addresses, storage.MachineAddress{Address: a, LastSeenUnix: at})
	}
	return m
}

func hostWithAddresses(t *testing.T, db *storage.DB, projectID, name string, addresses ...string) *storage.Host {
	t.Helper()
	h, err := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: projectID, MachineID: "m-" + name, Fingerprint: "fp-" + name, Hostname: name, OS: "linux", SeenAt: time.Now().UTC(), Addresses: addresses,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func machineStates(t *testing.T, db *storage.DB, f storage.NetworkMachineFilter) map[string]string {
	t.Helper()
	list, _, err := db.NetworkMachines().List(context.Background(), storage.AllHosts(), f, storage.PageOpts{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range list {
		out[m.MAC] = m.State
	}
	return out
}

func TestNetworkMachines_States(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	p, other := seedProject(t, db, "p", "P", admin), seedProject(t, db, "o", "O", admin)
	web := hostWithAddresses(t, db, p.ID, "web", "52:54:00:00:00:01", "192.0.2.1", "52:54:00:00:00:02", "192.0.2.2")
	hostWithAddresses(t, db, other.ID, "far", "52:54:00:00:00:03", "192.0.2.3")
	old := hostWithAddresses(t, db, p.ID, "old", "52:54:00:00:00:04")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET archived_at = ? WHERE id = ?`, time.Now().UTC(), old.ID); err != nil {
		t.Fatal(err)
	}
	const day = 86_400
	at := int64(100 * day)
	repo := db.NetworkMachines()
	moved := seen("52:54:00:00:00:0a", at, "192.0.2.10")
	moved.Addresses = append(moved.Addresses, storage.MachineAddress{Address: "192.0.2.2", LastSeenUnix: at - 2*day})
	router := seen("52:54:00:00:00:06", at, "192.0.2.254", "192.0.2.1")
	router.Router = true
	if left, err := repo.Record(ctx, p.ID, web.ID, []storage.SeenMachine{
		seen("52:54:00:00:00:02", at, "192.0.2.2"), seen("52:54:00:00:00:03", at, "192.0.2.3"), seen("52:54:00:00:00:04", at, "192.0.2.4"),
		seen("52:54:00:00:00:05", at, "192.0.2.1"), router, seen("00:00:5e:00:01:07", at, "192.0.2.253"), moved, seen("52:54:00:00:00:0b", at, "192.0.2.11"),
	}); err != nil || left != 0 {
		t.Fatal(left, err)
	}
	if err := repo.Mark(ctx, p.ID, "52:54:00:00:00:0b", true, "The Printer", "ann", at); err != nil {
		t.Fatal(err)
	}
	if err := repo.Mark(ctx, other.ID, "52:54:00:00:00:0b", true, "", "ann", at); err != storage.ErrNotFound {
		t.Errorf("mark in another project: %v", err)
	}
	want := map[string]string{
		"52:54:00:00:00:02": storage.MachineAgent, "52:54:00:00:00:03": storage.MachineOnServer,
		// Archived: nothing runs there any more, as far as is known.
		"52:54:00:00:00:04": storage.MachineUnknown,
		"52:54:00:00:00:05": storage.MachineHostAddress, "52:54:00:00:00:06": storage.MachineRouter, "00:00:5e:00:01:07": storage.MachineRouter,
		// It had the address of a host before.
		"52:54:00:00:00:0a": storage.MachineUnknown, "52:54:00:00:00:0b": storage.MachineExpected,
	}
	f := storage.NetworkMachineFilter{ProjectID: p.ID}
	if got := machineStates(t, db, f); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("states = %v\nwant %v", got, want)
	}
	for query, n := range map[string]int{"PRINTER": 1, "192.0.2.25": 2, "5e:00": 1, "192.0.2.2": 4, "%": 0} {
		if got := machineStates(t, db, storage.NetworkMachineFilter{ProjectID: p.ID, Query: query}); len(got) != n {
			t.Errorf("%q finds %v", query, got)
		}
	}
	f.States = []string{storage.MachineRouter}
	if got := machineStates(t, db, f); len(got) != 2 {
		t.Errorf("routers = %v", got)
	}
	counts, all, err := repo.Count(ctx, storage.AllHosts(), f)
	if err != nil || all != 8 || counts[storage.MachineUnknown] != 2 || counts[storage.MachineRouter] != 2 || len(counts) != len(storage.MachineStates) {
		t.Errorf("counts = %v of %d, %v", counts, all, err)
	}
	hosts, err := repo.HostsOf(ctx, storage.AllHosts(), p.ID, []string{"52:54:00:00:00:02", "52:54:00:00:00:03", "52:54:00:00:00:04"})
	if err != nil || len(hosts) != 1 || hosts[0].HostID != web.ID {
		t.Errorf("hosts = %v, %v", hosts, err)
	}
}

func TestNetworkMachines_OverTime(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	p := seedProject(t, db, "p", "P", seedUser(t, db, "admin", user.RoleAdmin))
	repo := db.NetworkMachines()
	record := func(host string, m ...storage.SeenMachine) int {
		t.Helper()
		left, err := repo.Record(ctx, p.ID, host, m)
		if err != nil {
			t.Fatal(err)
		}
		return left
	}
	const mac = "52:54:00:00:00:01"
	record("h1", seen(mac, 1000, "192.0.2.1"))
	record("h2", seen(mac, 2000, "192.0.2.2"))
	record("h1", seen(mac, 500, "192.0.2.1")) // what a host saw before the others
	get := func() *storage.NetworkMachine {
		t.Helper()
		list, _, err := repo.List(ctx, storage.AllHosts(), storage.NetworkMachineFilter{ProjectID: p.ID, MACs: []string{mac}}, storage.PageOpts{})
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		return list[0]
	}
	if m := get(); m.FirstSeenUnix != 500 || m.LastSeenUnix != 2000 || m.LastHostID != "h2" || len(m.Addresses) != 2 ||
		m.Addresses[0].Address != "192.0.2.2" || m.Addresses[1].LastSeenUnix != 1000 {
		t.Errorf("machine = %+v", m)
	}
	// A new address every day: the last ones are kept.
	for day := range int64(storage.MaxMachineAddresses + 5) {
		record("h1", seen(mac, 10_000+day, fmt.Sprintf("2001:db8::%d", day)))
	}
	if m := get(); len(m.Addresses) != storage.MaxMachineAddresses || m.Addresses[0].LastSeenUnix != 10_000+storage.MaxMachineAddresses+4 {
		t.Errorf("%d addresses, the first %+v", len(m.Addresses), m.Addresses[0])
	}

	// Paging, and no more machines than allowed: those known are still updated.
	var many []storage.SeenMachine
	for i := range storage.MaxNetworkMachines + 3 {
		many = append(many, seen(fmt.Sprintf("52:54:01:00:%02x:%02x", i>>8, i&255), int64(20_000+i), "192.0.2.9"))
	}
	if left := record("h1", many...); left != 4 {
		t.Errorf("%d left out, want 4", left)
	}
	if left := record("h1", seen(mac, 50_000)); left != 0 || get().LastSeenUnix != 50_000 {
		t.Errorf("%d left out, %+v", left, get())
	}
	for _, order := range []storage.SortOpts{{}, {Sort: "first_seen"}, {Sort: "last_seen"}} {
		var got []string
		cursor := ""
		for range 3 {
			list, next, err := repo.List(ctx, storage.AllHosts(), storage.NetworkMachineFilter{ProjectID: p.ID, SortOpts: order}, storage.PageOpts{Limit: 2, Cursor: cursor})
			if err != nil || len(list) != 2 || next == "" {
				t.Fatal(len(list), next, err)
			}
			cursor, got = next, append(got, list[0].MAC, list[1].MAC)
		}
		if slices.Sort(got); len(slices.Compact(got)) != 6 {
			t.Errorf("%+v: %v", order, got)
		}
	}

	// What was not seen since goes, but not a machine someone marked.
	if err := repo.Mark(ctx, p.ID, many[0].MAC, true, "", "ann", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DeleteNotSeenSince(ctx, 49_000, 0); err != nil {
		t.Fatal(err)
	}
	if got := machineStates(t, db, storage.NetworkMachineFilter{ProjectID: p.ID}); len(got) != 2 || got[many[0].MAC] != storage.MachineExpected {
		t.Errorf("left = %v", got)
	}
}

// The agent says all addresses of a host, or none when it is older.
func TestHostAddresses(t *testing.T) {
	db := newTestDB(t)
	p := seedProject(t, db, "p", "P", seedUser(t, db, "admin", user.RoleAdmin))
	stored := func() (out []string) {
		t.Helper()
		rows, err := db.QueryContext(t.Context(), `SELECT address FROM host_addresses`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				t.Fatal(err)
			}
			out = append(out, a)
		}
		slices.Sort(out)
		return out
	}
	hostWithAddresses(t, db, p.ID, "web", "b", "a", "b")
	hostWithAddresses(t, db, p.ID, "web", "a", "c")
	if got := stored(); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("addresses = %v", got)
	}
	if _, err := db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
		ProjectID: p.ID, MachineID: "m-web", Fingerprint: "fp-web", SeenAt: time.Now().UTC(), PrimaryIP: "d", PrimaryMAC: "a",
	}); err != nil {
		t.Fatal(err)
	}
	if got := stored(); !slices.Equal(got, []string{"a", "c", "d"}) {
		t.Errorf("addresses = %v", got)
	}
}
