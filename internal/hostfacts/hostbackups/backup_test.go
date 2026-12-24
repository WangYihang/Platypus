package hostbackups

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

var now = time.Date(2026, 6, 10, 8, 0, 0, 0, time.UTC).Unix()

const mb = 1 << 20

func dump(tag string) *storage.BackupCheck {
	return &storage.BackupCheck{ID: "c", Name: "Database dump", Path: "/backup/db/*.gz", Tag: tag, MaxAgeSec: 26 * hour, MinSize: mb}
}

// files are one a day, the newest first, that many seconds old.
func files(age int64, sizes ...int64) *NewestFiles {
	f := &NewestFiles{Status: NewestOK, Matched: len(sizes)}
	for i, size := range sizes {
		f.Files = append(f.Files, NewestFile{Path: "/backup/db/" + string(rune('a'+i)) + ".gz", Size: size, MtimeUnix: now - age - int64(i)*86400})
	}
	return f
}

func TestJudgeFiles(t *testing.T) {
	ageOnly := dump("")
	ageOnly.AgeOnly, ageOnly.MinSize = true, 0
	directory := files(4*hour, 0, 0, 0, 0)
	directory.IsDir = true
	history := []*storage.BackupFile{
		{Path: "/backup/db/a.gz", Size: 1, MadeAtUnix: now - 4*hour}, // this one
		{Path: "/other/x.gz", Size: 1, MadeAtUnix: now - 86400},
		{Path: "/backup/db/a.gz", Size: 800 * mb, MadeAtUnix: now - 86400},
		{Path: "/backup/db/a.gz", Size: 840 * mb, MadeAtUnix: now - 2*86400},
		{Path: "/backup/db/a.gz", Size: 850 * mb, MadeAtUnix: now - 3*86400},
	}
	future := files(-3*86400, 5*mb)
	small := &Backup{Target: "/backup/db/*.gz", Problem: ruleSmall, Detail: "was small", Found: true, SinceUnix: 5}
	for name, c := range map[string]struct {
		check   *storage.BackupCheck
		found   *NewestFiles
		history []*storage.BackupFile
		old     *Backup
		want    string // state, problem or why
		detail  string
	}{
		"good":                        {dump(""), files(4*hour, 840*mb, 830*mb, 820*mb, 840*mb), nil, nil, "good", ""},
		"too old":                     {dump(""), files(27*hour, 840*mb), nil, nil, "backup_old", "The last change of the newest, /backup/db/a.gz, was at 2026-06-09 05:00 UTC, more than 26 hours ago."},
		"just in time":                {dump(""), files(26*hour, 840*mb), nil, nil, "good", ""},
		"no file":                     {dump(""), files(0), nil, nil, "backup_missing", "No file matches /backup/db/*.gz."},
		"missing with a tag":          {dump("db"), &NewestFiles{Status: NewestMissing}, nil, nil, "backup_missing", "The directory of /backup/db/*.gz is missing."},
		"never there, for all hosts":  {dump(""), &NewestFiles{Status: NewestMissing}, nil, nil, "absent", ""},
		"was there, for all hosts":    {dump(""), &NewestFiles{Status: NewestMissing}, nil, small, "backup_missing", "The directory"},
		"empty":                       {dump(""), files(hour, 0, 840*mb), nil, nil, "backup_empty", "/backup/db/a.gz of 2026-06-10 07:00 UTC is empty."},
		"below the minimum":           {dump(""), files(hour, 3072), nil, nil, "backup_empty", "/backup/db/a.gz of 2026-06-10 07:00 UTC has 3 KiB, less than 1 MiB."},
		"empty, but being written":    {dump(""), files(14*60, 0, 840*mb, 830*mb, 820*mb, 840*mb), nil, nil, "good", ""},
		"empty for 15 minutes":        {dump(""), files(15*60, 0, 840*mb), nil, nil, "backup_empty", "is empty"},
		"the only one, being written": {dump(""), files(60, 0), nil, small, "backup_small", "was small"},
		// One that is written now does not hide that the last one was bad.
		"the one before was empty": {dump(""), func() *NewestFiles {
			f := files(4*hour, 0, 840*mb)
			f.Files = append([]NewestFile{{Path: "/backup/db/new", Size: 9 * mb, MtimeUnix: now}}, f.Files...)
			return f
		}(), nil, nil, "backup_empty", "a.gz"},
		"much smaller":              {dump(""), files(4*hour, 3*mb/2, 840*mb, 830*mb, 10*mb, 850*mb, 845*mb), nil, nil, "backup_small", "/backup/db/a.gz of 2026-06-10 04:00 UTC has 1.5 MiB, the 5 before it about 840 MiB."},
		"half is not much smaller":  {dump(""), files(4*hour, 420*mb, 840*mb, 840*mb, 840*mb), nil, nil, "good", ""},
		"the third file":            {dump(""), files(4*hour, 2*mb, 840*mb, 840*mb), nil, nil, "good", ""},
		"the fourth file":           {dump(""), files(4*hour, 2*mb, 840*mb, 840*mb, 840*mb), nil, nil, "backup_small", "the 3 before it"},
		"written over, smaller":     {dump(""), files(4*hour, 2*mb), history, nil, "backup_small", "the 3 before it about 840 MiB"},
		"a directory, by its age":   {dump(""), directory, nil, nil, "good", ""},
		"by age only":               {ageOnly, files(4*hour, 0, 9*mb, 9*mb, 9*mb), nil, nil, "good", ""},
		"too many":                  {dump(""), &NewestFiles{Status: NewestTooMany, Message: "more than 100 directories"}, nil, nil, "over_limit", ""},
		"unreadable":                {dump(""), &NewestFiles{Status: NewestUnreadable}, nil, nil, "unreadable", ""},
		"unreadable, was a problem": {dump(""), &NewestFiles{Status: NewestUnreadable}, nil, small, "unreadable", "was small"},
		"of the future":             {dump(""), future, nil, nil, "future", ""},
	} {
		b := New(c.check, now).OfFiles(c.found, c.history)
		b.Judge(c.old)
		inChinese(t, b)
		got := b.State
		switch b.State {
		case StateProblem:
			got = b.Problem
		case StateUnchecked:
			got = b.Why
		}
		if got != c.want || !strings.Contains(b.Detail, c.detail) || c.detail == "" && b.Detail != "" {
			t.Errorf("%s: %s %q, want %s %q", name, got, b.Detail, c.want, c.detail)
		}
		if c.old != nil && b.SinceUnix != 5 {
			t.Errorf("%s: since %d", name, b.SinceUnix)
		}
	}
}

