package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// loginAgent is a collector over logs, each newest first. A cursor names
// one of its listings and a place in it.
type loginAgent struct {
	logs    map[string][]item
	covers  map[string]any
	missing map[string]bool
	perPage int
	// requests are those without a cursor, by first source.
	since    map[string]int64
	listings []*loginListing
	calls    int
	// fail makes the nth call fail.
	fail map[int]string
	// old does not know without_failed.
	old bool
	// forgets drops every cursor.
	forgets bool
}

type loginListing struct {
	sources []string
	events  []item
}

func (a *loginAgent) handle(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	a.calls++
	if msg := a.fail[a.calls]; msg != "" {
		return &v2pb.PluginCallResponse{Error: msg}
	}
	var req struct {
		Sources []string
		Since   map[string]int64
		Now     int64
		Cursor  string
		Without bool `json:"without_failed"`
	}
	_ = json.Unmarshal(pc.GetPayload(), &req)
	var n, at int
	if req.Cursor == "" {
		l := &loginListing{sources: req.Sources}
		if a.since == nil {
			a.since = map[string]int64{}
		}
		for _, src := range req.Sources {
			a.since[src] = req.Since[src]
			for _, e := range a.logs[src] {
				if e["ts_us"].(int64) >= req.Since[src]*1_000_000 {
					l.events = append(l.events, e)
				}
			}
		}
		a.listings = append(a.listings, l)
		n = len(a.listings) - 1
	} else {
		if a.forgets {
			return pluginResp(item{"events": []item{}, "done": true, "errors": []string{"cursor: not valid, nothing was read"}})
		}
		_, _ = fmt.Sscanf(req.Cursor, "%d:%d", &n, &at)
	}
	l := a.listings[n]
	end := min(at+a.perPage, len(l.events))
	events := slices.Clone(l.events[at:end])
	if req.Without && !a.old {
		events = slices.DeleteFunc(events, func(e item) bool { return e["kind"] == "login_failed" })
	}
	resp := item{"events": events, "done": end == len(l.events), "errors": []string{}, "sources_status": []item{}}
	if end < len(l.events) {
		resp["next_cursor"] = fmt.Sprintf("%d:%d", n, end)
		return pluginResp(resp)
	}
	var statuses []item
	for _, src := range l.sources {
		st := item{"source": src, "path": "/log/" + src, "available": !a.missing[src], "reason": "", "covers_from_ts": a.covers[src]}
		if a.missing[src] {
			st["reason"], st["covers_from_ts"] = "no such file", nil
		} else if a.covers[src] == nil {
			st["reason"] = "the log is empty"
		}
		statuses = append(statuses, st)
	}
	resp["sources_status"] = statuses
	return pluginResp(resp)
}

func loginAt(source, kind, user string, at time.Time) item {
	return item{"event_key": fmt.Sprint(source, kind, user, at.UnixMicro()), "source": source, "kind": kind, "user": user, "ts_us": at.UnixMicro(), "remote_ip": "192.0.2.1"}
}

type loginCollection struct {
	*testing.T
	agent  *loginAgent
	db     *storage.DB
	host   *storage.Host
	limits authLimits
	now    time.Time
}

func newLoginCollection(t *testing.T, a *loginAgent) *loginCollection {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-logins"
	if a.perPage == 0 {
		a.perPage = 100
	}
	return &loginCollection{T: t, agent: a, db: db, host: host, limits: defaultAuthLimits, now: time.Unix(1_800_000_000, 0)}
}

func (c *loginCollection) collect() AuthCollection {
	c.Helper()
	res, err := c.try()
	if err != nil {
		c.Fatal(err)
	}
	return res
}

func (c *loginCollection) try() (AuthCollection, error) {
	c.Helper()
	return collectAuthEvents(context.Background(), fakePluginAgent(c.T, c.host.AgentID, c.agent.handle), c.db, c.host, c.limits, c.now)
}

func (c *loginCollection) state(source string) *storage.AuthSourceState {
	c.Helper()
	states, err := c.db.AuthEvents().Sources(context.Background(), c.host.ID)
	if err != nil {
		c.Fatal(err)
	}
	if states[source] == nil {
		c.Fatalf("no state of %s", source)
	}
	return states[source]
}

