package alerts

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestLinesOfTheSame(t *testing.T) {
	alert := func(host, event, rule, severity string, title, reason sentence.Text) storage.NoticedAlert {
		a := &storage.Alert{HostID: host, Hostname: host, RuleID: rule, RuleName: rule, Severity: severity, State: storage.AlertOpen,
			Title: title.String(), Detail: "Detail.", ResolvedReason: reason.String(), Texts: storage.AlertTexts{Title: title, ResolvedReason: reason}}
		return storage.NoticedAlert{Event: event, Alert: a}
	}
	const opened, resolved = storage.AlertEventOpened, storage.AlertEventResolved
	offline, back := sentence.Of("offline", "Host is offline"), sentence.Of("back_online", "The host is back online.")
	disk := func(mount string, percent int) sentence.Text {
		return sentence.Of("disk_full", "Disk %s is %s%% full", "disk", mount, "percent", fmt.Sprint(percent))
	}
	key := sentence.Of("ssh_key_new", "New SSH key for %s", "user", "root")
	late := func(a storage.NoticedAlert) storage.NoticedAlert {
		a.State = storage.AlertResolved
		return a
	}
	for _, c := range []struct {
		name   string
		alerts []storage.NoticedAlert
		hosts  []storage.NoticedHost
		want   string
	}{
		{"two are not many", []storage.NoticedAlert{alert("a", opened, "Off", "medium", offline, nil), alert("b", opened, "Off", "medium", offline, nil)}, nil,
			"[medium] a: Host is offline. Detail.\n[medium] b: Host is offline. Detail."},
		{"offline, the most severe first", []storage.NoticedAlert{
			alert("x", opened, "Key", "high", key, nil), alert("a", opened, "Off", "medium", offline, nil), alert("b", opened, "Off", "medium", offline, nil),
			alert("c", opened, "Off", "medium", offline, nil), alert("d", opened, "Off", "medium", offline, nil), alert("e", opened, "Off", "medium", offline, nil),
		}, nil, "[high] x: New SSH key for root\n[medium] 5 hosts offline: a, b, c and 2 more"},
		{"back", []storage.NoticedAlert{alert("a", resolved, "Off", "medium", offline, back), alert("b", resolved, "Off", "medium", offline, back), alert("c", resolved, "Off", "medium", offline, back)}, nil,
			"[over] 3 hosts back online: a, b, c"},
		{"one subject, other numbers", []storage.NoticedAlert{
			alert("a", opened, "High usage", "medium", disk("/", 97), nil), alert("b", opened, "High usage", "medium", disk("/", 91), nil),
			alert("c", opened, "High usage", "medium", disk("/", 92), nil), alert("d", opened, "High usage", "medium", disk("/srv", 93), nil),
		}, nil, "[medium] 3 hosts (a, b, c): High usage, such as: Disk / is 97% full\n[medium] d: Disk /srv is 93% full. Detail."},
		{"one host three times", []storage.NoticedAlert{alert("a", opened, "Key", "high", key, nil), alert("a", opened, "Key", "high", key, nil), alert("a", opened, "Key", "high", key, nil)}, nil,
			strings.TrimSuffix(strings.Repeat("[high] a: New SSH key for root. Detail.\n", 3), "\n")},
		{"about no host", []storage.NoticedAlert{alert("", opened, "Key", "high", key, nil), alert("a", opened, "Key", "high", key, nil), alert("b", opened, "Key", "high", key, nil), alert("", opened, "Key", "high", key, nil)}, nil,
			"[high] New SSH key for root. Detail.\n[high] a: New SSH key for root. Detail.\n[high] b: New SSH key for root. Detail.\n[high] New SSH key for root. Detail."},
		{"told late", []storage.NoticedAlert{late(alert("a", opened, "Key", "high", key, nil)), late(alert("b", opened, "Key", "high", key, nil)), late(alert("c", opened, "Key", "high", key, nil))}, nil,
			"[high] 3 hosts (a, b, c): New SSH key for root. It is over by now."},
		{"hosts", nil, []storage.NoticedHost{{ID: "1", Name: "a"}, {ID: "2", Name: "b"}, {ID: "3", Name: "c"}, {ID: "4", Name: "d"}, {ID: "5", Name: "e", Online: true}},
			"[offline] 4 hosts: a, b, c and 1 more\n[online] e: since Jan 1, 1970, 00:00 (UTC)"},
		{"hosts, late", nil, []storage.NoticedHost{{ID: "1", Name: "a", ChangedAt: 1}, {ID: "2", Name: "b", ChangedAt: 1}, {ID: "3", Name: "c", ChangedAt: 1}},
			"[offline] 3 hosts: a, b, c. They are online by now."},
	} {
		m := message{listed: c.alerts, hosts: c.hosts, total: map[string]int{opened: len(c.alerts)}, hostsAll: storage.HostCounts{Offline: len(c.hosts)}}
		if got := m.text(5_000, plain); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}

// More hosts than a list has are one line of a text, also at the end of a
// mute, and JSON keeps the list.
func TestManyHostsGoOffline(t *testing.T) {
	const n = 60
	r, _, _ := hostWorld(t, n)
	slack := r.ch(ChannelSlack, "")
	slack.HostEvents = true
	r.must(r.db.Alerts().UpdateChannel(t.Context(), slack, nil, "u-scale", r.now, nil))
	r.mute(time.Hour, storage.AlertMute{})
	r.wantTold("in the mute", r.after(2*time.Minute), "")
	got := r.after(time.Hour)
	if len(got) != 2 {
		t.Fatalf("%d messages, want one per channel", len(got))
	}
	for _, m := range got {
		var s struct{ Text string }
		r.must(json.Unmarshal(m.raw, &s))
		if m.body.Version > 0 {
			if m.body.HostsOffline != n || len(m.body.Hosts) != maxListed {
				t.Errorf("JSON: %d hosts, %d listed", m.body.HostsOffline, len(m.body.Hosts))
			}
		} else if !strings.Contains(s.Text, "[offline] 60 hosts: ") || !strings.Contains(s.Text, " and 57 more\n") || strings.Contains(s.Text, "in all") {
			t.Errorf("text: %s", s.Text)
		}
	}
}
