package operations

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	for i := range 60 {
		text := fmt.Sprintf("next%02d", i)
		h := searchFile(t, log, text, 1_000_000)
		if len(h.Entries) != 1 {
			t.Fatalf("%s: %+v", text, h)
		}
		e := h.Entries[0]
		if at := strings.Index(e.Text, text); strings.Contains(e.Text, "nter2") || !e.Cut || at < 300 || at > 600 {
			t.Errorf("%s at %d: %.700q", text, at, e.Text)
		}
	}
}

// searchFile runs the script here, with the secrets masked.
func searchFile(t *testing.T, log, text string, bytes int) *LogSearchHost {
	t.Helper()
	return searchFileAs(t, storage.InventoryModeMasked, log, text, bytes)
}

func searchFileAs(t *testing.T, mode, log, text string, bytes int) *LogSearchHost {
	t.Helper()
	masks := map[string]string{storage.InventoryModeMasked: "1"}[mode]
	cmd := exec.Command("sh", "-c", `script=$1; shift; eval "$script"`, "platypus-logs", logSearchScript, "file", log, "0", "1", "5", "30", strconv.Itoa(bytes), masks)
	stdin, _ := cmd.StdinPipe() // open until the search has ended
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(stdin, text+"\n")
	said, _ := io.ReadAll(stdout)
	_ = cmd.Wait()
	r := &logFinds{
		host: &LogSearchHost{}, req: &LogSearchRequest{Text: text, Source: LogSourceFile, Name: log, Until: time.Now()}, most: 5, now: time.Now(), zone: time.UTC, enough: func() {},
		red: inventory.NewRedactor(&storage.InventoryPolicy{Mode: mode}, true),
	}
	r.write(said)
	r.finish(nil, "")
	return r.host
}

