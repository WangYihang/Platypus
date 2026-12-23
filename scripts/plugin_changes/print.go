package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

func short(id string) string { return strings.TrimPrefix(id, "com.platypus.") }

func printChanges(w io.Writer, changes []change) {
	count := map[state]int{}
	for _, c := range changes {
		count[c.state]++
		switch c.state {
		case added:
			fmt.Fprintf(w, "new              %s %s\n", short(c.id), c.src.Version)
		case newVersion:
			fmt.Fprintf(w, "new version      %s %s -> %s\n", short(c.id), c.old.Version, c.src.Version)
		case needsVersion:
			fmt.Fprintf(w, "NEEDS A VERSION  %s %s: changed %s\n", short(c.id), c.src.Version, c.why)
		case noSource:
			fmt.Fprintf(w, "no source        %s %s\n", short(c.id), c.old.Version)
		}
	}
	fmt.Fprintf(w, "%d new, %d with a new version, %d unchanged, %d need a new version\n",
		count[added], count[newVersion], count[unchanged], count[needsVersion])
}

// printPermissions writes a Markdown table of what the next signing allows
// that the embedded plugins may not do, and what goes away.
func printPermissions(w io.Writer, changes []change) {
	fmt.Fprintln(w, "| Plugin | Version | May now | No longer |\n|---|---|---|---|")
	for _, c := range changes {
		if c.src == nil || c.state == unchanged {
			continue
		}
		var old []pluginbundle.CapabilityScope
		version := "new, " + c.src.Version
		if c.old != nil {
			old, version = c.old.CapabilityScopes(), c.old.Version+" → "+c.src.Version
		}
		src := c.src.CapabilityScopes()
		fmt.Fprintf(w, "| %s | %s | %s | %s |\n", short(c.id), version, scopes(src, old), scopes(old, src))
	}
}

// scopes describes what a allows and b does not.
func scopes(a, b []pluginbundle.CapabilityScope) string {
	d := pluginbundle.DiffScopes(b, a, nil)
	var out []string
	for _, s := range a {
		entries := d.Widened[s.Family]
		for _, f := range d.AddedFamilies {
			if f == s.Family {
				entries = append(append(append(entries, s.Paths...), s.Commands...), s.Hosts...)
				if len(entries) == 0 {
					out = append(out, "**"+f+"**")
				}
			}
		}
		if len(entries) > 0 {
			out = append(out, "**"+s.Family+"** `"+strings.Join(entries, "` `")+"`")
		}
	}
	if len(out) == 0 {
		return "—"
	}
	return strings.ReplaceAll(strings.Join(out, "<br>"), "|", "\\|")
}
