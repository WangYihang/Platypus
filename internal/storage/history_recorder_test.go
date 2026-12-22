package storage_test

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

const historyPath = "/root/.bash_history"

// readHistory collects a history file with these commands, "time command"
// or only the command, a page of size at a time.
func readHistory(t *testing.T, db *storage.DB, h *storage.Host, now int64, size int, lines ...string) {
	t.Helper()
	ctx := context.Background()
	rec := db.CommandHistory().Recorder(h.ID, h.ProjectID, now)
	var entries []*storage.CommandHistoryEntry
	for i, line := range lines {
		e := &storage.CommandHistoryEntry{
			Username: "root", Shell: "bash", SourcePath: historyPath, EntryIndex: int64(i), LineNo: int64(i + 1), Command: line,
		}
		if n, _ := fmt.Sscanf(line, "%d ", &e.OccurredAtUnix); n == 1 {
			_, e.Command, _ = strings.Cut(line, " ")
		}
		entries = append(entries, e)
	}
	for page := range slices.Chunk(entries, size) {
		if err := rec.Add(ctx, page); err != nil {
			t.Fatal(err)
		}
	}
	if err := rec.Close(ctx, true); err != nil {
		t.Fatal(err)
	}
}

// storedHistory lists "first seen: command", in the order of the file.
func storedHistory(t *testing.T, db *storage.DB, h *storage.Host) []string {
	t.Helper()
	page, err := db.CommandHistory().List(context.Background(), h.ID, storage.CommandHistoryFilter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != len(page.Entries) {
		t.Fatalf("%d entries, %d listed", page.Total, len(page.Entries))
	}
	slices.SortFunc(page.Entries, func(a, b storage.CommandHistoryEntry) int {
		return cmp.Or(cmp.Compare(a.EntryIndex, b.EntryIndex), cmp.Compare(a.FirstSeenAtUnix, b.FirstSeenAtUnix))
	})
	out := []string{}
	for _, e := range page.Entries {
		out = append(out, fmt.Sprintf("%d: %s", e.FirstSeenAtUnix, e.Command))
	}
	return out
}

// TestHistoryRecorder reads a file again and again, at 1, 2, 3, ...
func TestHistoryRecorder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reads [][]string
		want  []string
	}{
		{"unchanged", [][]string{{"a", "b", "a"}, {"a", "b", "a"}}, []string{"1: a", "1: b", "1: a"}},
		{"appended", [][]string{{"a", "b"}, {"a", "b", "a"}}, []string{"1: a", "1: b", "2: a"}},
		{
			"trimmed", [][]string{{"a", "b", "c", "d"}, {"c", "d", "e"}, {"d", "e", "f"}},
			[]string{"1: a", "1: b", "1: c", "1: d", "2: e", "3: f"},
		},
		{
			"trimmed, with times", [][]string{{"10 a", "20 b", "30 a"}, {"20 b", "30 a", "40 a"}},
			[]string{"1: a", "1: b", "1: a", "2: a"},
		},
		{
			"trimmed, the same commands entered again", [][]string{{"ls", "cd", "ls", "make"}, {"ls", "make", "ls", "cd"}},
			[]string{"1: ls", "1: cd", "1: ls", "1: make", "2: ls", "2: cd"},
		},
		{
			"a short file whose commands were there long before", [][]string{{"ls", "cd", "make", "vi", "ls"}, {"ls", "cd"}},
			[]string{"1: ls", "1: cd", "1: make", "1: vi", "1: ls", "2: cd"},
		},
		{"cleared", [][]string{{"a", "b"}, {}, {"c"}}, []string{"1: a", "1: b", "3: c"}},
		{
			// As with erasedups. b is not told from the b before, without a
			// time.
			"removed in the middle", [][]string{{"a", "b", "c", "d"}, {"a", "c", "d", "b", "e"}, {"a", "c", "d", "b", "e", "f"}},
			[]string{"1: a", "1: c", "1: d", "1: b", "2: e", "3: f"},
		},
		{
			"removed in the middle, with times", [][]string{{"10 a", "20 b", "30 c"}, {"10 a", "30 c", "40 b"}},
			[]string{"1: b", "1: a", "1: c", "2: b"},
		},
	} {
		for _, size := range []int{1, 500} {
			t.Run(fmt.Sprintf("%s, pages of %d", tc.name, size), func(t *testing.T) {
				db := newTestDB(t)
				h := seedHostForInventoryTest(t, db, seedProject(t, db, "p", "P", seedUser(t, db, "a", user.RoleAdmin)), "alpha")
				for i, lines := range tc.reads {
					readHistory(t, db, h, int64(i+1), size, lines...)
				}
				if got := storedHistory(t, db, h); !slices.Equal(got, tc.want) {
					t.Fatalf("stored %q\nwant   %q", got, tc.want)
				}
			})
		}
	}
}

