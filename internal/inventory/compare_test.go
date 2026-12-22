package inventory

import (
	"slices"
	"testing"
)

func TestCompareStatus(t *testing.T) {
	has := func(v ...string) CompareCell { return CompareCell{State: ComparePresent, Values: v} }
	masked := CompareCell{State: ComparePresent, Values: []string{Mask}, Masked: true}
	partial := func(v ...string) CompareCell { c := has(v...); c.Uncertain = true; return c }
	absent, unknown := CompareCell{State: CompareAbsent}, CompareCell{State: CompareNotKnown}
	for name, tc := range map[string]struct {
		cells []CompareCell
		want  CompareStatus
	}{
		"equal":                          {[]CompareCell{has("a"), has("a"), has("a")}, CompareSame},
		"one differs":                    {[]CompareCell{has("a"), has("a"), has("b")}, CompareDifferent},
		"sets differ":                    {[]CompareCell{has("a", "b"), has("a")}, CompareDifferent},
		"on one host only":               {[]CompareCell{has("a"), absent}, CompareMissing},
		"differs and missing":            {[]CompareCell{has("a"), absent, has("b")}, CompareDifferent},
		"both masked":                    {[]CompareCell{masked, masked}, CompareHidden},
		"masked on one host":             {[]CompareCell{has("a"), masked}, CompareHidden},
		"masked, the others differ":      {[]CompareCell{has("a"), masked, has("b")}, CompareHidden},
		"masked and missing":             {[]CompareCell{masked, absent}, CompareHidden},
		"masked and not known":           {[]CompareCell{masked, unknown}, CompareHidden},
		"not known on one host":          {[]CompareCell{has("a"), unknown}, CompareUnknown},
		"not known on one of three":      {[]CompareCell{has("a"), has("a"), unknown}, CompareUnknown},
		"incomplete, another value":      {[]CompareCell{has("a", "b"), partial("a")}, CompareUnknown},
		"incomplete, the same":           {[]CompareCell{has("a"), partial("a")}, CompareSame},
		"data of one host only":          {[]CompareCell{has("a")}, CompareUnknown},
		"incomplete, the others are not": {[]CompareCell{partial("a"), has("b"), has("c")}, CompareDifferent},
	} {
		if got := compareStatus(tc.cells); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
		slices.Reverse(tc.cells)
		if got := compareStatus(tc.cells); got != tc.want {
			t.Errorf("%s, reversed: %s, want %s", name, got, tc.want)
		}
	}
}

func TestCompareLinesUpHosts(t *testing.T) {
	port := func(n int, name string) CompareKey { return CompareKey{Order: n, Name: name} }
	a, b, none := &CompareSide{Collected: true}, &CompareSide{Collected: true}, &CompareSide{}
	a.Add(port(443, "443/tcp"), "::", false, false)
	a.Add(port(443, "443/tcp"), "0.0.0.0", false, false)
	a.Add(port(443, "443/tcp"), "::", false, false)
	b.Add(port(443, "443/tcp"), "0.0.0.0", false, false)
	b.Add(port(443, "443/tcp"), "::", false, false)
	a.Add(port(22, "22/tcp"), "::", false, false)
	b.Add(port(8080, "8080/tcp"), "::", false, false)
	b.Covers = func(k CompareKey) bool { return k.Order != 22 }
	a.Seal(nil)
	b.Seal(a)
	res := Compare([]*CompareSide{a, b, none})
	rows := res.Rows
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	for i, want := range []struct {
		name   string
		status CompareStatus
		b      CompareState
	}{{"8080/tcp", CompareMissing, ComparePresent}, {"22/tcp", CompareUnknown, CompareNotKnown}, {"443/tcp", CompareSame, ComparePresent}} {
		// The host without data is not known, and does not count.
		if r, cells := rows[i], res.Cells(&rows[i]); r.Name != want.name || r.Status != want.status || cells[1].State != want.b || cells[2].State != CompareNotKnown {
			t.Errorf("row %d = %+v, want %+v", i, r, want)
		}
	}
	if c := res.Cells(&rows[2])[0]; !slices.Equal(c.Values, []string{"0.0.0.0", "::"}) || c.Count != 3 {
		t.Errorf("cell = %+v", c)
	}
}
