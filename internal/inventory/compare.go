package inventory

import (
	"cmp"
	"maps"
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

// Statuses, the strongest first.
const (
	// CompareDifferent: hosts have it with different values.
	CompareDifferent CompareStatus = "different"
	// CompareMissing: a host has it, and another is known not to.
	CompareMissing CompareStatus = "missing"
	// CompareHidden: every host has it, and a value is masked for the
	// caller, so the values are not compared.
	CompareHidden CompareStatus = "hidden"
	// CompareUnknown: what a host has is not known well enough.
	CompareUnknown CompareStatus = "unknown"
	// CompareSame: every host has it with the same value.
	CompareSame CompareStatus = "same"
)

// CompareStatuses lists every status.
var CompareStatuses = []CompareStatus{CompareDifferent, CompareMissing, CompareHidden, CompareUnknown, CompareSame}

// CompareKey is what a row is about. Rows are ordered by its fields, as
// they stand here.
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

// CompareRow is one key over every host, in the order of the sides.
type CompareRow struct {
	CompareKey
	Status CompareStatus
	Cells  []CompareCell
}

// CompareSide is what one host has in a section.
type CompareSide struct {
	// Collected: there is data. A side without it does not count in a
	// row's status.
	Collected bool
	// Covers reports whether the data would have had the item, so that
	// its absence means something. nil: it always does.
	Covers func(CompareKey) bool
	items  map[CompareKey]*CompareCell
}

// Add records one value of an item. It must be redacted already, masked
// saying whether something in it was.
func (s *CompareSide) Add(k CompareKey, value string, masked bool) *CompareCell {
	if s.items == nil {
		s.items = map[CompareKey]*CompareCell{}
	}
	c := s.items[k]
	if c == nil {
		c = &CompareCell{State: ComparePresent}
		s.items[k] = c
	}
	c.Values = append(c.Values, value)
	c.Count++
	c.Masked = c.Masked || masked
	return c
}

func (s *CompareSide) cell(k CompareKey) CompareCell {
	switch c := s.items[k]; {
	case c != nil:
		return *c
	case !s.Collected || (s.Covers != nil && !s.Covers(k)):
		return CompareCell{State: CompareNotKnown}
	}
	return CompareCell{State: CompareAbsent}
}

// Compare lines up the sides' items in the order of their keys.
func Compare(sides []*CompareSide) []CompareRow {
	keys := map[CompareKey]struct{}{}
	for _, s := range sides {
		for k, c := range s.items {
			keys[k] = struct{}{}
			slices.Sort(c.Values)
			c.Values = slices.Compact(c.Values)
		}
	}
	rows := make([]CompareRow, 0, len(keys))
	for _, k := range slices.SortedFunc(maps.Keys(keys), CompareKey.Compare) {
		row := CompareRow{CompareKey: k, Cells: make([]CompareCell, len(sides))}
		var counted []CompareCell
		for i, s := range sides {
			row.Cells[i] = s.cell(k)
			if s.Collected {
				counted = append(counted, row.Cells[i])
			}
		}
		row.Status = compareStatus(counted)
		rows = append(rows, row)
	}
	return rows
}

// compareStatus is the status of a row by the cells of the hosts that
// have data.
func compareStatus(cells []CompareCell) CompareStatus {
	var absent, notKnown, masked, uncertain, equal = false, false, false, false, true
	var first, certain *CompareCell
	for i := range cells {
		c := &cells[i]
		switch c.State {
		case CompareAbsent:
			absent = true
			continue
		case CompareNotKnown:
			notKnown = true
			continue
		}
		masked, uncertain = masked || c.Masked, uncertain || c.Uncertain
		if first == nil {
			first = c
		}
		equal = equal && slices.Equal(first.Values, c.Values)
		if c.Masked || c.Uncertain {
			continue
		}
		if certain == nil {
			certain = c
		} else if !slices.Equal(certain.Values, c.Values) {
			return CompareDifferent
		}
	}
	switch {
	case absent:
		return CompareMissing
	case len(cells) < 2 || notKnown:
		return CompareUnknown
	case masked:
		return CompareHidden
	case uncertain && !equal:
		return CompareUnknown
	}
	return CompareSame
}