// What is shown was masked as a whole, wherever a secret and its name are.
func TestLogSearchScript_Secrets(t *testing.T) {
	log := filepath.Join(t.TempDir(), "app.log")
	const start, key = "2026-01-02 10:00:00 ", "MIIEpAIBAAKCAQEA0Z3VS5JJ"
	fill := func(n int) string { return strings.Repeat("a=b ", n/4) }
	long := func(n int) string { return strings.Repeat("A", n) }
	for name, c := range map[string]struct {
		entry string
		found bool // with the secrets masked
	}{
		"name in the head":          {start + `PASSWORD="` + long(8200) + `SEARCHME"`, false},
		"name in the gap":           {start + fill(2000) + `PASSWORD="` + long(7000) + ` SEARCHME"`, false},
		"name in the rest":          {start + fill(9000) + `PASSWORD="x SEARCHME"`, false},
		"name far before":           {start + fill(20000) + `PASSWORD="` + long(40000) + ` SEARCHME"`, false},
		"name too far before":       {start + `PASSWORD="` + long(90000) + ` SEARCHME"`, false},
		"name in a line before":     {start + "x\n " + `PASSWORD="` + strings.Repeat(long(99)+"\n ", 700) + `SEARCHME"`, false},
		"end behind the cut":        {start + fill(100) + "https://bob:SEARCHME" + long(9000) + "@web/", false},
		"after the secret":          {start + `PASSWORD="` + long(8200) + `" SEARCHME`, true},
		"before a long secret":      {start + fill(400) + `SEARCHME PASSWORD="` + long(90000) + `"`, true},
		"no secret":                 {start + fill(60000) + "SEARCHME " + fill(90000), true},
		"too long for the masking":  {start + fill(90000) + "SEARCHME", false},
		"a key, a line for each":    {"-----BEGIN PRIVATE KEY-----\n" + key + "\nSEARCHME" + key + "\n-----END PRIVATE KEY-----", false},
		"after a key without times": {"-----BEGIN PRIVATE KEY-----\n" + key + "\n-----END PRIVATE KEY-----\nSEARCHME", true},
	} {
		if err := os.WriteFile(log, []byte(c.entry+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := searchFile(t, log, "searchme", 1_000_000)
		// Nothing says that an entry was left out.
		if h.State != "done" || h.Stopped != "" || len(h.Entries) > 1 || (len(h.Entries) == 1) != c.found {
			t.Errorf("%s: %.300s", name, fmt.Sprintf("%+v", h))
		}
		for _, e := range h.Entries {
			if strings.Contains(e.Text, "AAAA") || len(e.Text) > maxLogLine || !strings.Contains(e.Text, "SEARCHME") {
				t.Errorf("%s: shows %.300s", name, e.Text)
			}
		}
		if h = searchFileAs(t, storage.InventoryModeFull, log, "searchme", 1_000_000); len(h.Entries) != 1 || !strings.Contains(h.Entries[0].Text, "SEARCHME") {
			t.Errorf("%s, not masked: %.300s", name, fmt.Sprintf("%+v", h))
		}
	}
	// A part of a file can begin within a key.
	text := key + "\n" + key + "\n" + key + "\n-----END PRIVATE KEY-----\n" + start + key + "\n"
	if err := os.WriteFile(log, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if h := searchFile(t, log, "miie", len(text)-5); len(h.Entries) != 1 || !strings.HasPrefix(h.Entries[0].Text, start) || h.Stopped != "read" {
		t.Errorf("a part of a file: %.400s", fmt.Sprintf("%+v", h))
	}
}

// The host reads a long line in pieces of 8 KiB, and only the end of a large file.
func TestLogSearchScript_Pieces(t *testing.T) {
	const piece = 8192
	log := filepath.Join(t.TempDir(), "app.log")
	start := `2026-01-02 10:00:00 {"password":"hunter2 `
	start += strings.Repeat("s", 310-len(start)) + `","b":"`
	line := start + strings.Repeat("x", 3*piece-4-len(start)) + "ACROSS" + strings.Repeat("y", 3*piece) + "\n"
	next := "2026-01-02 10:00:01 token=hunter2 next\n"
	if err := os.WriteFile(log, []byte(line+next), 0o600); err != nil {
		t.Fatal(err)
	}
	h := searchFile(t, log, "across", 10*piece)
	if len(h.Entries) != 1 || h.State != "done" || !h.Entries[0].Cut || !strings.HasPrefix(h.Entries[0].Text, `2026-01-02 10:00:00 {"password":[redacted],"b":"xxx`) || !strings.Contains(h.Entries[0].Text, "xACROSSy") {
		t.Errorf("a text in two pieces: %.400s", fmt.Sprintf("%+v", h))
	}
	if h := searchFile(t, log, "next", 10*piece); len(h.Entries) != 1 || h.Entries[0].Text != "2026-01-02 10:00:01 token=[redacted] next" || h.State != "done" {
		t.Errorf("the line after a long one: %.400s", fmt.Sprintf("%+v", h))
	}
	// The part begins in the secret, whose name is not read then.
	if h := searchFile(t, log, "next", len("ter2 next\n")); len(h.Entries) != 0 || h.Stopped != "read" {
		t.Errorf("a part of a line: %.400s", fmt.Sprintf("%+v", h))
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
			out: "\x01Fa\n\x01E\nhit\n\x01E\n" + line("10:00:00") + file("10:00:00", "10:00:00") + "\x01X\n"},
		"other days": {source: LogSourceFile, state: "done",
			out: "\x01Fa\n\x01E\n2025-01-02 10:00:00 hit\n" + file("10:00:00", "10:00:00") + "\x01X\n"},
		"awk failed":                  {source: LogSourceFile, state: "failed", code: "upstream", out: "\x01Fa\n\x01X\n"},
		"only a file of another kind": {source: LogSourceFile, state: "done", out: "\x01Fa\n\x01G\n\x01X\n"},
		"more entries": {source: LogSourceFile, state: "partial", stopped: "entries", n: 1, first: day("10:00:00"), from: day("10:00:00"),
			out: "\x01Fa\n\x01E\n" + line("10:00:00") + "\x01M\n" + file("09:00:00", "10:00:00")},
		"more, but older than asked": {source: LogSourceFile, state: "done", n: 1, first: day("10:00:00"),
			out: "\x01Fa\n\x01E\n" + line("10:00:00") + "\x01E\n2026-01-01 01:00:00 hit\n\x01M\n" + file("01:00:00", "10:00:00")},
		"more, but none may be seen": {source: LogSourceFile, state: "done",
			out: "\x01Fa\n\x01E\n2026-01-02 10:00:00 [redacted]\n\x01M\n" + file("09:00:00", "10:00:00") + "\x01X\n"},
		"more, but one is hidden": {source: LogSourceFile, state: "done", n: 1, first: day("10:00:00"),
			out: "\x01Fa\n\x01E\n" + line("10:00:00") + "\x01E\n2026-01-02 09:30:00 [redacted]\n\x01M\n" + file("09:00:00", "10:00:00") + "\x01X\n"},
		"more, but all are too new": {source: LogSourceFile, state: "partial", stopped: "read", from: day("13:00:00"),
			out: "\x01Fa\n\x01E\n" + line("13:00:00") + "\x01M\n" + file("09:00:00", "13:00:00") + "\x01X\n"},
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