func (c *loginCollection) users(source string) string {
	c.Helper()
	events, _, err := c.db.AuthEvents().List(context.Background(), storage.AllHosts(), storage.AuthEventFilter{HostID: c.host.ID, Source: source}, "", 1000)
	if err != nil {
		c.Fatal(err)
	}
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.User
	}
	return strings.Join(out, " ")
}

func (c *loginCollection) coverage() AuthCoverage {
	c.Helper()
	states, err := c.db.AuthEvents().Sources(context.Background(), c.host.ID)
	if err != nil {
		c.Fatal(err)
	}
	all, _ := AuthEventsCoverage(states)
	return all
}

func TestCollectAuthEvents_WatermarkAndOverlap(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	month := now.Add(-30 * 24 * time.Hour).Unix()
	a := &loginAgent{logs: map[string][]item{
		"utmp":    {loginAt("utmp", "session_active", "alice", now.Add(-90*24*time.Hour))},
		"journal": {loginAt("journal", "login", "future", now.Add(1000*time.Hour)), loginAt("journal", "login", "alice", now.Add(-2*time.Hour)), loginAt("journal", "login", "ancient", now.Add(-31*24*time.Hour))},
		"wtmp":    {loginAt("wtmp", "login", "alice", now.Add(-2*time.Hour+time.Second))},
	}, covers: map[string]any{"journal": month - 5, "wtmp": month + 500}, missing: map[string]bool{"auth_log": true, "btmp": true}}
	c := newLoginCollection(t, a)
	res := c.collect()
	if res.NewEvents != 3 || c.users("journal") != "future alice" || a.since["journal"] != month || a.since["auth_log"] != month || a.since["utmp"] != 0 {
		t.Fatalf("first: %+v, journal %q, since %v", res, c.users("journal"), a.since)
	}
	if want := []string{"/log/btmp: no such file"}; !slices.Equal(res.Warnings, want) {
		t.Errorf("warnings %v, want %v", res.Warnings, want)
	}
	if s := c.state("utmp"); len(s.Sessions) != 1 || s.Sessions[0].User != "alice" || s.ReadAtUnix != now.Unix() {
		t.Errorf("sessions = %+v", s)
	}
	// wtmp starts a little later than the month asked for.
	if cov := c.coverage(); cov.FromUnix == nil || *cov.FromUnix != month+500 || cov.ToUnix != now.Unix() {
		t.Errorf("coverage = %+v", cov)
	}

	// The event of the future did not move the watermark.
	c.now = now.Add(time.Hour)
	a.logs["journal"] = append([]item{loginAt("journal", "login", "bob", now.Add(30*time.Minute))}, a.logs["journal"]...)
	res = c.collect()
	if want := now.Add(-2*time.Hour - 65*time.Minute).Unix(); a.since["journal"] != want {
		t.Errorf("since %d, want %d", a.since["journal"], want)
	}
	if res.NewEvents != 1 || c.users("journal") != "future bob alice" {
		t.Errorf("second: %+v, %q", res, c.users("journal"))
	}
	if cov := c.coverage(); cov.FromUnix == nil || *cov.FromUnix != month+500 || cov.ToUnix != c.now.Unix() {
		t.Errorf("coverage = %+v", cov)
	}

	// The server's own clock was wrong when the watermark was set.
	s := c.state("log")
	s.WatermarkUs = c.now.Add(9999 * time.Hour).UnixMicro()
	if err := c.db.AuthEvents().SaveSource(context.Background(), c.host.ID, c.host.ProjectID, s); err != nil {
		t.Fatal(err)
	}
	c.collect()
	if want := c.now.Add(-65 * time.Minute).Unix(); a.since["journal"] != want || c.state("log").WatermarkUs > c.now.UnixMicro() {
		t.Errorf("since %d, want %d; watermark %d", a.since["journal"], want, c.state("log").WatermarkUs)
	}

	// The journal was rotated away since: what it had is not covered.
	a.covers["journal"] = c.now.Add(-time.Minute).Unix()
	c.collect()
	if cov := c.coverage(); cov.FromUnix == nil || *cov.FromUnix != c.now.Add(-time.Minute).Unix() {
		t.Errorf("coverage = %+v", cov)
	}
}