func inChinese(t *testing.T, b *Backup) {
	t.Helper()
	detail := strings.TrimSuffix(b.Detail, ".")
	if chinese, known := translate.Chinese.Detail(detail); !known && detail != "" && detail != "was small" {
		t.Errorf("internal/translate/details.go lacks a form of %q: %q", detail, chinese)
	}
}

func TestJudgeUnits(t *testing.T) {
	run := func(active string, good int64) *hostservices.Service {
		return &hostservices.Service{Name: "b.service", Load: "loaded", Active: active, LastGoodUnix: good}
	}
	was := func(since, newest int64) *Backup {
		return &Backup{Target: "b.service", SinceUnix: since, NewestUnix: newest, Found: true}
	}
	for name, c := range map[string]struct {
		tag  string
		unit *hostservices.Service
		old  *Backup
		want string
	}{
		"good":                    {"", run("inactive", now-hour), nil, "good"},
		"too old":                 {"", run("inactive", now-27*hour), nil, "backup_old"},
		"failed, but not long":    {"", run("failed", now-hour), nil, "good"},
		"failed, never good":      {"", run("failed", 0), nil, "backup_old"},
		"no run yet":              {"", run("inactive", 0), nil, "no_run"},
		"no run for too long":     {"", run("inactive", 0), was(now-27*hour, 0), "backup_old"},
		"forgotten by systemd":    {"", run("inactive", 0), was(now-9*86400, now-hour), "good"},
		"unloaded after a run":    {"db", nil, was(now-9*86400, now-hour), "good"},
		"unknown here":            {"", nil, nil, "absent"},
		"unknown, with a tag":     {"db", nil, nil, "backup_missing"},
		"OpenRC has no results":   {"", &hostservices.Service{Name: "b", Active: "started"}, nil, "no_results"},
		"of another unit, no use": {"", run("inactive", 0), &Backup{Target: "x.service", NewestUnix: now}, "no_run"},
	} {
		b := New(&storage.BackupCheck{ID: "c", Unit: "b.service", Tag: c.tag, MaxAgeSec: 26 * hour}, now).OfUnit(c.unit)
		b.Judge(c.old)
		inChinese(t, b)
		got := b.State
		if b.Problem != "" {
			got = b.Problem
		} else if b.Why != "" {
			got = b.Why
		}
		if got != c.want {
			t.Errorf("%s: %s (%s), want %s", name, got, b.Detail, c.want)
		}
	}
}

