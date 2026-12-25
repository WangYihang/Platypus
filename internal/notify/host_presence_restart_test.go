package notify

import (
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// presenceRig is a server with the bot, whose clock the test moves.
type presenceRig struct {
	t    *testing.T
	db   *storage.DB
	now  time.Time
	sent recordingNotifier
	m    *HostPresenceMonitor
	ids  map[string]string // by name
}

func newPresenceRig(t *testing.T, hosts ...string) *presenceRig {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	owner, err := storage.EnsureSystemUser(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.EnsureDefaultProject(t.Context(), db, owner); err != nil {
		t.Fatal(err)
	}
	r := &presenceRig{t: t, db: db, now: time.Unix(1_700_000_000, 0).UTC(), ids: map[string]string{}}
	r.seen(hosts...)
	return r
}

// seen notes a contact of hosts, which are enrolled with the first one.
func (r *presenceRig) seen(hosts ...string) {
	r.t.Helper()
	for _, name := range hosts {
		h, err := r.db.Hosts().Upsert(r.t.Context(), &storage.HostIdentity{ProjectID: storage.DefaultProjectID, MachineID: name, Fingerprint: name, Hostname: name, AgentID: name, SeenAt: r.now, InitialApproval: storage.HostApprovalApproved})
		if err != nil {
			r.t.Fatal(err)
		}
		r.ids[name] = h.ID
	}
}

// start is another process, or another server that now leads.
func (r *presenceRig) start() {
	r.t.Helper()
	m, err := NewHostPresenceMonitor(r.db, &r.sent, HostPresenceConfig{Language: translate.English, TitleTemplate: "{{.Host}} {{.Event}}"})
	if err != nil {
		r.t.Fatal(err)
	}
	m.now = func() time.Time { return r.now }
	r.m = m
	m.begin()
}

// run polls for d, in which online are seen, and wants these messages.
func (r *presenceRig) run(d time.Duration, online []string, want ...string) {
	r.t.Helper()
	r.sent.notes = nil
	for end := r.now.Add(d); r.now.Before(end); r.now = r.now.Add(presenceSpacing) {
		r.seen(online...)
		if err := r.m.poll(r.t.Context()); err != nil {
			r.t.Fatal(err)
		}
	}
	var got []string
	for _, n := range r.sent.notes {
		got = append(got, n.Title)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		r.t.Errorf("told %q, want %q", got, want)
	}
}

func TestHostPresenceRestart(t *testing.T) {
	const down, settled = 2 * time.Minute, 10 * time.Minute
	all := []string{"a", "b"}
	started := func(t *testing.T) *presenceRig {
		r := newPresenceRig(t, all...)
		r.start()
		r.run(settled, all)
		return r
	}
	t.Run("all come back", func(t *testing.T) {
		r := started(t)
		r.now = r.now.Add(down)
		r.start()
		r.run(4*time.Minute, nil) // agents need some time
		r.run(settled, all)
	})
	t.Run("one stays away", func(t *testing.T) {
		r := started(t)
		r.now = r.now.Add(down)
		r.start()
		r.run(settled, []string{"a"}, "b host.offline")
	})
	t.Run("one was offline before", func(t *testing.T) {
		r := started(t)
		r.run(settled, []string{"a"}, "b host.offline")
		r.now = r.now.Add(down)
		r.start()
		r.run(settled, []string{"a"})
		r.now = r.now.Add(down)
		r.start()
		r.run(settled, all, "b host.online")
	})
	t.Run("another server leads, and the first again", func(t *testing.T) {
		r := started(t)
		first := r.m
		r.start()
		r.run(settled, []string{"a"}, "b host.offline")
		r.m = first
		first.begin()
		r.run(settled, []string{"a"})
		r.run(settled, all, "b host.online")
	})
	t.Run("a mute across the restart", func(t *testing.T) {
		r := started(t)
		mute := storage.AlertMute{ProjectID: storage.DefaultProjectID, HostID: r.ids["b"], CreatedBy: "u", StartsAt: r.now.UnixMilli(), EndsAt: r.now.Add(time.Hour).UnixMilli()}
		if err := r.db.Alerts().CreateMute(t.Context(), &mute, 1, r.now); err != nil {
			t.Fatal(err)
		}
		r.run(settled, []string{"a"})
		r.now = r.now.Add(down)
		r.start()
		r.run(settled, []string{"a"})
		r.run(time.Hour, []string{"a"}, "b host.offline")
	})
	t.Run("a new host", func(t *testing.T) {
		r := started(t)
		r.now = r.now.Add(down)
		r.start()
		r.run(settled, all)
		r.run(settled, []string{"a", "b", "c"}, "c host.online")
	})
	t.Run("first start", func(t *testing.T) {
		r := newPresenceRig(t, all...)
		// The alerts engine knows that both were online before the update.
		var changes []storage.HostChange
		for _, name := range all {
			changes = append(changes, storage.HostChange{ID: r.ids[name], ProjectID: storage.DefaultProjectID, Online: true})
		}
		if err := r.db.Alerts().NoteHostChanges(t.Context(), changes, r.now); err != nil {
			t.Fatal(err)
		}
		r.now = r.now.Add(down)
		r.start()
		r.run(time.Minute, nil)
		r.run(settled, all)
	})
}
