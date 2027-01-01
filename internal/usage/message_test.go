package usage

import (
	"context"
	"encoding/json"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/pkg/version"
)

// The message has the fields of the list, in its order, and no others.
func TestMessageHasTheFieldsOfTheList(t *testing.T) {
	typ := reflect.TypeFor[Message]()
	var got, want []string
	for i := range typ.NumField() {
		got = append(got, typ.Field(i).Tag.Get("json"))
	}
	for _, f := range Fields {
		want = append(want, f.Name)
		if f.Why.En == "" || f.Why.Zh == "" {
			t.Errorf("%s: no reason in both languages", f.Name)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the message has %v, the list %v", got, want)
	}
}

func TestCheck(t *testing.T) {
	good := `{"format":1,"version":"2.15.0","system":"linux/amd64","database":"sqlite","hosts":"0","host_systems":[],"age":"under 1 month","features":["mcp"]}`
	if err := Check([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{`"format":1`, `"format":2`},
		{`"format":1,`, ``},
		{`"format":1`, `"format":1,"host":"web-1"`},
		{`2.15.0`, `2.15.0-acme`},
		{`2.15.0`, `2.15.0\n`},
		{`linux/amd64`, `plan9/mips`},
		{`"0"`, `12`},
		{`"0"`, `"12"`},
		{`[]`, `null`},
		{`[]`, `["linux","linux"]`},
		{`["mcp"]`, `["mcp","acme"]`},
		{`["mcp"]`, `"mcp"`},
	} {
		if bad := strings.Replace(good, change[0], change[1], 1); bad == good || Check([]byte(bad)) == nil {
			t.Errorf("passes: %s", bad)
		}
	}
	if Check([]byte(`[]`)) == nil || Check([]byte(`null`)) == nil {
		t.Error("passes: not an object")
	}
}

// A new server says nearly nothing.
func TestMessageOfANewServer(t *testing.T) {
	w := newWorld(t)
	got := w.state().Message
	want := &Message{
		Format: 1, Version: "other", System: runtime.GOOS + "/" + runtime.GOARCH, Database: storagetest.Engine(),
		Hosts: "0", HostSystems: []string{}, Age: "under 1 month", Features: []string{},
	}
	if want.Database == "postgresql" {
		want.Database = "postgres"
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Whatever is in the database, only words of the list are in the message: no
// name, address or command gets into it.
func TestMessageOfAFullServer(t *testing.T) {
	was := version.Version
	defer func() { version.Version = was }()
	w := newWorld(t)
	w.time = time.Now().UTC().Add(time.Minute)
	storagetest.SeedFleet(t, w.DB, 2, 6)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := w.DB.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	old := time.Now().UTC().Add(-40 * 24 * time.Hour)
	exec(`UPDATE hosts SET os = 'acme-secret-os', hostname = 'payroll.acme.example' WHERE agent_id = 'ag-p000-00000'`)
	exec(`UPDATE hosts SET os = 'darwin' WHERE agent_id = 'ag-p000-00001'`)
	exec(`UPDATE hosts SET os = 'windows', last_seen_at = ? WHERE agent_id = 'ag-p000-00002'`, old)
	exec(`INSERT INTO host_relay (host_id, next_agent_id) SELECT id, 'ag-p000-00001' FROM hosts WHERE agent_id = 'ag-p000-00003'`)
	act := `INSERT INTO activities (at, project_id, actor_type, category, action, target_label, outcome) VALUES (?, 'p000', 'user', 'session', ?, 'payroll.acme.example', ?)`
	exec(act, time.Now().UTC(), "desktop.open", "success")
	exec(act, time.Now().UTC(), "tunnel.open", "denied")
	exec(act, old, "tunnel.open", "success")
	version.Version = "v2.15.0"

	m := w.state().Message
	if m.Version != "2.15.0" || m.Hosts != "11-50" || !slices.Equal(m.HostSystems, []string{"linux", "macos", "other"}) ||
		!slices.Equal(m.Features, []string{"remote_desktop", "relay"}) {
		t.Errorf("%+v", m)
	}
	exec(act, time.Now().UTC(), "tunnel.open", "success")
	version.Version = "v2.15.0-rc.1+acme"
	m = w.state().Message
	if m.Version != "other" || !slices.Contains(m.Features, "port_forwarding") {
		t.Errorf("%+v", m)
	}
	raw, _ := json.Marshal(m)
	if err := Check(raw); err != nil || strings.Contains(string(raw), "acme") {
		t.Errorf("%v: %s", err, raw)
	}

	w.time = time.Now().UTC().Add(100 * 24 * time.Hour)
	if m = w.state().Message; m.Hosts != "0" || m.Age != "1-6 months" || len(m.Features) != 0 {
		t.Errorf("100 days later: %+v", m)
	}
}

func TestRanges(t *testing.T) {
	for n, want := range map[int]string{0: "0", 1: "1-10", 10: "1-10", 11: "11-50", 50: "11-50", 51: "51-200", 200: "51-200", 201: "over 200"} {
		if got := hostRange(n); got != want || !field("hosts").has(got) {
			t.Errorf("%d hosts: %q", n, got)
		}
	}
	for days, want := range map[int]string{-1: "under 1 month", 29: "under 1 month", 30: "1-6 months", 181: "1-6 months", 182: "over 6 months"} {
		if got := ageRange(time.Duration(days) * 24 * time.Hour); got != want || !field("age").has(got) {
			t.Errorf("%d days: %q", days, got)
		}
	}
}