// TestHistoryRecorder_LongFile: more commands than are held back at once,
// trimmed, and in another collection changed far from the start.
func TestHistoryRecorder_LongFile(t *testing.T) {
	db := newTestDB(t)
	h := seedHostForInventoryTest(t, db, seedProject(t, db, "p", "P", seedUser(t, db, "a", user.RoleAdmin)), "alpha")
	var lines []string
	for i := range 5000 {
		lines = append(lines, fmt.Sprintf("echo %d", i%700))
	}
	total := func() int {
		page, err := db.CommandHistory().List(context.Background(), h.ID, storage.CommandHistoryFilter{Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		return page.Total
	}
	readHistory(t, db, h, 1, 500, lines...)
	lines = append(lines[4:], "x", "echo 1", "y")
	readHistory(t, db, h, 2, 500, lines...)
	if got := total(); got != 5003 {
		t.Fatalf("%d entries after a trim, want 5003", got)
	}
	readHistory(t, db, h, 3, 500, slices.Delete(lines, 4000, 4001)...)
	if got := total(); got != 5003 {
		t.Fatalf("%d entries after a line was removed, want 5003", got)
	}
}

// TestHistoryRecorder_OldDuplicates: of the copies that older releases
// stored, the first one is the one that goes on; the others are not seen
// any more and expire.
func TestHistoryRecorder_OldDuplicates(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	h := seedHostForInventoryTest(t, db, seedProject(t, db, "p", "P", seedUser(t, db, "a", user.RoleAdmin)), "alpha")
	for i, lines := range [][]string{{"a", "b", "c", "d"}, {"b", "c", "d", "e"}, {"c", "d", "e", "f"}} {
		var entries []*storage.CommandHistoryEntry
		for j, c := range lines {
			entries = append(entries, &storage.CommandHistoryEntry{SourcePath: historyPath, EntryIndex: int64(j), Command: c})
		}
		if _, err := db.CommandHistory().UpsertEntries(ctx, h.ID, h.ProjectID, entries, int64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	readHistory(t, db, h, 4, 500, "d", "e", "f", "g")
	readHistory(t, db, h, 5, 500, "e", "f", "g", "h")
	if _, err := db.CommandHistory().DeleteNotSeenSince(ctx, 4, 100); err != nil {
		t.Fatal(err)
	}
	if got, want := storedHistory(t, db, h), []string{"1: d", "2: e", "3: f", "4: g", "5: h"}; !slices.Equal(got, want) {
		t.Fatalf("stored %q, want %q", got, want)
	}
}

// TestHistoryRecorder_DamagedZsh: agents before sys-command-history-linux
// 1.1.1 stored most letters beyond ASCII of a zsh history as U+FFFD. The
// right text goes into the same row.
func TestHistoryRecorder_DamagedZsh(t *testing.T) {
	// What zsh 5.9 wrote for these, and the old agent read of it.
	const good = "echo één 日本語 Ä 😀"
	const damaged = "echo \u00e9\u00e9n \u60f7\ufffd\u60fc\ufffd\u8a83\ufffd \u00c3\ufffd \ufffd\ufffd\ufffd\ufffd\ufffd\ufffd"
	read := func(now int64, db *storage.DB, h *storage.Host, commands ...string) {
		t.Helper()
		ctx := context.Background()
		rec := db.CommandHistory().Recorder(h.ID, h.ProjectID, now)
		var entries []*storage.CommandHistoryEntry
		for i, c := range commands {
			entries = append(entries, &storage.CommandHistoryEntry{Shell: "zsh", SourcePath: historyPath, EntryIndex: int64(i), Command: c})
		}
		if err := errors.Join(rec.Add(ctx, entries), rec.Close(ctx, true)); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		reads [][]string
		want  []string
	}{
		"same order, then trimmed": {
			[][]string{{"a", damaged, "b", damaged}, {"a", good, "b", good, "c"}, {"b", good, "c", good}},
			[]string{"1: a", "1: " + good, "1: b", "1: " + good, "2: c", "3: " + good},
		},
		"moved to the end": {
			[][]string{{"a", damaged, "b", "c"}, {"a", "b", "c", good, "d"}},
			[]string{"1: a", "1: b", "1: c", "1: " + good, "2: d"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := newTestDB(t)
			h := seedHostForInventoryTest(t, db, seedProject(t, db, "p", "P", seedUser(t, db, "a", user.RoleAdmin)), "alpha")
			for i, commands := range tc.reads {
				read(int64(i+1), db, h, commands...)
			}
			if got := storedHistory(t, db, h); !slices.Equal(got, tc.want) {
				t.Fatalf("stored %q\nwant   %q", got, tc.want)
			}
		})
	}
}

// TestHistoryRecorder_WritesWhatChanged: entries that are the same are only
// marked as seen; whatever differs is still written, also the hash of a
// corrected text, by which the entry is found the next time.
func TestHistoryRecorder_WritesWhatChanged(t *testing.T) {
	db := newTestDB(t)
	h := seedHostForInventoryTest(t, db, seedProject(t, db, "p", "P", seedUser(t, db, "a", user.RoleAdmin)), "alpha")
	const damaged, good = "echo \u00c3\ufffd", "echo Ä"
	read := func(now int64, entries ...storage.CommandHistoryEntry) map[string]storage.CommandHistoryEntry {
		t.Helper()
		rec := db.CommandHistory().Recorder(h.ID, h.ProjectID, now)
		for i := range entries {
			entries[i].Shell, entries[i].SourcePath = "zsh", historyPath
			if err := rec.Add(t.Context(), []*storage.CommandHistoryEntry{&entries[i]}); err != nil {
				t.Fatal(err)
			}
		}
		if err := rec.Close(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		page, err := db.CommandHistory().List(t.Context(), h.ID, storage.CommandHistoryFilter{})
		if err != nil || page.Total != 3 {
			t.Fatalf("%d entries, %v; want 3", page.Total, err)
		}
		out := map[string]storage.CommandHistoryEntry{}
		for _, e := range page.Entries {
			out[e.Command] = e
		}
		return out
	}
	entry := func(command, user string, line int64) storage.CommandHistoryEntry {
		return storage.CommandHistoryEntry{Command: command, Username: user, LineNo: line}
	}
	first := read(1, entry("a", "root", 11), entry(damaged, "root", 12), entry("c", "root", 13))
	second := read(2, entry("a", "root", 1), entry(good, "root", 2), entry("c", "eve", 3))

	want := first["a"]
	want.LastSeenAtUnix, want.LineNo = 2, 1
	if second["a"] != want {
		t.Errorf("the same entry: %+v\nwant %+v", second["a"], want)
	}
	want = first[damaged]
	sum := sha256.Sum256([]byte(good))
	want.LastSeenAtUnix, want.LineNo, want.Command, want.CommandHash = 2, 2, good, hex.EncodeToString(sum[:])
	if second[good] != want {
		t.Errorf("the corrected entry: %+v\nwant %+v", second[good], want)
	}
	if e := second["c"]; e.Username != "eve" || e.ID != first["c"].ID || e.LastSeenAtUnix != 2 {
		t.Errorf("another user: %+v", e)
	}
}
