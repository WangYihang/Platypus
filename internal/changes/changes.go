// Package changes finds what appeared, went or changed on a host between two
// collections of its inventory (#453). kinds.go says what the items of a
// kind are; the engine of internal/alerts calls Compare and stores the
// result.
package changes

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// maxRows is how many changes of one item type a collection may bring;
	// the rest is one row with their number.
	maxRows = 200
	// maxText is how much of a value is kept.
	maxText = 1024
	// version is part of the tag of a baseline: change it when an item
	// gets another key or other fields.
	version = 1
)

// Field is something about an item that is compared.
type Field struct {
	Name, Value string
	// Private: masked for whoever may not see values.
	Private bool
}

// Item is one thing of an inventory.
type Item struct {
	// Type and Key identify it on the host.
	Type, Key string
	// Group is set for a line of a file: one that went and one that came in
	// the same group are the same line, edited.
	Group string
	// Title must hold nothing private.
	Title, User string
	// Place is the path or name that the view of the kind finds it by.
	Place string
	// Source is what it was read from, as Unread has it.
	Source string
	// Severity is that of its worst flag, "" without one.
	Severity string
	// HostTime is when the host says it was changed, 0 if it does not.
	HostTime int64
	Fields   []Field
}

// Unread is what a collection could not read. What is missing from there
// may still exist.
type Unread struct {
	All     bool     `json:"all,omitempty"`
	Sources []string `json:"sources,omitempty"`
	Paths   []string `json:"paths,omitempty"`
}

func (u Unread) hides(source, place string) bool {
	return u.All || slices.Contains(u.Sources, source) || slices.ContainsFunc(u.Paths, func(p string) bool {
		return place == p || strings.HasPrefix(place, strings.TrimSuffix(p, "/")+"/")
	})
}

// Collection is what a host has now.
type Collection struct {
	Items  []Item
	Unread Unread
}

// value is a field in a baseline: its text, and the digest of one that is
// longer than maxText.
type value struct {
	Text    string `json:"t,omitempty"`
	Digest  string `json:"d,omitempty"`
	Private bool   `json:"p,omitempty"`
}

// known is an item in a baseline.
type known struct {
	Title  string           `json:"title"`
	User   string           `json:"user,omitempty"`
	Place  string           `json:"place,omitempty"`
	Source string           `json:"source,omitempty"`
	Group  string           `json:"group,omitempty"`
	Fields map[string]value `json:"fields"`
}

// baseline is what was known of a host after a collection.
type baseline struct {
	Unread Unread `json:"unread"`
	// Items are by type and key.
	Items map[string]map[string]known `json:"items"`
}

// Tag names the content of a baseline: when it is the same there is nothing
// to compare.
func (k Key) Tag(contentHash string) string {
	return fmt.Sprintf("%d:%s:%s", version, k.id(), contentHash)
}

// Compare returns the baseline that c makes, and what changed since old.
// There is no change without an old one that can be compared: one that is
// damaged is replaced, since failing would hold up the alerts of the source.
func Compare(key Key, old storage.SourceItems, c *Collection, tag string) (state []byte, rows []storage.InventoryChange, err error) {
	next := key.baseline(c)
	// This version made the old one, with the same key.
	var was baseline
	if strings.HasPrefix(old.Tag, key.Tag("")) && json.Unmarshal(old.State, &was) == nil {
		rows = limit(diff(&was, next, c, old.At))
	}
	state, err = json.Marshal(next)
	return state, rows, err
}

func (k Key) baseline(c *Collection) *baseline {
	next := &baseline{Unread: c.Unread, Items: map[string]map[string]known{}}
	for i := range c.Items {
		it := &c.Items[i]
		if next.Items[it.Type] == nil {
			next.Items[it.Type] = map[string]known{}
		}
		if _, twice := next.Items[it.Type][it.Key]; twice {
			continue
		}
		next.Items[it.Type][it.Key] = known{
			Title: it.Title, User: it.User, Place: it.Place, Source: it.Source, Group: it.Group, Fields: k.values(it.Fields),
		}
	}
	return next
}

func (k Key) values(fields []Field) map[string]value {
	out := map[string]value{}
	for _, f := range fields {
		v := value{Text: strings.ToValidUTF8(f.Value, "\uFFFD"), Private: f.Private}
		if len(v.Text) > maxText {
			v.Digest = k.Digest(v.Text)
			v.Text, _ = cutText(v.Text, maxText)
		}
		out[f.Name] = v
	}
	return out
}

