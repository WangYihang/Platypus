package alerts

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func raws(got []request) (out []string) {
	for _, m := range got {
		out = append(out, string(m.raw))
	}
	return out
}

func TestHostDetails(t *testing.T) {
	r, ch, ids := hostWorld(t, 2)
	r.exec(`UPDATE hosts SET platform = 'debian', primary_ip = '10.0.0.7', primary_mac = '02:00:00:00:00:07' WHERE id = ?`, ids[0])
	r.must(r.db.HostAnnotations().SetTag(t.Context(), ids[0], r.host.ProjectID, "env", "prod", "SECRET", 1))
	if got := r.after(2*time.Minute, ids[1]); len(got) != 1 || strings.Contains(string(got[0].raw), "details") {
		t.Fatalf("a channel that did not ask: %v", raws(got))
	}

	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, storage.ChannelSettings{SettingHostDetails: "true"}, "u-scale", r.now, nil))
	r.tell(ch, storage.EventHostPending, storage.EventHostApproved, storage.EventTerminalOpened)
	_, err := r.db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
		ProjectID: r.host.ProjectID, MachineID: "m-new", Fingerprint: "f-new", Hostname: "new", AgentID: "a-new", SeenAt: r.now, NumCPU: 4,
	})
	r.must(err)
	r.did(storage.Activity{Action: "shell.open"}, nil)
	got := r.after(time.Minute, ids...)
	if len(got) != 1 || len(got[0].body.Hosts) != 1 || len(got[0].body.Events) != 2 {
		t.Fatalf("got %v", raws(got))
	}
	d := got[0].body.Hosts[0].Details
	if d == nil || d.Platform != "debian" || d.PrimaryIP != "10.0.0.7" || d.PrimaryMAC != "02:00:00:00:00:07" || d.FirstSeenAt.IsZero() ||
		len(d.Tags) != 1 || d.Tags[0] != (HostTag{"env", "prod"}) || strings.Contains(string(got[0].raw), "SECRET") {
		t.Errorf("host %s", got[0].raw)
	}
	for _, e := range got[0].body.Events {
		if want := e.Event == storage.EventHostPending; (e.Host.Details != nil) != want || want && e.Host.Details.NumCPU != 4 {
			t.Errorf("%s has details %+v", e.Event, e.Host.Details)
		}
	}

	// What is not known is not there, and a host that was deleted has none.
	if raw, err := json.Marshal(NewHostDetails(&storage.Host{}, nil)); err != nil || strings.Count(string(raw), ":\"") != 2 {
		t.Errorf("nothing known: %s, %v", raw, err)
	}
	r.status = 503
	r.after(2*time.Minute, ids[0])
	r.exec(`DELETE FROM hosts WHERE id = ?`, ids[1])
	r.status = 200
	if got := r.sent(5 * time.Minute); len(got) != 1 || got[0].body.Hosts[0].Details != nil {
		t.Errorf("deleted: %v", raws(got))
	}
}

func TestHostDetailsSetting(t *testing.T) {
	w := newReceiver(newWorld(t, 1)).sender
	for _, c := range []struct {
		kind, value string
		ok          bool
	}{{ChannelJSON, "true", true}, {ChannelJSON, "yes", false}, {ChannelSlack, "true", false}} {
		_, err := w.CheckChange(t.Context(), c.kind, storage.ChannelSettings{SettingHostDetails: c.value})
		if (err == nil) != c.ok {
			t.Errorf("%s %q: %v", c.kind, c.value, err)
		}
	}
	off := storage.ChannelSettings{settingURL: "http://127.0.0.1/", SettingHostDetails: " "}
	if _, err := w.CheckNew(t.Context(), ChannelJSON, off); err != nil || len(off) != 1 {
		t.Errorf("off in a new channel: stores %v, %v", off, err)
	}
}
