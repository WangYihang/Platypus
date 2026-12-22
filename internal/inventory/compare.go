package inventory

import (
	"cmp"
	"slices"
	"strings"
)

// Comparing hosts (#473). A section (environment, packages, ...) of a
// host is a CompareSide: items by key. Compare lines the sides up in rows
// and says of each whether the hosts agree. What is not known about a
// host, and what is hidden from the caller, is never reported as a
// difference.

// CompareStatus is what a row says about the hosts that have data.
type CompareStatus string

// Statuses, in the order the rows come in.
const (
	// CompareDifferent: hosts have it with different values.
	CompareDifferent CompareStatus = "different"
	// CompareMissing: a host has it, and another is known not to.
	CompareMissing CompareStatus = "missing"
	// CompareHidden: a value is masked for the caller, so nothing is said
	// about the row, whatever the other hosts have.
	CompareHidden CompareStatus = "hidden"
	// CompareUnknown: what a host has is not known well enough.
	CompareUnknown CompareStatus = "unknown"
	// CompareSame: every host has it with the same value.
	CompareSame CompareStatus = "same"
)

// CompareStatuses lists every status.
var CompareStatuses = []CompareStatus{CompareDifferent, CompareMissing, CompareHidden, CompareUnknown, CompareSame}

func (s CompareStatus) rank() int { return slices.Index(CompareStatuses, s) }

// CompareKey is what a row is about. Rows of one status are ordered by its
// fields, as they stand here.
type CompareKey struct {
	Kind  string `json:"k,omitempty"`
	Group string `json:"g,omitempty"`
	// Order comes before Name, for names that are no words: a port, a
	// fact with its place in the list.
	Order int    `json:"o,omitempty"`
	Name  string `json:"n"`
}

// Compare orders keys.
func (k CompareKey) Compare(o CompareKey) int {
	return cmp.Or(strings.Compare(k.Kind, o.Kind), strings.Compare(k.Group, o.Group),
		cmp.Compare(k.Order, o.Order), strings.Compare(k.Name, o.Name))
}

// CompareState is whether a host has a row's item.
type CompareState string

// States of a cell.
const (
	ComparePresent CompareState = "present"
	CompareAbsent  CompareState = "absent"
	// CompareNotKnown: there is no data, or it does not cover the item.
	CompareNotKnown CompareState = "unknown"
)

// CompareCell is one host's side of a row.
type CompareCell struct {
	State CompareState
	// Values are distinct and sorted: several processes of one name can
	// have several.
	Values []string
	// Count is how many items the values are from.
	Count int
	// Masked: a value, or a part of one, is hidden from the caller.
	Masked bool
	// Uncertain: a value may be incomplete, or there may be more.
	Uncertain bool
}

// ComparePlace is where a row stands among the others: differences first.
type ComparePlace struct {
	Status CompareStatus `json:"s"`
	CompareKey
}

// Compare orders rows.
func (p ComparePlace) Compare(o ComparePlace) int {
	return cmp.Or(p.Status.rank()-o.Status.rank(), p.CompareKey.Compare(o.CompareKey))
}

// CompareSide is what one host has in a section.
type CompareSide struct {
	// Collected: there is data. A side without it does not count in a
	// row's status.
	Collected bool
	// Covers reports whether the data would have had the item, so that
	// its absence means something. nil: it always does.
	Covers func(CompareKey) bool
	// items are sorted by Seal. A list and no map of cells: a host can
	// have more than 100 000 variables, and few get into an answer.
	items []compareItem
}

type compareItem struct {
	key               CompareKey
	value             string
	masked, uncertain bool
}

func (i *compareItem) compare(o *compareItem) int {
	return cmp.Or(i.key.Compare(o.key), strings.Compare(i.value, o.value))
}

// Add records one value of an item. It must be redacted already; masked
// says whether something in it was, uncertain that it may be incomplete or
// that there may be more.
func (s *CompareSide) Add(k CompareKey, value string, masked, uncertain bool) {
	s.items = append(s.items, compareItem{k, value, masked, uncertain})
}