// failedLogins are n attempts, one a second, the newest a minute before
// now.
func failedLogins(source string, n int, now time.Time) []item {
	out := make([]item, n)
	for i := range out {
		out[i] = loginAt(source, "login_failed", fmt.Sprintf("u%d", n-i), now.Add(-time.Minute-time.Duration(i)*time.Second))
	}
	return out
}

func numbered(from, to int) string {
	var out []string
	for i := from; i >= to; i-- {
		out = append(out, fmt.Sprintf("u%d", i))
	}
	return strings.Join(out, " ")
}

// A cap keeps the newest events, says what is missing, and the next
// collections fill it.
func TestCollectAuthEvents_CapLeavesAGapThatIsFilled(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	month := now.Add(-30 * 24 * time.Hour).Unix()
	a := &loginAgent{
		logs: map[string][]item{"btmp": failedLogins("btmp", 50, now)}, perPage: 5,
		covers: map[string]any{"btmp": month, "journal": month, "wtmp": month}, missing: map[string]bool{"auth_log": true},
	}
	c := newLoginCollection(t, a)
	c.limits.events = 10
	res := c.collect()
	// 10 as the newest, 10 more as the first gap that is filled.
	if res.NewEvents != 20 || c.users("btmp") != numbered(50, 31) {
		t.Fatalf("%+v, %s", res, c.users("btmp"))
	}
	gaps := c.state("btmp").Gaps
	if len(gaps) != 1 || gaps[0].FromUnix != month || gaps[0].ToUnix != now.Add(-time.Minute-19*time.Second).Unix() || gaps[0].Cursor == "" {
		t.Fatalf("gaps = %+v", gaps)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "are missing (stopped after 10 events): the next collection goes on there") {
		t.Errorf("warnings = %q", res.Warnings)
	}
	if cov := c.coverage(); cov.FromUnix == nil || *cov.FromUnix != gaps[0].ToUnix || len(cov.Gaps) != 1 {
		t.Errorf("coverage = %+v", cov)
	}
	c.collect()
	c.collect()
	res = c.collect()
	if c.users("btmp") != numbered(50, 1) || len(c.state("btmp").Gaps) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("after 4: %s, %+v, %v", c.users("btmp"), c.state("btmp").Gaps, res.Warnings)
	}
	if cov := c.coverage(); cov.FromUnix == nil || *cov.FromUnix != month {
		t.Errorf("coverage = %+v", cov)
	}
}

// A gap whose place is lost stays and is reported.
func TestCollectAuthEvents_LostGapStaysOpen(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	a := &loginAgent{
		logs: map[string][]item{"btmp": failedLogins("btmp", 50, now)}, perPage: 5,
		covers: map[string]any{"btmp": int64(1)}, forgets: true,
	}
	c := newLoginCollection(t, a)
	c.limits.events = 5
	for range 3 {
		res := c.collect()
		gaps := c.state("btmp").Gaps
		if len(gaps) == 0 || gaps[len(gaps)-1].Cursor != "" || !strings.Contains(strings.Join(res.Warnings, "\n"), "they cannot be read any more") {
			t.Fatalf("gaps = %+v, warnings %q", gaps, res.Warnings)
		}
	}
}

func TestAddGap_MergesTheOldest(t *testing.T) {
	var gaps []storage.AuthGap
	for i := range int64(authMaxGaps + 2) {
		gaps = addGap(gaps, storage.AuthGap{FromUnix: i * 10, ToUnix: i*10 + 5, Cursor: "c"})
	}
	last := gaps[len(gaps)-1]
	if len(gaps) != authMaxGaps || last.FromUnix != 0 || last.ToUnix != 25 || last.Cursor != "" || gaps[0].FromUnix != (authMaxGaps+1)*10 {
		t.Fatalf("gaps = %+v", gaps)
	}
}

