package inventory

import (
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

type privateItem struct{ serial, line, key, none string }

func (p *privateItem) PrivateValues() []hostaudit.PrivateValue {
	return []hostaudit.PrivateValue{{Name: "serial", Value: &p.serial}, {Name: "command_line", Value: &p.line}, {Name: "wep_key", Value: &p.key}, {Name: "none", Value: &p.none}}
}

func TestRedactor_Private(t *testing.T) {
	masked := &storage.InventoryPolicy{Mode: storage.InventoryModeMasked}
	for name, c := range map[string]struct {
		pol    *storage.InventoryPolicy
		canSee bool
		want   []string
		masked int
	}{
		"may see":            {nil, true, []string{"S1", "ro password=x", "k", ""}, 0},
		"may not":            {nil, false, []string{Mask, Mask, Mask, ""}, 3},
		"masked, may see":    {masked, true, []string{"S1", "ro password=" + Mask, Mask, ""}, 2},
		"masked and may not": {masked, false, []string{Mask, Mask, Mask, ""}, 3},
	} {
		it := &privateItem{"S1", "ro password=x", "k", ""}
		r := NewRedactor(c.pol, c.canSee)
		r.Private(it)
		if got := []string{it.serial, it.line, it.key, it.none}; !slices.Equal(got, c.want) || r.Masked() != c.masked {
			t.Errorf("%s: %q, %d masked; want %q, %d", name, got, r.Masked(), c.want, c.masked)
		}
	}
}
