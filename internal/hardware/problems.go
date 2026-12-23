package hardware

import "github.com/WangYihang/Platypus/internal/storage"

// Problems returns what is wrong with each part, for items as Item or Restore
// returns them. digest hides a serial number.
func Problems(items []*storage.AuditItem, digest func(string) string) []*storage.Problem {
	var out []*storage.Problem
	seen := map[string]bool{}
	for _, it := range items {
		p := it.Item.(*Part)
		h := hits{}
		p.item().judge(h)
		item, name := p.identity(digest)
		for _, found := range ruleset.Problems(item, name, h) {
			// A disk with two paths is there twice.
			if !seen[found.Key()] {
				seen[found.Key()] = true
				out = append(out, found)
			}
		}
	}
	return out
}

// identity is what tells the part from the others and stays the same, such as
// "serial:" and a digest for a disk, and what people call it now, which is
// empty where a host has only one.
func (p *Part) identity(digest func(string) string) (item, name string) {
	switch {
	case p.Disk != nil:
		return p.Disk.Identity(digest), p.Disk.label()
	case p.Array != nil && p.Array.UUID != "":
		return "uuid:" + p.Array.UUID, p.Array.Array
	case p.Array != nil:
		return "name:" + p.Array.Array, p.Array.Array
	case p.Module != nil:
		return "module:" + p.Module.Module, p.Module.Module
	}
	return p.Type, ""
}
