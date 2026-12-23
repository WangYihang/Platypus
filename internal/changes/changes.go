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
	// maxText is how much of a value, a title or a name is kept.
	maxText = 1024
	// maxPlace is how much of a path is kept: the longest that Linux opens.
	maxPlace = 4096
	// maxKey is the longest key that is kept as it is.
	maxKey = 256
	// maxKept bounds the texts of the items that a baseline keeps although
	// they were not collected again. Each collection could add others.
	maxKept = 8 << 20
	// maxItems is how many items of a host are compared.
	maxItems = 50_000
	// An item that Comes is gone after misses collections without it. Until
	// it was not seen for forget seconds it is not new when it is back, and
	// until it was back for as long it is not gone again: it comes and goes.
	misses = 2
	forget = 30 * 24 * 3600
	// version is part of the tag of a baseline: change it when an item
	// gets another key or other fields.
	version = 1
)

// Field is something about an item that is compared.
type Field struct {
	Name, Value string
	// Private: masked for whoever may not see values.
	Private bool
	// Secret: only a digest of it is kept, and a row says no more than that
	// it changed.
	Secret bool
	// Info is shown with an item that came or went and not compared.
	Info bool
}

// Item is one thing of an inventory.
type Item struct {
	// Type and Key identify it on the host.
	Type, Key string
	// Group is set for a line of a file: one that went and one that came in
	// the same group are the same line, edited.
	Group string
	// Parent is the ref of the item this one is part of, "" for none: when
	// that comes or goes, this one is not mentioned.
	Parent string
	// Comes: it comes and goes by itself, as a program does.
	Comes bool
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

// Collection is what a host has now. When a collection does not know a
// field, its item has none of that name.
type Collection struct {
	Items  []Item
	Unread Unread
	// Full: the host has more than maxItems, and Items ends with items that
	// have a Parent.
	Full bool
}

// ref names an item of any type.
func ref(typ, key string) string { return typ + "|" + key }

// value is a field in a baseline: its text, and the digest of one that is
// longer than maxText. A secret has only the digest.
type value struct {
	Text    string `json:"t,omitempty"`
	Digest  string `json:"d,omitempty"`
	Private bool   `json:"p,omitempty"`
	Secret  bool   `json:"s,omitempty"`
	Info    bool   `json:"i,omitempty"`
}

// equal compares the whole values.
func (v value) equal(other value) bool {
	return v.Digest == other.Digest && (v.Digest != "" || v.Text == other.Text)
}

// known is an item in a baseline.
type known struct {
	Title  string           `json:"title"`
	User   string           `json:"user,omitempty"`
	Place  string           `json:"place,omitempty"`
	Source string           `json:"source,omitempty"`
	Group  string           `json:"group,omitempty"`
	Parent string           `json:"parent,omitempty"`
	Fields map[string]value `json:"fields,omitempty"`
	// Of an item that Comes: how many collections it is missing from, and
	// when it was last seen before those.
	Comes  bool  `json:"comes,omitempty"`
	Missed int   `json:"missed,omitempty"`
	SeenAt int64 `json:"seen_at,omitempty"`
	// Back is when it was there again after it was called gone.
	Back int64 `json:"back,omitempty"`
}

func (i known) size(key string) int {
	n := len(key) + len(i.Title) + len(i.User) + len(i.Place) + len(i.Source) + len(i.Group) + len(i.Parent)
	for name, v := range i.Fields {
		n += len(name) + len(v.Text) + len(v.Digest)
	}
	return n
}

// baseline is what was known of a host after a collection.
type baseline struct {
	Unread Unread `json:"unread"`
	Full   bool   `json:"full,omitempty"`
	// Items are by type and key.
	Items map[string]map[string]known `json:"items"`
}

// Stamp is what a collection was made of.
type Stamp struct {
	// Collector is the version of the plugin that made it: another one may
	// report more, so its first collection is not compared.
	Collector string
	Hash      string
	At        int64
}

// comparable is the start of the tags of baselines that can be compared.
func (s Stamp) comparable(k Key) string {
	return fmt.Sprintf("%d:%s:%s:", version, k.id(), s.Collector)
}

// waits marks the tag of a baseline that has to be compared with a
// collection of the same content too, since it counts what is missing.
const waits = "+waits"

// Same says that old is the baseline of the collection, so that there is
// nothing to compare.
func (s Stamp) Same(k Key, old storage.SourceItems) bool {
	tag := strings.TrimSuffix(old.Tag, storage.ItemsFull)
	if s.At == old.At {
		tag = strings.TrimSuffix(tag, waits)
	}
	return tag == s.comparable(k)+s.Hash
}

// Compare returns the baseline that c makes, and what changed since old.
// There is no change without an old one that can be compared: one that is
// damaged is replaced, since failing would hold up the alerts of the source.
func Compare(key Key, old storage.SourceItems, c *Collection, now Stamp) (*storage.SourceItems, []storage.InventoryChange, error) {
	for i := range c.Items {
		key.bound(&c.Items[i])
	}
	for i, s := range c.Unread.Sources {
		c.Unread.Sources[i], _ = cutText(s, maxText) // as bound does
	}
	next := key.baseline(c)
	out := &storage.SourceItems{Tag: now.comparable(key) + now.Hash, At: now.At}
	var rows []storage.InventoryChange
	var was baseline
	if strings.HasPrefix(old.Tag, now.comparable(key)) && json.Unmarshal(old.State, &was) == nil {
		d := newDiffer(&was, next, old.At, now.At)
		rows = limit(d.diff(c))
		if d.waiting {
			out.Tag += waits
		}
	}
	if c.Full {
		out.Tag += storage.ItemsFull
	}
	var err error
	out.State, err = json.Marshal(next)
	return out, rows, err
}

// bound cuts what identifies and names an item: it comes from the host, and is
// in each of its changes.
func (k Key) bound(it *Item) {
	it.Key, it.Group = k.short(it.Key), k.short(it.Group)
	if typ, key, ok := strings.Cut(it.Parent, "|"); ok {
		it.Parent = ref(typ, k.short(key))
	}
	it.Title, _ = cutText(it.Title, maxText)
	it.User, _ = cutText(it.User, maxText)
	it.Source, _ = cutText(it.Source, maxText)
	it.Place, _ = cutText(it.Place, maxPlace)
}

// short is a key, or the digest of one that is too long to keep.
func (k Key) short(key string) string {
	if len(key) <= maxKey {
		return key
	}
	return "digest:" + k.Digest(key)
}

func (k Key) baseline(c *Collection) *baseline {
	next := &baseline{Unread: c.Unread, Full: c.Full, Items: map[string]map[string]known{}}
	for i := range c.Items {
		it := &c.Items[i]
		if _, twice := next.Items[it.Type][it.Key]; twice {
			continue
		}
		next.put(it.Type, it.Key, known{
			Title: it.Title, User: it.User, Place: it.Place, Source: it.Source, Group: it.Group, Parent: it.Parent, Comes: it.Comes,
			Fields: k.values(it.Fields),
		})
	}
	return next
}

func (k Key) values(fields []Field) map[string]value {
	out := map[string]value{}
	for _, f := range fields {
		v := value{Text: strings.ToValidUTF8(f.Value, "\uFFFD"), Private: f.Private, Secret: f.Secret, Info: f.Info}
		switch {
		case f.Secret:
			v.Digest, v.Text = k.Digest(f.Value), ""
		case len(v.Text) > maxText:
			v.Digest = k.Digest(v.Text)
			v.Text, _ = cutText(v.Text, maxText)
			// Whoever may see only a part of it gets it masked by its words: the
			// start of one may not be known for what it is.
			if i := strings.LastIndexAny(v.Text, " \t\n"); f.Private && i > 0 {
				v.Text = v.Text[:i]
			}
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

// differ finds what changed from was to next.
type differ struct {
	was, next *baseline
	// at is when was was collected, now when next was.
	at, now int64
	rows    []storage.InventoryChange
	// What is only in one of the two, by group.
	added map[group][]*Item
	gone  map[group][]string // keys
	// here are the refs of what was collected now.
	here map[string]bool
	// waiting: something is missing that is not yet called gone.
	waiting bool
	// kept is the size of the items kept although they were not collected.
	kept int
}

// group is what an item without a key that lasts may be the edited form of
// another in; of every other item it is the key.
type group struct{ typ, name string }

func newDiffer(was, next *baseline, at, now int64) *differ {
	return &differ{was: was, next: next, at: at, now: now, added: map[group][]*Item{}, gone: map[group][]string{}, here: map[string]bool{}}
}

// diff compares was with next, to which it adds what may still exist.
func (d *differ) diff(c *Collection) []storage.InventoryChange {
	d.match(c.Items)
	// What an item is part of comes first, as that decides about the item.
	for _, parts := range []bool{false, true} {
		for _, typ := range slices.Sorted(maps.Keys(d.was.Items)) {
			items := d.was.Items[typ]
			for _, key := range slices.Sorted(maps.Keys(items)) {
				if old := items[key]; (old.Parent != "") == parts && !d.here[ref(typ, key)] {
					d.missing(typ, key, old, c.Unread)
				}
			}
		}
	}
	for g, items := range d.added {
		d.add(g, items)
	}
	for g, keys := range d.gone {
		d.remove(g.typ, keys)
	}
	slices.SortFunc(d.rows, func(a, b storage.InventoryChange) int {
		return cmp.Or(cmp.Compare(a.Item, b.Item), storage.CompareSeverity(b.Severity, a.Severity),
			cmp.Compare(a.Title, b.Title), cmp.Compare(a.Change, b.Change), cmp.Compare(a.ItemKey, b.ItemKey))
	})
	return d.rows
}

// match compares the items that were there before and finds the new ones.
func (d *differ) match(items []Item) {
	for i := range items {
		it := &items[i]
		if d.here[ref(it.Type, it.Key)] {
			continue
		}
		d.here[ref(it.Type, it.Key)] = true
		if old, ok := d.was.Items[it.Type][it.Key]; ok && !d.forgotten(old) {
			d.compare(it, old)
			continue
		}
		g := group{it.Type, cmp.Or(it.Group, it.Key)}
		d.added[g] = append(d.added[g], it)
	}
}

// forgotten: it was not seen for so long that it is new.
func (d *differ) forgotten(old known) bool { return old.Missed > 0 && d.now-old.SeenAt > forget }

// missing decides about an item that was not collected now: it is gone, or
// kept because it may still exist. Over maxKept it is forgotten without a
// change: one that is seen again may then be older.
func (d *differ) missing(typ, key string, old known, unread Unread) {
	switch {
	case d.forgotten(old), d.unknownPart(old):
		return
	case unread.hides(old.Source, old.Place), old.Parent != "" && !d.here[old.Parent]:
	case old.Comes:
		if old.Missed == 0 {
			old.SeenAt = d.at
		}
		if old.Missed++; old.Missed == misses && !d.restless(old) {
			d.removed(typ, key, old, old.SeenAt)
		}
	default:
		g := group{typ, cmp.Or(old.Group, key)}
		d.gone[g] = append(d.gone[g], key)
		return
	}
	if d.kept += old.size(key); d.kept <= maxKept && d.next.size() < maxItems {
		d.waiting = d.waiting || old.Missed > 0 && old.Missed < misses
		d.next.put(typ, key, old)
	}
}

// unknownPart: old is a part of what is gone, or may be one that did not
// fit.
func (d *differ) unknownPart(old known) bool {
	return old.Parent != "" && (d.next.Full || d.next.get(old.Parent).away())
}

// restless: old came back too lately to be called gone again.
func (d *differ) restless(old known) bool { return old.Back > 0 && old.SeenAt-old.Back < forget }

// away: it is not there, or was called gone.
func (k *known) away() bool { return k == nil || k.Missed >= misses }

func (d *differ) add(g group, items []*Item) {
	// One new and one gone in a place is one that was edited.
	if gone := d.gone[g]; len(items) == 1 && len(gone) == 1 && items[0].Group != "" {
		d.compare(items[0], d.was.Items[g.typ][gone[0]])
		delete(d.gone, g)
		return
	}
	for _, it := range items {
		// One of the parts that did not fit before may be old.
		if it.Parent != "" && (d.was.Full || d.was.get(it.Parent).away()) {
			continue
		}
		row := rowOf(it, storage.ChangeAdded, d.at)
		if d.was.Unread.hides(it.Source, it.Place) {
			row.AfterAt = 0
		}
		row.Details = details(nil, d.next.Items[it.Type][it.Key].Fields)
		d.rows = append(d.rows, row)
	}
}

func (d *differ) remove(typ string, keys []string) {
	for _, key := range keys {
		d.removed(typ, key, d.was.Items[typ][key], d.at)
	}
}

// removed adds the row of an item that was there at.
func (d *differ) removed(typ, key string, old known, at int64) {
	d.rows = append(d.rows, storage.InventoryChange{
		Item: typ, Change: storage.ChangeRemoved, ItemKey: key, Title: old.Title, User: old.User, Place: old.Place,
		Severity: storage.SeverityInfo, AfterAt: at, Details: details(old.Fields, nil),
	})
}

// compare adds a row when a field of it differs from old. A field that is
// not known now stays as it was known.
func (d *differ) compare(it *Item, old known) {
	next := d.next.Items[it.Type][it.Key]
	row, fields := rowOf(it, storage.ChangeChanged, d.at), next.Fields
	if row.Details = details(old.Fields, fields); len(row.Details) > 0 {
		d.rows = append(d.rows, row)
	}
	for name, v := range old.Fields {
		if _, ok := fields[name]; !ok {
			fields[name] = v
		}
	}
	if next.Back = old.Back; old.Missed >= misses {
		next.Back = d.now
	}
	d.next.put(it.Type, it.Key, next)
}

func (b *baseline) get(ref string) *known {
	typ, key, _ := strings.Cut(ref, "|")
	if k, ok := b.Items[typ][key]; ok {
		return &k
	}
	return nil
}

func (b *baseline) size() int {
	n := 0
	for _, items := range b.Items {
		n += len(items)
	}
	return n
}

func (b *baseline) put(typ, key string, k known) {
	if b.Items[typ] == nil {
		b.Items[typ] = map[string]known{}
	}
	b.Items[typ][key] = k
}

func rowOf(it *Item, change string, at int64) storage.InventoryChange {
	return storage.InventoryChange{
		Item: it.Type, Change: change, ItemKey: it.Key, Title: it.Title, User: it.User, Place: it.Place,
		Severity: cmp.Or(it.Severity, storage.SeverityInfo), HostTime: it.HostTime, AfterAt: at,
	}
}

// details lists the fields that differ. One that only one of two items has
// was not known for the other, and is left out; without a second item every
// field that is not empty is listed. Of a secret there is only to say that
// it changed.
func details(before, after map[string]value) []storage.ChangeDetail {
	var out []storage.ChangeDetail
	names := slices.Collect(maps.Keys(before))
	if before == nil {
		names = slices.Collect(maps.Keys(after))
	}
	slices.Sort(names)
	for _, name := range names {
		b, a := before[name], after[name]
		_, known := after[name]
		both := before != nil && after != nil
		secret := a.Secret || b.Secret
		if both && (!known || a.Info) || !both && secret || a.equal(b) {
			continue
		}
		out = append(out, storage.ChangeDetail{
			Field: name, Before: b.Text, After: a.Text, Private: a.Private || b.Private,
			Cut: !secret && (a.Digest != "" || b.Digest != ""), Omitted: secret,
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
