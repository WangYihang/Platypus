package main

import (
	"fmt"
	"io"
	"slices"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/pluginindex"
	"github.com/WangYihang/Platypus/pkg/version"
)

// printChanges says what idx has that old does not, and the other way
// round. Texts by publishers are quoted, so that they cannot move the
// cursor or look like a line of this command.
func printChanges(w io.Writer, old, idx *pluginindex.Index, manifests map[string]*pluginbundle.Manifest) {
	before := byVersion(old)
	printWithdrawn(w, old, idx)
	for _, x := range idx.Withdrawn {
		delete(before, x.PluginID+" "+x.Version)
	}
	for _, e := range idx.Plugins {
		k := e.PluginID + " " + e.Version
		if was := before[k]; was != nil {
			printReplaced(w, was, &e)
		} else {
			printNew(w, &e, previous(old, &e), previous(idx, &e), manifests)
		}
		delete(before, k)
	}
	for _, e := range old.Plugins {
		if k := e.PluginID + " " + e.Version; before[k] != nil {
			fmt.Fprintf(w, "\nno longer listed, not withdrawn  %s\n", k)
		}
	}
	fmt.Fprintf(w, "\nplugin versions: %d (%d before), withdrawn: %d (%d before)\n", len(idx.Plugins), len(old.Plugins), len(idx.Withdrawn), len(old.Withdrawn))
}

func printWithdrawn(w io.Writer, old, idx *pluginindex.Index) {
	before := map[string]string{}
	for _, x := range old.Withdrawn {
		before[x.PluginID+" "+x.Version] = x.Reason
	}
	for _, x := range idx.Withdrawn {
		k := x.PluginID + " " + x.Version
		switch reason, was := before[k]; {
		case !was:
			fmt.Fprintf(w, "\nWITHDRAWN  %s: %q\n", k, x.Reason)
		case reason != x.Reason:
			fmt.Fprintf(w, "\nwithdrawn, other reason  %s: %q\n", k, x.Reason)
		}
	}
}

// printReplaced says what must not happen: a version that was signed
// before has other files or another key now.
func printReplaced(w io.Writer, was, e *pluginindex.Entry) {
	k := e.PluginID + " " + e.Version
	if was.WasmSHA256Hex != e.WasmSHA256Hex || was.ManifestSHA256Hex != e.ManifestSHA256Hex || was.SignatureSHA256Hex != e.SignatureSHA256Hex {
		fmt.Fprintf(w, "\nOTHER FILES UNDER THE SAME VERSION  %s\n", k)
	}
	if was.PublisherPubkeyB64 != e.PublisherPubkeyB64 {
		fmt.Fprintf(w, "\nOTHER KEY  %s: %s, was %s\n", k, e.PublisherKeyID, was.PublisherKeyID)
	}
}

func byVersion(idx *pluginindex.Index) map[string]*pluginindex.Entry {
	out := make(map[string]*pluginindex.Entry, len(idx.Plugins))
	for i := range idx.Plugins {
		out[idx.Plugins[i].PluginID+" "+idx.Plugins[i].Version] = &idx.Plugins[i]
	}
	return out
}

// previous is the newest version of e's plugin in idx that is older than e.
func previous(idx *pluginindex.Index, e *pluginindex.Entry) *pluginindex.Entry {
	var out *pluginindex.Entry
	for i := range idx.Plugins {
		p := &idx.Plugins[i]
		if p.PluginID == e.PluginID && version.Compare(p.Version, e.Version) < 0 && (out == nil || version.Compare(p.Version, out.Version) > 0) {
			out = p
		}
	}
	return out
}

// printNew describes a version that was not listed. signed is the version
// before it in the last index, older the one in this index, whose manifest
// is there to compare the permissions with.
func printNew(w io.Writer, e, signed, older *pluginindex.Entry, manifests map[string]*pluginbundle.Manifest) {
	what := "NEW PLUGIN"
	if signed != nil {
		what = "NEW VERSION"
	}
	fmt.Fprintf(w, "\n%s  %s %s\n", what, e.PluginID, e.Version)
	fmt.Fprintf(w, "  name        %q by %q\n  repository  %s\n  key         %s\n", e.Name, e.Author, e.Repository, e.PublisherKeyID)
	if signed != nil && signed.PublisherPubkeyB64 != e.PublisherPubkeyB64 {
		fmt.Fprintf(w, "  ANOTHER KEY THAN %s, which has %s\n", signed.Version, signed.PublisherKeyID)
	}
	m := manifests[e.PluginID+" "+e.Version]
	var before []pluginbundle.CapabilityScope
	if older != nil {
		fmt.Fprintf(w, "  permissions, compared with %s:\n", older.Version)
		before = manifests[older.PluginID+" "+older.Version].CapabilityScopes()
	} else {
		fmt.Fprintln(w, "  permissions:")
	}
	n := printScopes(w, "+", m.CapabilityScopes(), before) + printScopes(w, "-", before, m.CapabilityScopes())
	if n == 0 && older != nil {
		fmt.Fprintln(w, "    the same")
	} else if n == 0 {
		fmt.Fprintln(w, "    none")
	}
}

// printScopes prints what a allows and b does not, and says how many lines
// it printed.
func printScopes(w io.Writer, sign string, a, b []pluginbundle.CapabilityScope) int {
	d := pluginbundle.DiffScopes(b, a, nil)
	n := 0
	for _, s := range a {
		if s.Family == string(pluginbundle.CapLog) {
			continue
		}
		added := slices.Contains(d.AddedFamilies, s.Family)
		entries := d.Widened[s.Family]
		if added {
			entries = slices.Concat(s.Paths, s.Commands, s.Hosts)
		}
		if added && len(entries) == 0 {
			fmt.Fprintf(w, "    %s %s\n", sign, s.Family)
			n++
		}
		for _, x := range entries {
			fmt.Fprintf(w, "    %s %s %q\n", sign, s.Family, x)
			n++
		}
	}
	return n
}
