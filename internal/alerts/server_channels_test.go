package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// serverChannel is told of all projects.
func (r *receiver) serverChannel(kind, least string) *storage.AlertChannel {
	r.Helper()
	ch := &storage.AlertChannel{Name: "Ops", Kind: kind, Target: "h", Enabled: true, Language: translate.English, TimeZone: "UTC", HostEvents: true, LeastSeverity: least,
		Events: []string{storage.EventHostApproved}}
	r.must(r.db.Alerts().CreateChannel(r.Context(), ch, storage.ChannelSettings{settingURL: r.url}, 20, "u-scale", r.now))
	return ch
}

func TestServerChannelTellsOfSeveralProjects(t *testing.T) {
	r := newReceiver(newWorldOf(t, 2, 1))
	r.serverChannel(ChannelJSON, "high")
	r.serverChannel(ChannelSlack, "critical")
	r.serverChannel(ChannelNtfy, "")
	other := r.fleet.Hosts[1][0]
	rule := r.rule(storage.AlertSSHKeyAdded)
	r.raise(rule, "disk") // high
	r.must(r.db.Alerts().NoteHostChanges(t.Context(), []storage.HostChange{
		{ID: r.host.ID, ProjectID: r.host.ProjectID, Name: "web-1", Online: true, LastSeenAt: r.now},
		{ID: other.ID, ProjectID: other.ProjectID, Name: "db-9", Online: true, LastSeenAt: r.now},
	}, r.now))
	for _, got := range r.sent(time.Second) {
		raw := string(got.raw)
		if got.body.Version == 0 {
			if strings.Contains(raw, "Title of disk") || !strings.Contains(raw, "2 hosts came online in 2 projects") || !strings.Contains(raw, "P001 · ") {
				t.Errorf("without alerts: %s", raw)
			}
			continue
		}
		b := got.body
		if b.Project != nil || b.URL != "https://p.example/projects" || len(b.Alerts) != 1 || len(b.Hosts) != 2 || b.Alerts[0].Project == nil {
			t.Fatalf("json: %s", raw)
		}
		for _, h := range b.Hosts {
			if h.Project == nil || h.ID == other.ID && (h.Project.Name != "P001" || !strings.Contains(h.URL, "/projects/p001/hosts/")) {
				t.Errorf("host %+v", h)
			}
		}
	}
	if len(r.got) != 3 {
		t.Errorf("%d messages", len(r.got))
	}
}

func TestServerChannelAboutOneProject(t *testing.T) {
	r := newReceiver(newWorldOf(t, 2, 1))
	r.serverChannel(ChannelSlack, "")
	other := r.fleet.Hosts[1][0]
	r.must(r.db.Alerts().NoteHostChanges(t.Context(), []storage.HostChange{{ID: other.ID, ProjectID: other.ProjectID, Name: "db-9", Online: true, LastSeenAt: r.now}}, r.now))
	got := r.sent(time.Second)
	if len(got) != 1 || !strings.Contains(string(got[0].raw), "P001 · ") || !strings.Contains(string(got[0].raw), "/projects/p001/hosts/"+other.ID) {
		t.Fatalf("got %+v", got)
	}
}

// A mute holds for what a channel of the server tells of its project only.
func TestServerChannelKeepsMutes(t *testing.T) {
	r := newReceiver(newWorldOf(t, 2, 1))
	r.serverChannel(ChannelJSON, "")
	other := r.fleet.Hosts[1][0]
	r.must(r.db.Alerts().CreateMute(t.Context(), &storage.AlertMute{ProjectID: r.host.ProjectID, CreatedBy: "u-scale", StartsAt: r.now.UnixMilli(), EndsAt: r.now.Add(time.Hour).UnixMilli()}, 10, r.now))
	r.must(r.db.Alerts().NoteHostChanges(t.Context(), []storage.HostChange{
		{ID: r.host.ID, ProjectID: r.host.ProjectID, Name: "web-1", Online: true, LastSeenAt: r.now},
		{ID: other.ID, ProjectID: other.ProjectID, Name: "db-9", Online: true, LastSeenAt: r.now},
	}, r.now))
	got := r.sent(time.Second)
	if len(got) != 1 || len(got[0].body.Hosts) != 1 || got[0].body.Hosts[0].ID != other.ID {
		t.Fatalf("got %+v", got)
	}
}

// The disk of the server is of no project.
func TestServerChannelToldOfDisk(t *testing.T) {
	r := newReceiver(newWorldOf(t, 1, 1))
	r.tell(r.ch(ChannelJSON, ""), storage.EventServerDiskLow) // of a project: is not told
	for _, kind := range []string{ChannelJSON, ChannelSlack} {
		r.tell(r.serverChannel(kind, ""), storage.EventServerDiskLow)
	}
	disk := storage.EventDisk{Path: "/data", Level: "low", FreeBytes: 900 << 20, TotalBytes: 40 << 30}
	r.must(r.db.NoteDisks(t.Context(), map[string]string{"/data": "low"}, []storage.EventDisk{disk}, r.now))
	got := r.sent(time.Second)
	if len(got) != 2 {
		t.Fatalf("%d messages", len(got))
	}
	for _, g := range got {
		raw := string(g.raw)
		if g.body.Version == 0 {
			if !strings.Contains(raw, "/data has 900 MB free of 40.0 GB") || !strings.Contains(raw, "https://p.example/admin/server") {
				t.Errorf("text: %s", raw)
			}
			continue
		}
		if len(g.body.Events) != 1 || g.body.Events[0].Disk == nil || *g.body.Events[0].Disk != disk || g.body.URL != "https://p.example/admin/server" || g.body.Events[0].URL != g.body.URL {
			t.Errorf("json: %s", raw)
		}
	}
}
