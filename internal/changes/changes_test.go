package changes

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// next compares c with what old has and returns the new state and the rows.
func next(t *testing.T, old storage.SourceItems, c *Collection) (storage.SourceItems, []storage.InventoryChange) {
	t.Helper()
	key := Key("a key of the server")
	state, rows, err := Compare(key, old, c, Stamp{Hash: fmt.Sprint(old.At), At: old.At + 1})
	if err != nil {
		t.Fatal(err)
	}
	return *state, rows
}

func TestTextsAreBounded(t *testing.T) {
	long := func(s string) string { return s + strings.Repeat("é", 100_000) }
	item := func(value string) *Collection {
		return &Collection{Items: []Item{{
			Type: "entry", Key: long("k"), Group: long("g"), Title: long("t"), User: long("u"), Source: long("s"), Place: long("/p"),
			Fields: []Field{{Name: "command", Value: value}},
		}}}
	}
	base, _ := next(t, storage.SourceItems{}, &Collection{})
	first, rows := next(t, base, item(long("a")))
	if len(rows) != 1 || rows[0].Change != storage.ChangeAdded {
		t.Fatalf("rows: %d", len(rows))
	}
	// Room for a path, five short texts and the names of the fields.
	const most = maxPlace + 6*maxText
	if raw, _ := json.Marshal(rows); len(raw) > most {
		t.Errorf("a change has %d bytes, want at most %d", len(raw), most)
	}
	if len(first.State) > most {
		t.Errorf("the state has %d bytes, want at most %d", len(first.State), most)
	}
	// It is still the same item, and one that differs after the cut changed.
	if _, rows := next(t, first, item(long("a"))); len(rows) != 0 {
		t.Errorf("changes without one: %d", len(rows))
	}
	if _, rows := next(t, first, item(long("a")+"b")); len(rows) != 1 || rows[0].Change != storage.ChangeChanged {
		t.Errorf("rows: %d", len(rows))
	}
}

// What was not read again stays known, but not without end when each
// collection has other items.
func TestUnreadItemsAreBounded(t *testing.T) {
	state := storage.SourceItems{}
	size := 0
	for round := range 30 {
		c := &Collection{Unread: Unread{All: true}}
		for i := range 500 {
			c.Items = append(c.Items, Item{Type: "entry", Key: fmt.Sprintf("%02d/%03d", round, i), Fields: []Field{{Name: "command", Value: strings.Repeat("x", 1000)}}})
		}
		var rows []storage.InventoryChange
		state, rows = next(t, state, c)
		for _, r := range rows {
			if r.Change == storage.ChangeRemoved {
				t.Fatalf("round %d: %s counts as removed", round, r.ItemKey)
			}
		}
		if round == 1 && len(state.State) < 900_000 {
			t.Fatal("what was not read was forgotten at once")
		}
		size = max(size, len(state.State))
	}
	if size > maxKept*5/4 {
		t.Errorf("the state grew to %d bytes", size)
	}
}

// A part with a long key still belongs to its item: it is not mentioned when
// that comes or goes.
func TestLongKeysKeepTheirParts(t *testing.T) {
	key := strings.Repeat("/long", 1000)
	other := Item{Type: "file", Key: "/etc/other"}
	c := func() *Collection {
		return &Collection{Items: []Item{other, {Type: "file", Key: key}, {Type: "variable", Key: key + " A", Parent: ref("file", key)}}}
	}
	base, _ := next(t, storage.SourceItems{}, &Collection{Items: []Item{other}})
	with, rows := next(t, base, c())
	if len(rows) != 1 || rows[0].Item != "file" {
		t.Errorf("came: %+v", rows)
	}
	more := c()
	more.Items = append(more.Items, Item{Type: "variable", Key: key + " B", Parent: ref("file", key)})
	if _, rows := next(t, with, more); len(rows) != 1 || rows[0].Item != "variable" {
		t.Errorf("a variable came: %+v", rows)
	}
	if _, rows := next(t, with, &Collection{Items: []Item{other}}); len(rows) != 1 || rows[0].Item != "file" {
		t.Errorf("went: %+v", rows)
	}
}

// What comes and goes is known for a time after it went, but not without end
// when each collection has others.
func TestItemsThatWentAreBounded(t *testing.T) {
	state, size := storage.SourceItems{}, 0
	for round := range 30 {
		c := &Collection{}
		for i := range 500 {
			c.Items = append(c.Items, Item{
				Type: "program", Key: fmt.Sprintf("%02d/%03d", round, i), Comes: true,
				Fields: []Field{{Name: "command", Value: strings.Repeat("x", 1000)}},
			})
		}
		state, _ = next(t, state, c)
		size = max(size, len(state.State))
	}
	if size > maxKept*5/4 {
		t.Errorf("the state grew to %d bytes", size)
	}
}

// A private value is cut between words, so that each is masked as a whole.
func TestPrivateTextIsCutBetweenWords(t *testing.T) {
	start := "run " + strings.Repeat("x", maxText-10)
	got := Key("k").values([]Field{{Name: "command", Value: start + " ghp_0123456789", Private: true}})["command"]
	if got.Text != start || got.Digest == "" {
		t.Errorf("kept ...%q", got.Text[len(got.Text)-20:])
	}
}
