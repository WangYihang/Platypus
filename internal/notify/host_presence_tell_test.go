package notify

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestHostPresenceTogether(t *testing.T) {
	var changed []transition
	add := func(project string, online bool, n int) {
		for i := range n {
			id := fmt.Sprintf("%s-%02d", project, i+1)
			changed = append(changed, transition{storage.HostPresence{ID: fmt.Sprint(online, id), Hostname: id, ProjectID: project, ProjectSlug: project}, online})
		}
	}
	add("web", false, 12)
	add("web", true, 3)
	add("db", false, 2)
	titles := func(cfg HostPresenceConfig) (*recordingNotifier, []string) {
		r := &recordingNotifier{}
		cfg.WebURL = "https://p.example"
		m, err := NewHostPresenceMonitor(nil, r, cfg)
		if err != nil {
			t.Fatal(err)
		}
		m.tell(t.Context(), slices.Clone(changed), time.Unix(1700000000, 0))
		var out []string
		for _, n := range r.notes {
			out = append(out, n.Title)
		}
		return r, out
	}
	r, got := titles(HostPresenceConfig{})
	want := []string{"[Platypus] 主机下线", "[Platypus] 主机下线", "[Platypus] 12 台主机下线", "[Platypus] 3 台主机上线"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	n := r.notes[2]
	if n.Body != "主机: web-01、web-02、web-03 等 12 台\n项目: web\n时间: 2023-11-14 22:13:20 UTC" || n.URL != "https://p.example/projects/web/hosts" || n.Event != EventHostOffline || !n.Plain {
		t.Fatalf("message %+v", n)
	}
	// A template of the operator is for one host, so each has a message.
	if _, got := titles(HostPresenceConfig{TitleTemplate: "{{.Host}}"}); len(got) != len(changed) {
		t.Fatalf("own template: %q", got)
	}
}
