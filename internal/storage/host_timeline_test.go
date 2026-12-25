package storage_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

const tlAt = int64(1_700_000_000) // seconds

var tlSources = []string{
	storage.TimelineChanges, storage.TimelineLogins, storage.TimelineFailedLogins, storage.TimelineCommands,
	storage.TimelineConnections, storage.TimelineAlerts, storage.TimelinePlatypus,
}

// tlHost is a host with rows of every source. want is what its timeline has.
type tlHost struct {
	t    *testing.T
	db   *storage.DB
	host *storage.Host
	want []string
}

func (h *tlHost) exec(q string, args ...any) {
	h.t.Helper()
	if _, err := h.db.ExecContext(context.Background(), q, args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *tlHost) shown(ids ...string) { h.want = append(h.want, ids...) }

func (h *tlHost) change(id string, sec int64, severity string) {
	h.exec(`INSERT INTO host_inventory_changes(id,host_id,project_id,seen_at_unix,after_at_unix,host_time_unix,kind,item,change,item_key,title,username,place,severity,details)
		VALUES (?,?,?,?,0,0,'autostart','entry','added',?,'Cron job','root','/etc/x',?,'[]')`, id, h.host.ID, h.host.ProjectID, sec, id, severity)
}

func (h *tlHost) login(id, kind, user, dup string, us int64) {
	h.exec(`INSERT INTO host_auth_events(id,host_id,project_id,event_key,source,kind,ts_us,username,name_private,remote_ip,dup_of,collected_at_unix,details)
		VALUES (?,?,?,?,'journal',?,?,?,?,'192.0.2.9',?,1,'{}')`, id, h.host.ID, h.host.ProjectID, id, kind, us, user, map[bool]int{user == "hunter2": 1}[true], dup)
}

func (h *tlHost) command(id, command string, index, occurred, seen int64) {
	h.exec(`INSERT INTO host_command_history(id,host_id,project_id,username,shell,source_path,entry_index,line_no,occurred_at_unix,command,command_hash,first_seen_at_unix,last_seen_at_unix)
		VALUES (?,?,?,'ada','bash','/home/ada/.bash_history',?,0,?,?,?,?,?)`, id, h.host.ID, h.host.ProjectID, index, occurred, command, id, seen, seen)
}

func (h *tlHost) session(id string, on time.Time, off *time.Time) {
	s := &storage.Session{ID: id, ProjectID: h.host.ProjectID, HostID: h.host.ID, IngressAddr: "x", ConnectedAt: on}
	if err := h.db.Sessions().Insert(context.Background(), s); err != nil {
		h.t.Fatal(err)
	}
	if off != nil {
		h.exec(`UPDATE sessions SET disconnected_at = ? WHERE id = ?`, *off, id)
	}
}

func (h *tlHost) alert(id, kind, severity string, ms int64) {
	h.exec(`INSERT INTO alerts(id,project_id,rule_id,rule_name,kind,host_id,subject,state,severity,title,count,opened_at,last_seen_at)
		VALUES (?,?,?,'r',?,?,'s','resolved',?,'An alert',1,?,?)`, id, h.host.ProjectID, id, kind, h.host.ID, severity, ms, ms+5000)
}

func (h *tlHost) activity(target, id, action, user string, at time.Time, read bool) string {
	h.t.Helper()
	pid := h.host.ProjectID
	a := &storage.Activity{At: at, ProjectID: &pid, ActorType: "user", ActorUser: user, Category: "agent", Action: action, TargetType: target, TargetID: id, Outcome: "success"}
	if err := h.db.Activities().Record(context.Background(), a); err != nil {
		h.t.Fatal(err)
	}
	if read {
		h.exec(`UPDATE activities SET coalesce_key = ? WHERE id = ?`, fmt.Sprint(a.ID), a.ID)
	}
	return fmt.Sprint(a.ID)
}

func tlID(e storage.TimelineEvent) string {
	switch r := e.Row.(type) {
	case *storage.InventoryChange:
		return r.ID
	case *storage.AuthEvent:
		return r.ID
	case *storage.CommandHistoryEntry:
		return r.ID
	case *storage.HostConnection:
		if r.Online {
			return r.ID + "+"
		}
		return r.ID + "-"
	case *storage.Alert:
		return r.ID
	case *storage.Activity:
		return fmt.Sprint(r.ID)
	}
	return "?"
}

func (h *tlHost) filter() storage.TimelineFilter {
	return storage.TimelineFilter{
		Reach:  storage.AllHosts(),
		HostID: h.host.ID, ProjectID: h.host.ProjectID, AgentID: h.host.AgentID, Sources: tlSources,
		AlertKinds: []string{"host_offline"}, UntilUs: (tlAt + 1000) * second, NotActions: []string{"session.start"},
	}
}

// all pages through f and checks that it is in order.
func (h *tlHost) all(f storage.TimelineFilter, size int) []string {
	h.t.Helper()
	f.Limit = size
	var ids []string
	last := int64(1 << 62)
	for {
		page, next, err := h.db.Timeline().List(context.Background(), f)
		if err != nil {
			h.t.Fatal(err)
		}
		for _, e := range page {
			if e.AtUs > last || e.AtUs >= f.UntilUs {
				h.t.Fatalf("%s at %d after %d", tlID(e), e.AtUs, last)
			}
			last = e.AtUs
			ids = append(ids, tlID(e))
		}
		if next == "" {
			return ids
		}
		if len(page) != size {
			h.t.Fatalf("%d rows and more to come, want %d", len(page), size)
		}
		f.Cursor = next
	}
}

func newTLHost(t *testing.T) *tlHost {
	db := storagetest.OpenDB(t)
	f := storagetest.SeedFleet(t, db, 1, 2)
	h := &tlHost{t: t, db: db, host: f.Hosts[0][0]}
	// Another host has the same rows at the same times.
	other := &tlHost{t: t, db: db, host: f.Hosts[0][1]}
	h.fill("a")
	other.fill("b")
	return h
}

// fill makes many events at the same second and some within a microsecond.
func (h *tlHost) fill(p string) {
	h.command(p+"first", "old", 1, 0, tlAt-100) // came with the first collection
	for i := range 3 {
		n := fmt.Sprintf("%s%d", p, i)
		sec, at := tlAt+int64(i/2), time.Unix(tlAt+int64(i/2), 0).UTC()
		off := at.Add(time.Duration(i) * 400 * time.Nanosecond)
		h.change("c"+n, sec, "info")
		h.login("l"+n, "login", "ada", "", sec*second)
		h.login("s"+n, "sudo", "ada", "", sec*second+int64(i))
		h.login("f"+n, "login_failed", "hunter2", "", sec*second)
		h.login("x"+n, "login_failed", "ada", "f"+n, sec*second)
		h.login("o"+n, "session_opened", "ada", "", sec*second)
		h.command("d"+n, "ls", int64(i), sec, sec)
		h.command("u"+n, "make", int64(i), 0, sec)
		h.session("S"+n, at, &off)
		h.alert("A"+n, "host_offline", "high", sec*1000)
		h.alert("B"+n, "login_failures", "high", sec*1000)
		h.shown("c"+n, "l"+n, "s"+n, "f"+n, "d"+n, "u"+n, "S"+n+"+", "S"+n+"-", "A"+n,
			h.activity("host", h.host.ID, "terminal.open", "ada", at, false),
			h.activity("agent", h.host.AgentID, "command.exec", "ada", at, false),
			h.activity("agent", h.host.ID, "upload.file", "bob", at, false))
		h.activity("host", h.host.ID, "host.report.view", "ada", at, true)
		h.activity("agent", h.host.AgentID, "session.start", "ada", at, false)
	}
	h.session("live"+p, time.Unix(tlAt-5, 0).UTC(), nil)
	h.shown("live" + p + "+")
}

func TestTimelinePages(t *testing.T) {
	h := newTLHost(t)
	whole := h.all(h.filter(), 200)
	got, want := slices.Clone(whole), slices.Clone(h.want)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	for size := 1; size <= len(whole)+1; size++ {
		if paged := h.all(h.filter(), size); !slices.Equal(paged, whole) {
			t.Fatalf("pages of %d:\n%v\nwant %v", size, paged, whole)
		}
	}
	one := h.filter()
	one.Sources = []string{storage.TimelineChanges}
	for size := 1; size <= 4; size++ {
		if got := h.all(one, size); len(got) != 3 {
			t.Errorf("one source, pages of %d: %v", size, got)
		}
	}
	// A cursor goes on in other sources, too.
	f := h.filter()
	f.Sources, f.Limit = []string{storage.TimelineConnections}, 2
	page, next, err := h.db.Timeline().List(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	last := slices.Index(whole, tlID(page[1]))
	f = h.filter()
	f.Cursor = next
	if rest := h.all(f, 200); !slices.Equal(rest, whole[last+1:]) {
		t.Errorf("rest %v\nwant %v", rest, whole[last+1:])
	}
}

func TestTimelineFilters(t *testing.T) {
	h := newTLHost(t)
	h.login("ahead", "login", "ada", "", (tlAt+5000)*second)
	h.login("ahead-failed", "invalid_user", "ada", "", (tlAt+5000)*second)
	h.login("ahead-dup", "login", "ada", "ahead", (tlAt+5000)*second)
	h.command("ahead-command", "date", 9, tlAt+5000, tlAt)
	ctx := context.Background()
	starts := func(ids []string) string {
		seen := map[string]bool{}
		for _, id := range ids {
			seen[cmp.Or(strings.Trim(id[:1], "0123456789"), "#")] = true
		}
		out := make([]string, 0, len(seen))
		for k := range seen {
			out = append(out, k)
		}
		slices.Sort(out)
		return strings.Join(out, "")
	}
	for name, tc := range map[string]struct {
		change func(*storage.TimelineFilter)
		kinds  string
		n      int
	}{
		"severity":      {func(f *storage.TimelineFilter) { f.Severities = []string{"high"} }, "A", 3},
		"severity info": {func(f *storage.TimelineFilter) { f.Severities = []string{"info"} }, "c", 3},
		"change kind":   {func(f *storage.TimelineFilter) { f.ChangeKinds = []string{"autostart"} }, "c", 3},
		"other kind":    {func(f *storage.TimelineFilter) { f.ChangeKinds = []string{"containers"} }, "", 0},
		"change":        {func(f *storage.TimelineFilter) { f.Changes = []string{"added"} }, "c", 3},
		"other change":  {func(f *storage.TimelineFilter) { f.Changes = []string{"removed"} }, "", 0},
		"user":          {func(f *storage.TimelineFilter) { f.User = "ada" }, "#dlsu", 18},
		"owner":         {func(f *storage.TimelineFilter) { f.User = "root" }, "c", 3},
		"actor id":      {func(f *storage.TimelineFilter) { f.User, f.ActorID = "someone", "bob" }, "#", 3},
		"hidden name":   {func(f *storage.TimelineFilter) { f.User = "hunter2" }, "", 0},
		"seen name":     {func(f *storage.TimelineFilter) { f.User, f.PrivateNames = "hunter2", true }, "f", 3},
		"search":        {func(f *storage.TimelineFilter) { f.Query = "MAKE" }, "u", 3},
		"search hidden": {func(f *storage.TimelineFilter) { f.Query = "hunter" }, "", 0},
		"search name":   {func(f *storage.TimelineFilter) { f.Query, f.PrivateNames = "hunter", true }, "f", 3},
		"search alert":  {func(f *storage.TimelineFilter) { f.Query = "an alert" }, "A", 3},
		"search act":    {func(f *storage.TimelineFilter) { f.Query = "terminal" }, "#", 3},
		"search ip":     {func(f *storage.TimelineFilter) { f.Query = "192.0.2" }, "fls", 9},
		"no alerts":     {func(f *storage.TimelineFilter) { f.AlertKinds, f.Sources = nil, []string{storage.TimelineAlerts} }, "", 0},
		"since":         {func(f *storage.TimelineFilter) { f.SinceUs = (tlAt + 1) * second }, "#AScdflsu", 12},
		"since within":  {func(f *storage.TimelineFilter) { f.SinceUs = (tlAt+1)*second - 1 }, "#AScdflsu", 12},
		"until":         {func(f *storage.TimelineFilter) { f.UntilUs = tlAt * second }, "l", 1},
		"ahead": {func(f *storage.TimelineFilter) {
			f.SinceUs, f.UntilUs = (tlAt+1000)*second, (tlAt+9000)*second
		}, "a", 3},
	} {
		f := h.filter()
		tc.change(&f)
		if ids := h.all(f, 5); len(ids) != tc.n || starts(ids) != tc.kinds {
			t.Errorf("%s: %d %q %v, want %d %q", name, len(ids), starts(ids), ids, tc.n, tc.kinds)
		}
	}

	f := h.filter()
	for _, tc := range []struct {
		sources []string
		want    int
	}{{tlSources, 3}, {[]string{storage.TimelineLogins}, 1}, {[]string{storage.TimelineChanges}, 0}} {
		f.Sources = tc.sources
		if n, err := h.db.Timeline().CountAhead(ctx, f, f.UntilUs); err != nil || n != tc.want {
			t.Errorf("ahead in %v: %d, %v; want %d", tc.sources, n, err, tc.want)
		}
	}
	f.Sources = tlSources
	oldest, err := h.db.Timeline().Oldest(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	for source, want := range map[string]int64{
		storage.TimelineChanges: tlAt, storage.TimelineLogins: tlAt, storage.TimelineCommands: tlAt,
		storage.TimelineConnections: tlAt - 5, storage.TimelineAlerts: tlAt, storage.TimelinePlatypus: tlAt,
	} {
		if oldest[source] != want*second {
			t.Errorf("oldest of %s: %d, want %d", source, oldest[source], want*second)
		}
	}
	f.Sources, f.AlertKinds = []string{storage.TimelineAlerts}, nil
	if oldest, err := h.db.Timeline().Oldest(ctx, f); err != nil || len(oldest) != 0 {
		t.Errorf("oldest without a kind: %v, %v", oldest, err)
	}
}

func TestTimelineCursor(t *testing.T) {
	h := newTLHost(t)
	enc := func(s string) string { return storage.EncodeCursorForTest(strings.Split(s, "|")...) }
	for _, bad := range []string{"junk", enc("1|changes"), enc("x|changes|"), enc("1|nope|"), enc("1|changes|junk"), enc("1|commands|junk"), enc("1|online|junk"), enc("1|platypus_host|junk"), enc("1|login|junk")} {
		f := h.filter()
		f.Cursor = bad
		if _, _, err := h.db.Timeline().List(context.Background(), f); !errors.Is(err, storage.ErrInvalidCursor) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

// A new kind of login event has to be put into the timeline, or left out.
func TestTimelineKnowsEveryLoginKind(t *testing.T) {
	got := slices.Concat(storage.TimelineAuthKinds, []string{"disconnect", "session_opened", "session_closed"})
	want := slices.Clone(storage.AuthEventKinds)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}