func TestCompareAndProblems(t *testing.T) {
	was := New(dump(""), now-hour).OfFiles(files(4*hour, 0), nil)
	was.Judge(nil)
	raw, err := json.Marshal(was)
	if err != nil {
		t.Fatal(err)
	}
	is := New(dump(""), now).OfFiles(&NewestFiles{Status: NewestTooMany}, nil)
	is.Judge(nil)
	items := []*storage.AuditItem{is.Item()}
	if p := Problems(items, nil); len(p) != 0 {
		t.Errorf("not checked is no problem: %+v", p[0])
	}
	// But it does not repair one either.
	if err := Compare(items, []*storage.AuditItem{{Name: "c", Item: json.RawMessage(raw)}}); err != nil {
		t.Fatal(err)
	}
	p := Problems(items, nil)
	if len(p) != 1 || p[0].Problem != ruleEmpty || p[0].Item != "c" || p[0].Name != "Database dump" || p[0].Severity != "high" || items[0].Type != StateUnchecked {
		t.Errorf("problems = %+v, type %s", p, items[0].Type)
	}
}

func TestNewestIsComplete(t *testing.T) {
	b := New(dump(""), now).OfFiles(files(60, 1, 2), nil)
	if f, ok := b.Newest(); !ok || f.Size != 2 {
		t.Errorf("remembers %+v, %v: the first is still being written", f, ok)
	}
	if _, ok := New(dump(""), now).OfFiles(files(60, 1), nil).Newest(); ok {
		t.Error("remembers a file that is being written")
	}
}

func TestCheck(t *testing.T) {
	ok := storage.BackupCheck{MaxAgeSec: 26 * hour}
	with := func(change func(*storage.BackupCheck)) storage.BackupCheck {
		c := ok
		change(&c)
		return c
	}
	for want, c := range map[string]storage.BackupCheck{
		"either a path or":     ok,
		"write the home":       with(func(c *storage.BackupCheck) { c.Path = "~/.cache/borg/*/files" }),
		"begins with /":        with(func(c *storage.BackupCheck) { c.Path = "backup/x" }),
		".. is not allowed":    with(func(c *storage.BackupCheck) { c.Path = "/a/../b" }),
		"** is not known":      with(func(c *storage.BackupCheck) { c.Path = "/a/**/b" }),
		"at most 5 *":          with(func(c *storage.BackupCheck) { c.Path = "/*/*/*/*/*/*" }),
		"/ is no backup":       with(func(c *storage.BackupCheck) { c.Path = "//" }),
		"not the name":         with(func(c *storage.BackupCheck) { c.Unit = "a b" }),
		"maximum age":          {Path: "/a", MaxAgeSec: 60},
		"minimum size":         {Path: "/a", MaxAgeSec: hour, MinSize: -1},
		"age only has no mini": {Path: "/a", MaxAgeSec: hour, MinSize: 1, AgeOnly: true},
	} {
		if got, err := Check(c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %+v, %v; want %q", c, got, err, want)
		}
	}
	if c, err := Check(storage.BackupCheck{Path: " /backup//db/ ", MaxAgeSec: hour}); err != nil || c.Path != "/backup/db" {
		t.Errorf("path = %+v, %v", c, err)
	}
	if c, err := Check(storage.BackupCheck{Unit: "restic@home", MaxAgeSec: hour, MinSize: 5}); err != nil || c.Unit != "restic@home.service" || c.MinSize != 0 {
		t.Errorf("unit = %+v, %v", c, err)
	}
}

func TestBytes(t *testing.T) {
	for n, want := range map[int64]string{0: "0 bytes", 1023: "1023 bytes", 1536: "1.5 KiB", mb - 1: "1 MiB", 840 * mb: "840 MiB", 1_536 * mb: "1.5 GiB", 5 << 40: "5 TiB"} {
		if got := bytes(n); got != want {
			t.Errorf("%d: %s, want %s", n, got, want)
		}
	}
}
