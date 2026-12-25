package notify

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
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
	for _, c := range []struct {
		language          translate.Language
		titles            []string
		one, many, button string
	}{
		{translate.English, []string{"[Platypus] Host offline", "[Platypus] Host offline", "[Platypus] 12 hosts offline", "[Platypus] 3 hosts online"},
			"**Host**: db-01\n**Project**: db\n**Time**: 2023-11-14 22:13:20 UTC", "Hosts: web-01, web-02, web-03 and 9 more\nProject: web\nTime: 2023-11-14 22:13:20 UTC", "View hosts"},
		{translate.Chinese, []string{"[Platypus] 主机下线", "[Platypus] 主机下线", "[Platypus] 12 台主机下线", "[Platypus] 3 台主机上线"},
			"**主机**: db-01\n**项目**: db\n**时间**: 2023-11-14 22:13:20 UTC", "主机: web-01、web-02、web-03 等 12 台\n项目: web\n时间: 2023-11-14 22:13:20 UTC", "查看主机"},
	} {
		r, got := titles(HostPresenceConfig{Language: c.language})
		if !slices.Equal(got, c.titles) || r.notes[0].Body != c.one {
			t.Fatalf("got %q, want %q; first %q, want %q", got, c.titles, r.notes[0].Body, c.one)
		}
		if n := r.notes[2]; n.Body != c.many || n.LinkText != c.button || n.URL != "https://p.example/projects/web/hosts" || n.Event != EventHostOffline || !n.Plain {
			t.Fatalf("message %+v", n)
		}
	}
	// A template of the operator is for one host, so each has a message.
	if _, got := titles(HostPresenceConfig{TitleTemplate: "{{.Host}}"}); len(got) != len(changed) {
		t.Fatalf("own template: %q", got)
	}
}
