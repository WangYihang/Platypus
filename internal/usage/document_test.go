package usage

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/pkg/version"
)

const testID = "0123456789abcdef0123456789abcdef"

func newTest(t *testing.T) *Service {
	t.Helper()
	db := storagetest.OpenDB(t)
	if _, err := storage.EnsureSystemUser(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return New(Options{DB: db, Address: "https://example.org", Mesh: func() bool { return false }})
}

func documentJSON(t *testing.T, s *Service) (*WeeklyDocument, string) {
	t.Helper()
	d, err := s.document(context.Background(), testID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(raw); err != nil {
		t.Errorf("%s: %v", raw, err)
	}
	return d, string(raw)
}

// A field of the document has to be in fields.json, which is what the website
// tells people, and the other way round.
func TestDocumentHasTheListedFields(t *testing.T) {
	var got, want []string
	for f := range reflect.TypeFor[WeeklyDocument]().Fields() {
		got = append(got, f.Tag.Get("json"))
	}
	for _, f := range Fields {
		want = append(want, f.Name)
		for _, text := range []string{f.What.En, f.What.Zh, f.Why.En, f.Why.Zh} {
			if text == "" {
				t.Errorf("%s: a text is missing", f.Name)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the document has %v, fields.json %v", got, want)
	}
}

// Whoever agreed did so to these fields and values. After a change here, count
// up the format in fields.json, so that they are asked again.
func TestAChangeNeedsANewFormat(t *testing.T) {
	var all []string
	for _, f := range Fields {
		some := f.Some
		if f.Name == "agent_systems" {
			some = nil // a new system is no other kind of fact
		}
		if f.Name == "system" {
			f.One = nil
		}
		all = append(all, f.Name+f.Pattern+strings.Join(f.One, ",")+strings.Join(some, ","))
	}
	sum := sha256.Sum256([]byte(strings.Join(all, "\n")))
	if got := fmt.Sprintf("%d %x", Format, sum[:4]); got != "1 5cc3f7ee" {
		t.Errorf("the format and its fields are now %q", got)
	}
}

func TestDocumentOfANewServer(t *testing.T) {
	d, _ := documentJSON(t, newTest(t))
	if d.Hosts != "0" || d.OldestAgent != "none" || len(d.AgentSystems) != 0 || len(d.Features) != 0 {
		t.Errorf("%+v", d)
	}
}

// Whatever is in the database, nothing of it that names anybody is sent.
func TestDocumentNamesNobody(t *testing.T) {
	defer func(v string) { version.Version = v }(version.Version)
	version.Version = "v2.1.0-secretcorp.3"

	s := newTest(t)
	ctx, now := context.Background(), time.Now().UTC()
	fleet := storagetest.SeedFleet(t, s.DB, 1, 1)
	project := fleet.Projects[0].ID
	for i, h := range []storage.HostIdentity{
		{OS: "linux", Arch: "amd64", BuildVersion: "v1.9.10"},
		{OS: "linux", Arch: "amd64", BuildVersion: "v1.9.9"},
		{OS: "secret-os", Arch: "secret-arch", BuildVersion: "v1.0.0-secretcorp"},
		{OS: "windows", Arch: "arm64", BuildVersion: "v0.0.0-dev+secret", SeenAt: now.AddDate(0, 0, -31)},
	} {
		id := string(rune('a' + i))
		h.ProjectID, h.MachineID, h.Fingerprint, h.AgentID = project, "secret-"+id, "secret-"+id, "secret-"+id
		h.Hostname, h.CurrentUser, h.PrimaryIP, h.Platform = "secret-"+id+".example.com", "secretuser", "203.0.113.7", "secretplatform"
		if h.SeenAt.IsZero() {
			h.SeenAt = now
		}
		row, err := s.DB.Hosts().Upsert(ctx, &h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE hosts SET approval_status = 'approved' WHERE id = ?`, row.ID); err != nil {
			t.Fatal(err)
		}
	}
	rec := &storage.TerminalRecording{ID: "secret-rec", ProjectID: project, HostID: "secret", Title: "cat /secret/path", FilePath: filepath.Join("secret", "x"), Status: "completed", StartedAt: now}
	if err := s.DB.TerminalRecordings().Create(ctx, rec); err != nil {
		t.Fatal(err)
	}

	d, raw := documentJSON(t, s)
	for _, word := range []string{"secret", "example", "203.0", "scale", "host-0", project} {
		if strings.Contains(raw, word) {
			t.Errorf("%q is in %s", word, raw)
		}
	}
	if d.Version != other || d.OldestAgent != "1.9.9" || d.Hosts != "1-10" {
		t.Errorf("version %s, oldest agent %s, hosts %s", d.Version, d.OldestAgent, d.Hosts)
	}
	if !slices.Contains(d.AgentSystems, "linux/amd64") || slices.Contains(d.AgentSystems, "windows/arm64") {
		t.Errorf("systems %v: want those of hosts seen in the last 30 days", d.AgentSystems)
	}
	if !slices.Equal(d.Features, []string{"recordings"}) {
		t.Errorf("features %v", d.Features)
	}
}

func TestCheckRefuses(t *testing.T) {
	_, good := documentJSON(t, newTest(t))
	for name, bad := range map[string]string{
		"another field":   strings.Replace(good, `{`, `{"hostname":"x",`, 1),
		"a missing field": strings.Replace(good, `"format":1,`, ``, 1),
		"another format":  strings.Replace(good, `"format":1`, `"format":2`, 1),
		"another range":   strings.Replace(good, `"hosts":"0"`, `"hosts":"7"`, 1),
		"another feature": strings.Replace(good, `"features":[]`, `"features":["x"]`, 1),
		"a word twice":    strings.Replace(good, `"features":[]`, `"features":["mcp","mcp"]`, 1),
		"no list":         strings.Replace(good, `"features":[]`, `"features":null`, 1),
		"no number":       strings.Replace(good, testID, ``, 1),
	} {
		if bad == good {
			t.Fatalf("%s: the test changes nothing", name)
		}
		if Check([]byte(bad)) == nil {
			t.Errorf("%s was allowed: %s", name, bad)
		}
	}
}

func TestReleaseAndRanges(t *testing.T) {
	for in, want := range map[string]string{
		"v2.0.0": "2.0.0", "v2.0.0-rc.1": "2.0.0-rc.1", "v0.0.0-dev+0123abc": other,
		"v2.0.0-rc.1-5-gabcdef": other, "": other, "v2.0.0\n": other,
	} {
		if got := release(in); got != want {
			t.Errorf("release(%q) = %q, want %q", in, got, want)
		}
	}
	for n, want := range map[int]string{0: "0", 1: "1-10", 10: "1-10", 11: "11-50", 51: "51-200", 201: "201-1000", 1001: "more"} {
		if got := hostRange(n); got != want || !slices.Contains(field("hosts").One, got) {
			t.Errorf("hostRange(%d) = %q, want %q", n, got, want)
		}
	}
	if got := oldest([]string{"", "v2.0.0-rc.1", "v2.0.0"}); got != "2.0.0-rc.1" {
		t.Errorf("oldest = %s", got)
	}
}