// cutText cuts s to n bytes, between characters, and says whether it did.
func cutText(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

// diff compares was with next, to which it adds what may only not have been
// read. at is when was was collected.
func diff(was, next *baseline, c *Collection, at int64) []storage.InventoryChange {
	var out []storage.InventoryChange
	added := map[string][]*Item{} // by type and group
	seen := map[string]bool{}
	for i := range c.Items {
		it := &c.Items[i]
		id := it.Type + "\x00" + it.Key
		if seen[id] {
			continue
		}
		seen[id] = true
		if old, ok := was.Items[it.Type][it.Key]; ok {
			if row, changed := changedRow(it, old.Fields, next.Items[it.Type][it.Key].Fields, at); changed {
				out = append(out, row)
			}
			continue
		}
		group := it.Type + "\x00" + cmp.Or(it.Group, it.Key)
		added[group] = append(added[group], it)
	}
	gone := map[string][]string{} // keys, by type and group
	for typ, items := range was.Items {
		for key, old := range items {
			if _, ok := next.Items[typ][key]; ok {
				continue
			}
			if c.Unread.hides(old.Source, old.Place) {
				if next.Items[typ] == nil {
					next.Items[typ] = map[string]known{}
				}
				next.Items[typ][key] = old
				continue
			}
			group := typ + "\x00" + cmp.Or(old.Group, key)
			gone[group] = append(gone[group], key)
		}
	}
	for group, items := range added {
		if len(items) == 1 && len(gone[group]) == 1 && items[0].Group != "" {
			it := items[0]
			old := was.Items[it.Type][gone[group][0]]
			if row, changed := changedRow(it, old.Fields, next.Items[it.Type][it.Key].Fields, at); changed {
				out = append(out, row)
			}
			delete(gone, group)
			continue
		}
		for _, it := range items {
			row := rowOf(it, storage.ChangeAdded, at)
			if was.Unread.hides(it.Source, it.Place) {
				row.AfterAt = 0
			}
			row.Details = details(nil, next.Items[it.Type][it.Key].Fields)
			out = append(out, row)
		}
	}
	for group, keys := range gone {
		typ, _, _ := strings.Cut(group, "\x00")
		for _, key := range keys {
			old := was.Items[typ][key]
			out = append(out, storage.InventoryChange{
				Item: typ, Change: storage.ChangeRemoved, ItemKey: key, Title: old.Title, User: old.User, Place: old.Place,
				Severity: storage.SeverityInfo, AfterAt: at, Details: details(old.Fields, nil),
			})
		}
	}
	slices.SortFunc(out, func(a, b storage.InventoryChange) int {
		return cmp.Or(cmp.Compare(a.Item, b.Item), storage.CompareSeverity(b.Severity, a.Severity),
			cmp.Compare(a.Title, b.Title), cmp.Compare(a.Change, b.Change), cmp.Compare(a.ItemKey, b.ItemKey))
	})
	return out
}

func rowOf(it *Item, change string, at int64) storage.InventoryChange {
	return storage.InventoryChange{
		Item: it.Type, Change: change, ItemKey: it.Key, Title: it.Title, User: it.User, Place: it.Place,
		Severity: cmp.Or(it.Severity, storage.SeverityInfo), HostTime: it.HostTime, AfterAt: at,
	}
}

func changedRow(it *Item, before, after map[string]value, at int64) (storage.InventoryChange, bool) {
	row := rowOf(it, storage.ChangeChanged, at)
	row.Details = details(before, after)
	return row, len(row.Details) > 0
}

// details lists the fields that differ. One that only one of two items has
// was not known for the other, and is left out; without a second item every
// field that is not empty is listed.
func details(before, after map[string]value) []storage.ChangeDetail {
	var out []storage.ChangeDetail
	names := slices.Collect(maps.Keys(before))
	if before == nil {
		names = slices.Collect(maps.Keys(after))
	}
	slices.Sort(names)
	for _, name := range names {
		b, a := before[name], after[name]
		if _, ok := after[name]; !ok && after != nil || a.Text == b.Text && a.Digest == b.Digest {
			continue
		}
		out = append(out, storage.ChangeDetail{
			Field: name, Before: b.Text, After: a.Text, Private: a.Private || b.Private, Cut: a.Digest != "" || b.Digest != "",
		})
	}
	return out
}

// limit keeps maxRows rows of each item type, which are in order, and counts
// the others in one more.
func limit(rows []storage.InventoryChange) []storage.InventoryChange {
	var out []storage.InventoryChange
	for part := range chunkBy(rows, func(r storage.InventoryChange) string { return r.Item }) {
		if len(part) <= maxRows {
			out = append(out, part...)
			continue
		}
		out = append(out, part[:maxRows]...)
		counts := map[string]int{}
		for _, r := range part[maxRows:] {
			counts[r.Change]++
		}
		many := storage.InventoryChange{
			Item: part[0].Item, Change: storage.ChangeMany, Severity: storage.SeverityInfo, AfterAt: part[0].AfterAt,
			Title: fmt.Sprintf("%d more changes, not listed", len(part)-maxRows),
		}
		for _, change := range slices.Sorted(maps.Keys(counts)) {
			many.Details = append(many.Details, storage.ChangeDetail{Field: change, After: fmt.Sprint(counts[change])})
		}
		out = append(out, many)
	}
	return out
}

// chunkBy yields the runs of rows that have the same key.
func chunkBy(rows []storage.InventoryChange, key func(storage.InventoryChange) string) func(func([]storage.InventoryChange) bool) {
	return func(yield func([]storage.InventoryChange) bool) {
		for len(rows) > 0 {
			n := slices.IndexFunc(rows, func(r storage.InventoryChange) bool { return key(r) != key(rows[0]) })
			if n < 0 {
				n = len(rows)
			}
			if !yield(rows[:n]) {
				return
			}
			rows = rows[n:]
		}
	}
}