// One log failing keeps neither the others from being stored nor the
// error from being reported; a later page failing leaves a gap.
func TestCollectAuthEvents_Failures(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	a := &loginAgent{
		logs:    map[string][]item{"wtmp": failedLogins("wtmp", 3, now), "btmp": failedLogins("btmp", 10, now)},
		perPage: 5, covers: map[string]any{"wtmp": int64(1), "btmp": int64(1)},
		fail: map[int]string{2: "timed out", 5: "crashed", 6: "crashed"}, // the log; btmp's second page, twice
	}
	c := newLoginCollection(t, a)
	_, err := c.try()
	if err == nil || err.Error() != "journal, auth_log: timed out" {
		t.Fatalf("err = %v", err)
	}
	if c.users("wtmp") != numbered(3, 1) || c.users("btmp") != numbered(10, 6) {
		t.Fatalf("wtmp %s, btmp %s", c.users("wtmp"), c.users("btmp"))
	}
	if gaps := c.state("btmp").Gaps; len(gaps) != 1 || !strings.Contains(gaps[0].Reason, "crashed") {
		t.Fatalf("gaps = %+v", gaps)
	}
	a.fail = nil
	c.collect()
	if c.users("btmp") != numbered(10, 1) || len(c.state("btmp").Gaps) != 0 {
		t.Fatalf("btmp %s, %+v", c.users("btmp"), c.state("btmp"))
	}
	// Nothing in the log says since when the empty one is empty.
	if from := c.state("log").CompleteFromUnix; from == nil || *from != now.Unix() {
		t.Errorf("empty log complete from %v", from)
	}
}

// An agent without the collector: one call, and the status says why.
func TestRefresh_AuthEventsNotInstalled(t *testing.T) {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-old"
	calls := 0
	svc := fakePluginAgent(t, host.AgentID, func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		calls++
		return &v2pb.PluginCallResponse{Error: "plugin_not_installed: " + AuthEventsPluginID}
	})
	err := Refresh(context.Background(), svc, db, host, storage.InventoryKindAuthEvents, storage.InventoryTriggerConnect)
	if !PluginUnavailable(err) || calls != 1 {
		t.Fatalf("err = %v after %d calls", err, calls)
	}
	statuses, err := db.InventoryStatuses().ListByHost(context.Background(), host.ID)
	if err != nil || len(statuses) != 1 {
		t.Fatalf("status = %+v, %v", statuses, err)
	}
	states, _ := db.AuthEvents().Sources(context.Background(), host.ID)
	if all, _ := AuthEventsCoverage(states); all.FromUnix != nil || all.ToUnix != 0 {
		t.Errorf("coverage = %+v", all)
	}
}

func TestGC_AuthEvents(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	a := &loginAgent{logs: map[string][]item{"btmp": failedLogins("btmp", 20, now)}, covers: map[string]any{"btmp": int64(1)}}
	c := newLoginCollection(t, a)
	c.collect()
	gc := NewGC(c.db, fakeGCSettings{}, nil)
	gc.now = func() time.Time { return now.Add(24*time.Hour - time.Minute - 9*time.Second) }
	if res := gc.Sweep(context.Background()); res != (GCResult{}) {
		t.Fatalf("no limits, but deleted %+v", res)
	}
	gc.settings = fakeGCSettings{authDays: 1, authMax: 4}
	if res := gc.Sweep(context.Background()); res != (GCResult{Expired: 10, Trimmed: 6}) {
		t.Fatalf("deleted %+v", res)
	}
	if got := c.users("btmp"); got != numbered(20, 17) {
		t.Fatalf("left %s", got)
	}
	if cov := c.coverage(); cov.FromUnix == nil || *cov.FromUnix != now.Unix() {
		t.Errorf("coverage %+v", cov)
	}
}

// An answer with an empty entry among its events: the others are stored.
func TestCollectAuthEvents_SkipsEmptyEntries(t *testing.T) {
	c := newLoginCollection(t, &loginAgent{logs: map[string][]item{}})
	at := c.now.Add(-time.Hour)
	c.agent.logs[storage.AuthSourceWtmp] = []item{
		loginAt(storage.AuthSourceWtmp, storage.AuthKindLogin, "alice", at),
		{"ts_us": at.UnixMicro()},
		loginAt(storage.AuthSourceWtmp, storage.AuthKindLogin, "bob", at.Add(-time.Minute)),
	}
	svc := fakePluginAgent(t, c.host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		resp := c.agent.handle(pc)
		resp.Payload = bytes.ReplaceAll(resp.Payload, fmt.Appendf(nil, `{"ts_us":%d}`, at.UnixMicro()), []byte("null"))
		return resp
	})
	res, err := collectAuthEvents(context.Background(), svc, c.db, c.host, c.limits, c.now)
	if err != nil || res.NewEvents != 2 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if got := c.users(storage.AuthSourceWtmp); got != "alice bob" {
		t.Fatalf("users = %q", got)
	}
}
