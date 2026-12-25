package operations

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	preparedProcess = "com.platypus.sys-process"
	preparedRead    = "com.platypus.sys-files-read"
	preparedWrite   = "com.platypus.sys-files-write"
	preparedInfo    = "com.platypus.sys-info"
)

// preparing is a host that gets plugins, on a clock of its own.
type preparing struct {
	*fixture
	t        *testing.T
	at       time.Time
	round    *Preparation
	recorder *activity.Recorder
}

func newPreparing(t *testing.T) *preparing {
	p := &preparing{fixture: newFixture(t), t: t, at: time.Now().Truncate(time.Second)}
	p.svc.now = p.now
	p.recorder = activity.New(p.db)
	activity.SetRecorder(p.recorder)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	return p
}

func (p *preparing) now() time.Time { return p.at }

func planned(ids ...string) []PlannedPlugin {
	out := make([]PlannedPlugin, len(ids))
	for i, id := range ids {
		out[i] = PlannedPlugin{ID: id, Version: "1.0.0", Bytes: 500_000}
	}
	return out
}

func (p *preparing) begin(link string, have map[string]string, ids ...string) {
	p.round = beginPreparation(context.Background(), p.db, p.hostA, link, planned(ids...), have, p.now)
}

// install takes a second for the download and one more for the rest.
func (p *preparing) install(id, code string) {
	p.round.Start(id)
	p.at = p.at.Add(time.Second)
	p.round.Progress(id, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_VERIFY_SHA})
	p.at = p.at.Add(time.Second)
	p.round.Finish(id, code, "")
}

func (p *preparing) view(as *Caller, after int64) *HostPreparationView {
	p.t.Helper()
	_, _ = p.round.save(true)
	v, err := p.svc.HostPreparation.Do(context.Background(), as, &HostPreparationRequest{HostTarget: HostTarget{Project: "A", HostID: p.hostA.ID}, After: after})
	if err != nil {
		p.t.Fatal(err)
	}
	return v
}

// told are the entries of the timeline so far, the oldest first.
func (p *preparing) told() (out []string) {
	p.t.Helper()
	p.recorder.Close()
	p.recorder = activity.New(p.db)
	activity.SetRecorder(p.recorder)
	rows, _, err := p.db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{TargetID: p.hostA.ID})
	if err != nil {
		p.t.Fatal(err)
	}
	for _, r := range slices.Backward(rows) {
		out = append(out, r.Action+" "+r.Outcome)
	}
	return out
}

func (p *preparing) wantTold(want ...string) {
	p.t.Helper()
	if got := p.told(); !slices.Equal(got, want) {
		p.t.Errorf("timeline %q, want %q", got, want)
	}
}

func TestPreparationOfANewHost(t *testing.T) {
	p := newPreparing(t)
	admin := p.callers["admin"]
	p.begin("link-1", nil, preparedProcess, preparedRead, preparedWrite, preparedInfo)
	if v := p.view(admin, 0); v.State != PreparationRunning || v.Round.Kind != storage.PreparationFirst || len(v.Plugins) != 0 || v.SecondsLeft != nil {
		t.Fatalf("at the start: %+v", v)
	}
	p.install(preparedProcess, "")
	p.round.Start(preparedRead)
	v := p.view(admin, 0)
	if v.Percent != 25 || v.SecondsLeft != nil || v.Current.PluginID != preparedRead || v.Current.State != "downloading" || len(v.Plugins) != 2 {
		t.Fatalf("one done: %+v", v)
	}
	want := []PreparationMilestone{
		{Group: GroupTerminal, Percent: 25, Total: 1, Done: 1}, {Group: GroupFiles, Percent: 75, Total: 2}, {Group: GroupSystem, Percent: 100, Total: 1},
	}
	if !slices.Equal(v.Milestones, want) {
		t.Errorf("milestones %+v, want %+v", v.Milestones, want)
	}
	seen := v.Next
	p.install(preparedRead, "")
	p.install(preparedWrite, "")
	if v = p.view(admin, seen); len(v.Plugins) != 2 || v.SecondsLeft == nil || *v.SecondsLeft != 2 {
		t.Errorf("only what changed, and an estimate: %+v", v)
	}
	p.install(preparedInfo, "")
	p.round.End(context.Background(), PrepareTimeout)
	if v = p.view(admin, 0); v.State != PreparationDone || v.Round.Done != 4 || v.Round.ElapsedMS != 8000 {
		t.Errorf("at the end: %+v %+v", v, v.Round)
	}
	p.wantTold("host.prepared success")

	// Who may not read plugins sees how far it is, not which plugins.
	guest := p.roleCaller(t, "guest", authz.HostsRead)
	if v = p.view(guest, 0); v.Details || v.Percent != 100 || len(v.Milestones) != 3 || v.Current != nil || len(v.Plugins)+len(v.Rounds) != 0 {
		t.Errorf("without plugins:read: %+v", v)
	}

	// Nothing to do writes nothing. A new version is an upgrade.
	have := map[string]string{preparedProcess: "0.9.0"}
	if p.begin("link-2", have); p.round != nil {
		t.Error("a round for nothing")
	}
	p.begin("link-2", have, preparedProcess)
	if v = p.view(admin, 0); v.Round.Kind != storage.PreparationUpgrade || len(v.Milestones) != 0 || len(v.Rounds) != 2 {
		t.Errorf("upgrade: %+v", v)
	}
	p.round.Suspend()
}

