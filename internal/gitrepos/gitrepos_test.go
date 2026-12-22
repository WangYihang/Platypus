package gitrepos

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestRules(t *testing.T) {
	for name, c := range map[string]struct{ repo, want string }{
		"plain":       {`"path":"/home/ann/work","flags":["hooks","shallow"]`, ""},
		"remote":      {`"path":"/srv/a","remotes":[{"name":"origin","url":"https://x/a"},{"name":"web","url":"https://x/b","credential":true}]`, "credential_in_config high high /srv/a, remote web"},
		"header":      {`"path":"/srv/a","flags":["credential_header"]`, "credential_in_config high high /srv/a, in a header"},
		"both":        {`"path":"/srv/a","remotes":[{"name":"web","credential":true}],"flags":["credential_header"]`, "credential_in_config high high /srv/a, remote web"},
		"writable":    {`"path":"/srv/a","mode":511,"owner":"ann","flags":["writable_by_others"]`, "writable_by_others high high /srv/a, mode 0777, owner ann"},
		"web":         {`"path":"/var/www/site"`, "in_web_root medium medium /var/www/site"},
		"the root":    {`"path":"/var/www"`, "in_web_root medium medium /var/www"},
		"not the web": {`"path":"/var/www2/site"`, ""},
		"unknown":     {`"path":"/srv/a","flags":["from_the_future"]`, "other low medium /srv/a, flag from_the_future"},
	} {
		it, err := Item(json.RawMessage(`{"type":"normal",` + c.repo + `}`))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range Evaluate([]*storage.AuditItem{it}) {
			got = append(got, strings.Join([]string{strings.TrimPrefix(f.CheckID, Category+"."), f.Severity, f.Confidence, f.Evidence}, " "))
		}
		if strings.Join(got, "\n") != c.want {
			t.Errorf("%s: %q; want %q", name, got, c.want)
		}
	}
}

func TestItem(t *testing.T) {
	it, err := Item(json.RawMessage(`{"item":"repository","type":"worktree","path":"/home/ann/fix","main":"/home/ann/work","branch":"fix","remotes":[{"name":"origin","url":"ssh://x/a"}],"user":"ann","in_sync":false,"flags":["submodules","runs_programs"]}`))
	if err != nil || it.Type != "worktree" || it.User != "ann" || it.Name != "/home/ann/fix fix ssh://x/a" || len(it.Flags) != 0 {
		t.Fatalf("item = %+v, %v", it, err)
	}
	r := it.Item.(*Repository)
	if !slices.Equal(r.Traits, []string{"submodules", "runs_programs"}) || r.InSync == nil || *r.InSync || r.Remotes == nil || r.Flags == nil {
		t.Errorf("repository = %+v", r)
	}
	// Stored and read again, it is the same.
	stored, err := json.Marshal(r)
	if err != nil || !strings.Contains(string(stored), `"flags":[]`) || !strings.Contains(string(stored), `"traits":["submodules","runs_programs"]`) {
		t.Errorf("stored = %s, %v", stored, err)
	}
}

// Every flag of the collector is a trait or a problem here, and the other
// way round.
func TestSigns_AreThoseOfTheCollector(t *testing.T) {
	src, err := os.ReadFile("../../examples/plugins/system/sys-git-repos-linux/src/repo.rs")
	if err != nil {
		t.Fatal(err)
	}
	_, list, found := strings.Cut(string(src), "let flags = [")
	list, _, end := strings.Cut(list, "\n    ];")
	if !found || !end {
		t.Fatal("the collector has no list of flags")
	}
	var names []string
	for _, m := range regexp.MustCompile(`\(\s*"([a-z_]+)",`).FindAllStringSubmatch(list, -1) {
		names = append(names, m[1])
	}
	if known := append(slices.Clone(Traits), signCredentialHeader, signWritable); !slices.Equal(names, known) {
		t.Errorf("collector: %v\nserver: %v", names, known)
	}
	for _, r := range rules.Rules {
		if r.Title == "" || r.Description == "" || r.Remediation == "" || strings.HasSuffix(r.Title, ".") {
			t.Errorf("%s: %+v", r.ID, r)
		}
	}
}