// Seal ends the adding. Hosts are much alike, so text that other, which is
// sealed, has too is kept only once.
func (s *CompareSide) Seal(other *CompareSide) {
	slices.SortFunc(s.items, func(a, b compareItem) int { return a.compare(&b) })
	if other == nil {
		return
	}
	at := 0
	for i := range s.items {
		it := &s.items[i]
		for at < len(other.items) && other.items[at].compare(it) < 0 {
			at++
		}
		if at < len(other.items) && other.items[at].compare(it) == 0 {
			it.key, it.value = other.items[at].key, other.items[at].value
		}
	}
}

// cell is the side's cell of k, whose items start at from if there are
// any. The values are put into buf.
func (s *CompareSide) cell(k CompareKey, from int32, buf []string) CompareCell {
	c := CompareCell{Values: buf[:0]}
	for i := int(from); i < len(s.items) && s.items[i].key == k; i++ {
		it := &s.items[i]
		if c.Count == 0 || c.Values[len(c.Values)-1] != it.value {
			c.Values = append(c.Values, it.value)
		}
		c.Count++
		c.Masked, c.Uncertain = c.Masked || it.masked, c.Uncertain || it.uncertain
	}
	switch {
	case c.Count > 0:
		c.State = ComparePresent
	case !s.Collected || (s.Covers != nil && !s.Covers(k)):
		c.State = CompareNotKnown
	default:
		c.State = CompareAbsent
	}
	return c
}

// CompareRow is one key over every host.
type CompareRow struct {
	ComparePlace
	// at is where each side's items of the key start.
	at []int32
}

// Compared is the outcome of Compare.
type Compared struct {
	Rows  []CompareRow
	sides []*CompareSide
}

// Cells are a row's cells, in the order of the sides.
func (c *Compared) Cells(r *CompareRow) []CompareCell {
	cells := make([]CompareCell, len(c.sides))
	for i, s := range c.sides {
		cells[i] = s.cell(r.CompareKey, r.at[i], nil)
	}
	return cells
}

// Compare lines up the items of sealed sides in rows, in their order.
func Compare(sides []*CompareSide) *Compared {
	out := &Compared{sides: sides}
	heads := make([]int32, len(sides))
	cells, bufs := make([]CompareCell, 0, len(sides)), make([][]string, len(sides))
	for k, more := leastKey(sides, heads); more; k, more = leastKey(sides, heads) {
		row := CompareRow{ComparePlace: ComparePlace{CompareKey: k}, at: slices.Clone(heads)}
		cells = cells[:0]
		for i, s := range sides {
			c := s.cell(k, heads[i], bufs[i])
			bufs[i] = c.Values
			heads[i] += int32(c.Count)
			if s.Collected {
				cells = append(cells, c)
			}
		}
		row.Status = compareStatus(cells)
		out.Rows = append(out.Rows, row)
	}
	// They are in the order of their keys already.
	slices.SortStableFunc(out.Rows, func(a, b CompareRow) int { return a.Status.rank() - b.Status.rank() })
	return out
}

// leastKey is the first key at or after the heads.
func leastKey(sides []*CompareSide, heads []int32) (least CompareKey, more bool) {
	for i, s := range sides {
		if int(heads[i]) == len(s.items) {
			continue
		}
		if k := s.items[heads[i]].key; !more || k.Compare(least) < 0 {
			least, more = k, true
		}
	}
	return least, more
}

// compareStatus is the status of a row by the cells of the hosts that
// have data. A masked value leaves it at hidden: any other answer could tell
// something about the value. An uncertain one never makes it different.
func compareStatus(cells []CompareCell) CompareStatus {
	masked, absent, notKnown := false, false, false
	for i := range cells {
		masked = masked || cells[i].Masked
		absent = absent || cells[i].State == CompareAbsent
		notKnown = notKnown || cells[i].State == CompareNotKnown
	}
	switch {
	case masked:
		return CompareHidden
	case !equalValues(cells, false):
		return CompareDifferent
	case absent:
		return CompareMissing
	case len(cells) < 2 || notKnown || !equalValues(cells, true):
		return CompareUnknown
	}
	return CompareSame
}

// equalValues reports whether the cells that are present have the same
// values; those of uncertain cells count only if asked for.
func equalValues(cells []CompareCell, uncertain bool) bool {
	var first *CompareCell
	for i := range cells {
		c := &cells[i]
		if c.State != ComparePresent || (c.Uncertain && !uncertain) {
			continue
		}
		if first == nil {
			first = c
		} else if !slices.Equal(first.Values, c.Values) {
			return false
		}
	}
	return true
}