func TestPreparationThatFailed(t *testing.T) {
	p := newPreparing(t)
	ctx, admin := context.Background(), p.callers["admin"]
	have := map[string]string{preparedProcess: "1.0.0"}
	p.begin("link-1", nil, preparedProcess, preparedRead)
	p.install(preparedProcess, "")
	p.install(preparedRead, strings.Repeat("x", 1000)) // the agent's words
	if code := p.view(admin, 0).Failures[0].Code; len(code) != prepareCodeMost {
		t.Errorf("%d characters of a code are kept", len(code))
	}
	p.round.Again(planned(preparedRead)[0])
	p.install(preparedRead, "load_failed")
	p.round.End(ctx, PrepareTimeout)
	v := p.view(admin, 0)
	if v.State != PreparationFailed || len(v.Failures) != 1 || v.Failures[0].Attempt != 2 || v.Failures[0].Code != "load_failed" || len(v.Plugins) != 3 {
		t.Fatalf("failed: %+v", v)
	}
	host := func() *HostPreparing {
		h, err := p.svc.GetHost.Do(ctx, admin, &GetHostRequest{HostTarget{Project: "A", HostID: p.hostA.ID}})
		if err != nil {
			t.Fatal(err)
		}
		return h.Preparing
	}
	if got := host(); got == nil || *got != (HostPreparing{Kind: "first", State: PreparationFailed, Total: 2, Done: 1, Failed: 1}) {
		t.Errorf("in the list: %+v", got)
	}
	p.wantTold("host.prepared error", "host.prepare_failed error")

	// It fails in the same way at the next connect: nothing new to tell.
	p.begin("link-2", have, preparedRead)
	p.install(preparedRead, "load_failed")
	p.round.End(ctx, PrepareTimeout)
	p.wantTold("host.prepared error", "host.prepare_failed error")

	p.begin("link-3", have, preparedRead)
	p.install(preparedRead, "")
	p.round.End(ctx, PrepareTimeout)
	if v = p.view(admin, 0); v.State != PreparationDone || len(v.Rounds) != 1 || len(v.Failures) != 0 || v.Round.ElapsedMS != 10_000 {
		t.Errorf("tried again: %+v", v)
	}
	if got := host(); got != nil {
		t.Errorf("still in the list: %+v", got)
	}
	p.wantTold("host.prepared error", "host.prepare_failed error", "host.prepared success")
}

// The next link goes on with the round, and knows what was installed at the
// last moment. The old link writes no more.
func TestPreparationGoesOnAfterTheLinkWasLost(t *testing.T) {
	p := newPreparing(t)
	ctx, admin := context.Background(), p.callers["admin"]
	p.begin("link-1", nil, preparedProcess, preparedRead, preparedWrite, preparedInfo)
	p.round.Start(preparedProcess)
	old := p.round
	_, _ = old.save(true)
	p.at = p.at.Add(5 * time.Second)
	if v := p.view(admin, 0); v.State != PreparationRunning {
		t.Fatalf("state %s", v.State)
	}
	p.begin("link-2", map[string]string{preparedProcess: "1.0.0"}, preparedRead, preparedWrite, preparedInfo)
	if mine, err := old.save(true); mine || err != nil {
		t.Error("the old link still writes")
	}
	v := p.view(admin, 0)
	if v.Round.Total != 4 || v.Round.Done != 1 || len(v.Rounds) != 1 || v.Milestones[0].Done != 1 {
		t.Errorf("went on: %+v %+v", v, v.Round)
	}
	p.install(preparedRead, "")
	// The time ran out before the rest.
	p.round.End(ctx, PrepareTimeout)
	if v = p.view(admin, 0); v.Round.Failed != 2 || v.Failures[1].Code != PrepareTimeout {
		t.Errorf("ran out of time: %+v", v)
	}
	old.Suspend()
	p.wantTold("host.prepared error", "host.prepare_failed error", "host.prepare_failed error")
}

