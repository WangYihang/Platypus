package inventory

import "github.com/WangYihang/Platypus/internal/hostaudit"

// Private masks the private values of an item in place: all of them for a
// caller who may not see values, else what a masked policy finds.
func (r *Redactor) Private(item hostaudit.Private) {
	for _, p := range item.PrivateValues() {
		*p.Value = r.Command(r.Value(p.Name, *p.Value))
	}
}
