package hardware

import "github.com/WangYihang/Platypus/internal/storage"

// ItemFinding is a finding about one part of a host. Its CheckID is the kind
// of the problem and its Evidence is about this part only.
type ItemFinding struct {
	storage.AuditFinding
	// Item tells the part from the others and stays the same: "name:md0" for
	// an array, "serial:" and a digest for a disk, "" for the host itself.
	Item string
	// Name is what people call it now, such as "sda WD20".
	Name string
}

// ItemFindings returns a finding for each part and rule that applies to it,
// for items as Item or Restore returns them. digest is that of changes.Key.
func ItemFindings(items []*storage.AuditItem, digest func(string) string) []ItemFinding {
	var out []ItemFinding
	type about struct{ check, item string }
	seen := map[about]bool{}
	for _, it := range items {
		p := it.Item.(*Part)
		h := hits{}
		p.item().judge(h)
		for _, f := range ruleset.Findings(h) {
			found := ItemFinding{AuditFinding: *f}
			found.Item, found.Name = p.identity(digest)
			// A disk with two paths is there twice.
			if key := (about{f.CheckID, found.Item}); !seen[key] {
				seen[key] = true
				out = append(out, found)
			}
		}
	}
	return out
}

// identity is ItemFinding.Item and Name.
func (p *Part) identity(digest func(string) string) (item, name string) {
	switch {
	case p.Disk != nil:
		return p.Disk.Identity(digest), p.Disk.label()
	case p.Array != nil && p.Array.UUID != "":
		return "uuid:" + p.Array.UUID, p.Array.Array
	case p.Array != nil:
		return "name:" + p.Array.Array, p.Array.Array
	case p.Module != nil:
		return "name:" + p.Module.Module, p.Module.Module
	}
	return "", ""
}
