package inventory

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A host that comes back by another way is not collected from again.
func TestRecent(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	day := twoIntervals{24 * time.Hour, time.Hour}
	for name, c := range map[string]struct {
		kind      string
		s         ScheduleSettings
		ago       time.Duration
		err       string
		booted    time.Duration // ago
		installed string        // the version of the plugin now
		want      bool
	}{
		"a minute ago":          {ago: time.Minute, want: true},
		"nearly a day ago":      {ago: 23 * time.Hour, want: true},
		"a day ago":             {ago: 24 * time.Hour},
		"collected every hour":  {kind: storage.InventoryKindSSHAudit, ago: time.Hour},
		"failed":                {ago: time.Minute, err: "broken"},
		"restarted since":       {ago: 2 * time.Minute, booted: time.Minute},
		"a new plugin since":    {ago: time.Minute, installed: "1.3.0"},
		"no schedule":           {s: twoIntervals{}, ago: time.Hour, want: true},
		"no schedule, long ago": {s: twoIntervals{}, ago: 25 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			db, host := newInventoryTestDB(t)
			if c.kind == "" {
				c.kind = storage.InventoryKindEnv
			}
			if c.s == nil {
				c.s = day
			}
			if c.booted == 0 {
				c.booted = 100 * time.Hour
			}
			host.BootTimeUnix = now.Add(-c.booted).Unix()
			if got, err := recent(t.Context(), db, c.s, host, c.kind, now); err != nil || got {
				t.Fatalf("never collected: %v, %v", got, err)
			}
			install := func(version string) {
				t.Helper()
				p := storage.ReportedPlugin{PluginID: PluginFor(c.kind, host.OS), Version: version, Enabled: true}
				if err := db.HostPlugins().RecordReported(t.Context(), host.ID, p, now); err != nil {
					t.Fatal(err)
				}
			}
			install("1.2.0")
			if err := db.InventoryStatuses().RecordFrom(t.Context(), host.ID, host.ProjectID, c.kind, storage.InventoryTriggerConnect,
				now.Add(-c.ago).Unix(), c.err, nil, "1.2.0"); err != nil {
				t.Fatal(err)
			}
			if c.installed != "" {
				install(c.installed)
			}
			if got, err := recent(t.Context(), db, c.s, host, c.kind, now); err != nil || got != c.want {
				t.Errorf("recent = %v, %v; want %v", got, err, c.want)
			}
		})
	}
}

// A second link collects nothing: that would panic on the nil service.
func TestCollectOnConnect_SecondLinkCollectsNothing(t *testing.T) {
	db, host := newInventoryTestDB(t)
	setAgent(t, db, host, "agent-a")
	for _, kind := range Kinds {
		recordAttempt(db, host, kind, storage.InventoryTriggerConnect, nil, nil)
	}
	turns := 0
	CollectOnConnect(t.Context(), db, nil, twoIntervals{24 * time.Hour, time.Hour}, "agent-a", host.ProjectID, func(do func()) bool {
		turns++
		do()
		return true
	})
	if turns != len(Kinds) {
		t.Errorf("%d turns; want %d", turns, len(Kinds))
	}
}
