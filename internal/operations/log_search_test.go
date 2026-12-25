package operations

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestLogTime(t *testing.T) {
	zone := time.FixedZone("", 8*3600)
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, zone)
	for line, want := range map[string]string{
		"2026-01-02 03:04:05,120 ERROR x":                     "2026-01-01T19:04:05.12Z",
		`{"level":"error","ts":"2026-01-02T03:04:05.5Z"}`:     "2026-01-02T03:04:05.5Z",
		"[2026-01-02T03:04:05+0100] x":                        "2026-01-02T02:04:05Z",
		"2026/01/02 03:04:05 [error] 7#7: *1 x":               "2026-01-01T19:04:05Z",
		`10.0.0.1 - - [02/Jan/2026:03:04:05 +0000] "GET / "`:  "2026-01-02T03:04:05Z",
		"Jan  2 03:00:05 web sshd[1]: x":                      "2026-01-01T19:00:05Z",
		"Dec 31 23:00:00 web sshd[1]: x":                      "2025-12-31T15:00:00Z",
		"1767323045.25 x":                                     "2026-01-02T03:04:05.25Z",
		"2026-13-02 03:04:05 x":                               "",
		"plain 12345":                                         "",
		strings.Repeat("x", 300) + "2026-01-02 03:04:05 late": "",
	} {
		if got := rfc3339(logTime(line, zone, now)); got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// A long entry is cut on the host and masked here, which takes the name of a
// secret, wherever the text is.
func TestLogFinds_LongEntry(t *testing.T) {
	log := filepath.Join(t.TempDir(), "app.log")
	var line strings.Builder
	line.WriteString("2026-01-02 10:00:00 " + strings.Repeat("a=b ", 2200) + `DB_PASSWORD="hunter2 hunter2" `)
	for i := range 60 {
		fmt.Fprintf(&line, "next%02d=x ", i)
	}
	if err := os.WriteFile(log, []byte(line.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	red := inventory.NewRedactor(&storage.InventoryPolicy{Mode: storage.InventoryModeMasked}, true)
	for i := range 60 {
		req := &LogSearchRequest{Text: fmt.Sprintf("next%02d", i), Source: LogSourceFile, Name: log, Until: time.Now()}
		cmd := exec.Command("sh", "-c", `script=$1; shift; eval "$script"`, "platypus-logs", logSearchScript, "file", log, "0", "1", "5", "30", "1000000")
		stdin, _ := cmd.StdinPipe() // open until the search has ended
		stdout, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(stdin, req.Text+"\n")
		said, _ := io.ReadAll(stdout)
		_ = cmd.Wait()
		r := &logFinds{host: &LogSearchHost{}, req: req, red: red, most: 5, now: time.Now(), zone: time.UTC, enough: func() {}}
		r.write(said)
		r.finish(nil, "")
		if len(r.host.Entries) != 1 {
			t.Fatalf("%s: %+v", req.Text, r.host)
		}
		e := r.host.Entries[0]
		if at := strings.Index(e.Text, req.Text); strings.Contains(e.Text, "nter2") || !e.Cut || at < 300 || at > 600 {
			t.Errorf("%s at %d: %.700q", req.Text, at, e.Text)
		}
	}
}

// How far a host was searched, from what log_search.sh prints.
func TestLogFinds(t *testing.T) {
	day := func(clock string) string { return "2026-01-02T" + clock + "Z" }
	line := func(clock string) string { return "2026-01-02 " + clock + " hit\n" }
	file := func(from, until string) string { return "\x01A" + line(from) + "\x01Z" + line(until) }
	for name, tc := range map[string]struct {
		source, out                string
		state, stopped, code       string
		from, until, first, second string
		n                          int
	}{
		"all": {source: LogSourceFile, state: "done", n: 1, first: day("10:00:00"),
			out: "\x01O+0000\n\x01Fa\n\x01E\n" + line("10:00:00") + file("09:00:00", "10:00:00") + "\x01X\n"},
		"zone": {source: LogSourceFile, state: "done", n: 1, first: day("08:30:00"),
			out: "\x01O+0130\n\x01Fa\n\x01E\n" + line("10:00:00") + file("09:00:00", "10:00:00") + "\x01X\n"},
		"no time comes last": {source: LogSourceFile, state: "done", n: 2, first: day("10:00:00"),
			out: "\x01Fa\n\x01E\nhit\n\x01E\n" + line("10:00:00") + "\x01X\n"},
		"other days": {source: LogSourceFile, state: "done",
			out: "\x01Fa\n\x01E\n2025-01-02 10:00:00 hit\n\x01X\n"},
		"more entries": {source: LogSourceFile, state: "partial", stopped: "entries", n: 1, first: day("10:00:00"), from: day("10:00:00"),
			out: "\x01Fa\n\x01E\n" + line("10:00:00") + "\x01M\n" + file("09:00:00", "10:00:00")},
		"more, but older than asked": {source: LogSourceFile, state: "done", n: 1, first: day("10:00:00"),
			out: "\x01Fa\n\x01E\n" + line("10:00:00") + "\x01E\n2026-01-01 01:00:00 hit\n\x01M\n" + file("01:00:00", "10:00:00")},
		"more, but none may be seen": {source: LogSourceFile, state: "done",
			out: "\x01Fa\n\x01E\n2026-01-02 10:00:00 [redacted]\n\x01M\n" + file("09:00:00", "10:00:00") + "\x01X\n"},
		"too large": {source: LogSourceFile, state: "partial", stopped: "read", from: day("09:00:00"),
			out: "\x01Fa\n\x01B\n" + file("09:00:00", "10:00:00")},
		"older files not read": {source: LogSourceFile, state: "partial", stopped: "read", from: day("09:00:00"),
			out: "\x01Fa\n" + file("09:00:00", "10:00:00") + "\x01B\n\x01X\n"},
		"too slow": {source: LogSourceFile, state: "partial", stopped: "time", from: day("09:00:00"), until: day("10:00:00"),
			out: "\x01Fa\n\x01T\n" + file("09:00:00", "10:00:00")},
		"second file too slow": {source: LogSourceFile, state: "partial", stopped: "time", from: day("09:00:00"),
			out: "\x01Fa\n" + file("09:00:00", "10:00:00") + "\x01Fb\n\x01T\n" + file("07:00:00", "08:00:00")},
		"journal": {source: LogSourceJournal, state: "partial", stopped: "entries", n: 1, first: day("10:00:00.5"), from: day("10:00:00.5"),
			out: "\x01E\n1767348000.500000 web api[7]: hit\n                              more\n\x01M\n\x01A1767348009.5 web x: y\n\x01Z1767348000.5 web x: y\n\x01X\n"},
		"container": {source: LogSourceContainer, state: "done", n: 1, first: day("10:00:00"),
			out: "\x01Ddocker\n\x01E\n" + day("10:00:00") + " hit\n\x01A" + day("10:00:00") + " hit\n\x01Z" + day("10:00:00") + " hit\n\x01X\n"},
		"a runtime refused": {source: LogSourceContainer, state: "failed", code: "upstream",
			out: "\x01Ddocker\n\x01RError: no log driver\n\x01A\n\x01Z\n\x01X\n"},
		"no such file":   {source: LogSourceFile, state: "failed", code: "no_file", out: "\x01!no_file\n"},
		"ended too soon": {source: LogSourceFile, state: "failed", code: "upstream", out: "\x01O+0000\n"},
	} {
		h := &LogSearchHost{State: "failed", Entries: []LogEntry{}}
		r := &logFinds{
			host: h, req: &LogSearchRequest{Source: tc.source, Name: "shop", Text: "HIT", Since: time.Date(2026, 1, 2, 6, 0, 0, 0, time.UTC), Until: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)},
			red: inventory.NewRedactor(nil, true), most: 10, now: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC), zone: time.UTC, enough: func() {},
		}
		// Pieces end anywhere.
		for _, b := range []byte(tc.out) {
			r.write([]byte{b})
		}
		r.finish(nil, "")
		if h.State != tc.state || h.Stopped != tc.stopped || h.Code != tc.code || h.From != tc.from || h.Until != tc.until || len(h.Entries) != tc.n {
			t.Errorf("%s: %+v", name, h)
			continue
		}
		if tc.n > 0 && h.Entries[0].Time != tc.first {
			t.Errorf("%s: first entry %+v", name, h.Entries[0])
		}
	}
}
