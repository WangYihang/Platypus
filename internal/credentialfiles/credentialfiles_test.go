package credentialfiles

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
	for name, c := range map[string]struct {
		file                                 string
		check, severity, confidence, evident string
	}{
		"everyone": {
			`"path":"/home/ann/.aws/credentials","certain":true,"owner":"ann","uid":7,"gid":7,"mode":420,"flags":["readable_by_everyone"]`,
			"readable_by_everyone", "high", "high", "/home/ann/.aws/credentials, mode 0644, owner ann, gid 7",
		},
		"maybe none in it": {
			`"path":"/srv/a/.env","certain":false,"mode":420,"flags":["readable_by_everyone"]`,
			"readable_by_everyone", "medium", "medium", "/srv/a/.env, mode 0644, may hold no credential",
		},
		"home not seen": {
			`"path":"/data/ann/.pgpass","certain":true,"mode":438,"dirs_unknown":true,"flags":["writable_by_everyone"]`,
			"writable_by_everyone", "high", "medium", "/data/ann/.pgpass, mode 0666",
		},
		"people": {
			`"path":"/p","certain":true,"mode":416,"gid":1000,"flags":["readable_by_group"]`, "readable_by_group", "medium", "high", "/p, mode 0640, gid 1000",
		},
		"service": {
			`"path":"/p","certain":true,"mode":416,"gid":999,"flags":["readable_by_group"]`, "readable_by_group", "low", "high", "/p, mode 0640, gid 999",
		},
		"nobody": {
			`"path":"/p","certain":true,"mode":384,"uid":55,"flags":["owner_has_no_account"]`, "owner_has_no_account", "medium", "high", "/p, mode 0600, owner uid 55",
		},
		"directory": {
			`"path":"/root/.my.cnf","certain":true,"mode":420,"closed_by":"/root","flags":["protected_by_directory_only"]`,
			"protected_by_directory_only", "low", "high", "/root/.my.cnf, mode 0644, closed by /root",
		},
		"unknown": {`"path":"/p","certain":true,"mode":384,"flags":["from_the_future"]`, "other", "low", "high", "/p, mode 0600, flag from_the_future"},
	} {
		it, err := Item(json.RawMessage(`{"kind":"cloud",` + c.file + `}`))
		if err != nil {
			t.Fatal(err)
		}
		found := Evaluate([]*storage.AuditItem{it})
		if len(found) != 1 {
			t.Errorf("%s: %d findings", name, len(found))
			continue
		}
		f := found[0]
		if f.CheckID != "credential_files."+c.check || f.Severity != c.severity || f.Confidence != c.confidence || f.Evidence != c.evident {
			t.Errorf("%s: %s %s %s %q", name, f.CheckID, f.Severity, f.Confidence, f.Evidence)
		}
		if it.Flags[0].Severity != c.severity {
			t.Errorf("%s: the flag is %s, the finding %s", name, it.Flags[0].Severity, c.severity)
		}
	}
	it, err := Item(json.RawMessage(`{"kind":"git","path":"/home/ann/.netrc","user":"ann","flags":[]}`))
	if err != nil || it.Type != "git" || it.User != "ann" || it.Name != "/home/ann/.netrc" || len(Evaluate([]*storage.AuditItem{it})) != 0 {
		t.Errorf("item = %+v, %v", it, err)
	}
}

// Every flag and kind of the collector is known here, and the other way
// round.
func TestRules_CoverTheCollector(t *testing.T) {
	for file, c := range map[string]struct {
		pattern string
		known   []string
	}{
		"access.rs": {`(?m)^pub const [A-Z_]+: &str = "([a-z_]+)";`, rules.Flags()},
		"places.rs": {`(?s)place\(\s*"([a-z_]+)"`, Kinds},
	} {
		src, err := os.ReadFile("../../examples/plugins/system/sys-credential-files-linux/src/" + file)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, m := range regexp.MustCompile(c.pattern).FindAllStringSubmatch(string(src), -1) {
			names = append(names, m[1])
		}
		if file == "places.rs" {
			names = append(names, "env_file")
		}
		slices.Sort(names)
		known := slices.Sorted(slices.Values(c.known))
		if names = slices.Compact(names); !slices.Equal(names, known) {
			t.Errorf("%s: collector: %v\nserver: %v", file, names, known)
		}
	}
	for _, r := range rules.Rules {
		if r.Title == "" || r.Description == "" || r.Remediation == "" || strings.HasSuffix(r.Title, ".") {
			t.Errorf("%s: %+v", r.ID, r)
		}
	}
}