// The database is away when the round ends: the end is written later, unless
// another round of the same link has gone on with it meanwhile.
func TestTheEndOfAPreparationIsTriedAgain(t *testing.T) {
	for name, wentOn := range map[string]bool{"alone": false, "went on": true} {
		t.Run(name, func(t *testing.T) {
			p := newPreparing(t)
			p.begin("link-1", nil, preparedProcess)
			p.install(preparedProcess, "")
			rename := func(from, to string) {
				if _, err := p.db.Exec("ALTER TABLE " + from + " RENAME TO " + to); err != nil {
					t.Fatal(err)
				}
			}
			rename("host_preparations", "away")
			old := p.round
			old.End(context.Background(), PrepareTimeout)
			rename("away", "host_preparations")
			if wentOn {
				p.begin("link-1", nil, preparedProcess)
				if mine, err := old.save(true); mine || err != nil {
					t.Errorf("the old round still writes: %v, %v", mine, err)
				}
				p.round.Suspend()
				return
			}
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				r, err := p.db.HostPreparations().Latest(context.Background(), p.hostA.ID)
				if err != nil {
					t.Fatal(err)
				}
				if r.EndedAt > 0 && len(p.told()) == 1 {
					break
				}
				if time.Now().After(end) {
					t.Fatalf("the round has not ended: %+v", r)
				}
			}
			p.wantTold("host.prepared success")
		})
	}
}

func TestSecondsLeft(t *testing.T) {
	for _, c := range []struct{ left, done, plugins, ms, want int64 }{
		{4 << 20, 2 << 20, 3, 3000, 6},
		{40 << 20, 2 << 20, 3, 3000, 60},
		{8 << 20, 2 << 20, 3, 3000, 15},
		{10, 2 << 20, 3, 3000, 1},
		{4 << 20, 2 << 20, 2, 3000, 0},
		{4 << 20, 1 << 19, 3, 3000, 0},
		{4 << 20, 2 << 20, 3, 900, 0},
	} {
		got := secondsLeft(c.left, c.done, c.plugins, c.ms)
		if got == nil && c.want != 0 || got != nil && *got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestEveryMandatoryPluginHasOneGroup(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range MandatorySystemPlugins {
		if seen[id] {
			t.Errorf("%s is there twice", id)
		}
		seen[id] = true
	}
	if name, _ := PluginGroupOf("com.example.chosen"); name != GroupServices {
		t.Errorf("a chosen plugin is in %s", name)
	}
}

// "Retry" installs over the link that this server has, and once at a time.
func TestRetryPreparation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	dr := drain.New()
	ctx = drain.WithState(ctx, dr)
	begun, release := make(chan string), make(chan struct{})
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse { return nil }, f.hostA.AgentID)
	svc := New(Deps{DB: f.db, Links: links, AgentLinks: AgentLinkDeps{
		SystemPlugins: func(work context.Context, _ *core.AgentStreams, h *storage.Host) {
			begun <- h.ID
			select {
			case <-release:
			case <-work.Done():
			}
		},
	}})
	retry := func(role string, h *storage.Host) apierror.Code {
		_, err := svc.RetryPreparation.Do(ctx, f.callers[role], &RetryPreparationRequest{HostTarget: HostTarget{Project: "A", HostID: h.ID}})
		if err == nil {
			return ""
		}
		return KindOf(err)
	}
	if got := retry("viewer", f.hostA); got != apierror.CodeForbidden {
		t.Errorf("viewer: %s", got)
	}
	if got := retry("admin", f.dbA); got != apierror.CodeOffline {
		t.Errorf("offline: %s", got)
	}
	if got := retry("admin", f.hostA); got != "" || <-begun != f.hostA.ID {
		t.Errorf("retry: %s", got)
	}
	sess, _ := links.Get(f.hostA.AgentID)
	if got := retry("admin", f.hostA); got != "" || !sess.Preparing() {
		t.Errorf("while it runs: %s", got) // a second one would wait for begun
	}
	close(release)
	svc.installing(f.hostA.AgentID).Lock()
	if sess.Preparing() {
		t.Error("still preparing at the end")
	}
	svc.installing(f.hostA.AgentID).Unlock()

	release = nil
	if got := retry("admin", f.hostA); got != "" || <-begun != f.hostA.ID {
		t.Errorf("retry: %s", got)
	}
	dr.Shutdown(ctx, drain.Plan{}) // waits for the work
	if !sess.Preparing() {
		t.Error("what a stopping server left reads as missing for good")
	}
}
