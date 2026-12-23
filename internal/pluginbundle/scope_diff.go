package pluginbundle

import (
	"slices"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// ScopeDiff is how a new manifest's capability scopes differ from the
// installed one's (#475), over the families either the operator
// granted or the new manifest requests.
type ScopeDiff struct {
	// AddedFamilies are families the new manifest requests that the
	// old one did not.
	AddedFamilies []string
	// Widened maps a family both manifests request to the entries
	// (paths, commands or hosts) only the new one declares.
	Widened map[string][]string
	// Narrowed maps a family both manifests request to the entries
	// only the old one declares.
	Narrowed map[string][]string
}

// Widens reports whether the new manifest asks for more than the old
// one: a family it did not request, or an entry it did not declare.
func (d ScopeDiff) Widens() bool { return len(d.AddedFamilies) > 0 || len(d.Widened) > 0 }

// DiffScopes compares the scopes of an installed manifest (old) with
// an upgrade's (newScopes). It is a plain string-set difference: any
// path, command or host the new manifest declares and the old one
// does not widens the scope, even one an old glob already covered.
// Only families in granted, or requested by the new manifest, are
// considered: a family the old manifest dropped and the operator never
// granted is no change worth reporting.
func DiffScopes(old, newScopes []CapabilityScope, granted []CapabilityID) ScopeDiff {
	d := ScopeDiff{Widened: map[string][]string{}, Narrowed: map[string][]string{}}
	oldBy := scopesByFamily(old)
	newBy := scopesByFamily(newScopes)
	consider := map[string]bool{}
	for _, g := range granted {
		consider[string(g)] = true
	}
	for f := range newBy {
		consider[f] = true
	}
	for _, f := range sortedKeys(consider) {
		o, inOld := oldBy[f]
		n, inNew := newBy[f]
		switch {
		case inNew && !inOld:
			d.AddedFamilies = append(d.AddedFamilies, f)
		case inNew && inOld:
			if added := setMinus(scopeEntries(n), scopeEntries(o)); len(added) > 0 {
				d.Widened[f] = added
			}
			if dropped := setMinus(scopeEntries(o), scopeEntries(n)); len(dropped) > 0 {
				d.Narrowed[f] = dropped
			}
		}
	}
	return d
}

func scopesByFamily(scopes []CapabilityScope) map[string]CapabilityScope {
	out := make(map[string]CapabilityScope, len(scopes))
	for _, s := range scopes {
		out[s.Family] = s
	}
	return out
}

// scopeEntries is every declared entry of s; a family declares only
// one kind, so the lists do not mix.
func scopeEntries(s CapabilityScope) []string {
	out := make([]string, 0, len(s.Paths)+len(s.Commands)+len(s.Hosts))
	out = append(out, s.Paths...)
	out = append(out, s.Commands...)
	return append(out, s.Hosts...)
}

// setMinus is the sorted distinct entries of a not in b.
func setMinus(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	slices.Sort(out)
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ScopesToProto renders scopes for PluginInfo.declared_scopes.
func ScopesToProto(scopes []CapabilityScope) []*v2pb.PluginCapabilityScope {
	out := make([]*v2pb.PluginCapabilityScope, 0, len(scopes))
	for _, s := range scopes {
		out = append(out, &v2pb.PluginCapabilityScope{
			Family: s.Family, Paths: s.Paths, Commands: s.Commands, Hosts: s.Hosts,
		})
	}
	return out
}

// ScopesFromProto reads PluginInfo.declared_scopes back.
func ScopesFromProto(scopes []*v2pb.PluginCapabilityScope) []CapabilityScope {
	out := make([]CapabilityScope, 0, len(scopes))
	for _, s := range scopes {
		out = append(out, CapabilityScope{
			Family: s.GetFamily(), Paths: s.GetPaths(), Commands: s.GetCommands(), Hosts: s.GetHosts(),
		})
	}
	return out
}
