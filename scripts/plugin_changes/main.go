// plugin_changes compares the system plugins under
// examples/plugins/system/ with the signed ones embedded in the server
// and lists what the next signing would ship:
//
//	new              not embedded yet
//	new version      embedded in another version
//	NEEDS A VERSION  changed, but with the version that is embedded: a
//	                 host installs a plugin only when its version differs,
//	                 so those that have it would never get the change
//
// It fails only on the last. Run it with `task plugins:changes`;
// -permissions prints what each of them may read, write or run instead.
//
// The embedded wasm comes from another compiler and other paths, so its
// bytes say nothing. What counts is the source: that of the commit which
// last staged the wasm against the working tree. Where it differs, both are
// built here, at one path and without line numbers, and compared.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const (
	pluginsRoot = "examples/plugins/system"
	stagedRoot  = "internal/server/sysplugins/embedded/system-plugins"
)

type state int

const (
	unchanged state = iota
	added
	newVersion
	needsVersion
	noSource
)

// change is a system plugin and how its source differs from what is embedded.
type change struct {
	id    string
	state state
	why   string
	// old is nil for a new plugin, src for one without source.
	old, src *pluginbundle.Manifest
}

func main() {
	permissions := flag.Bool("permissions", false, "print the permissions of new and changed plugins as a table")
	flag.Parse()
	failed, err := run(os.Stdout, *permissions)
	if err != nil {
		fmt.Fprintln(os.Stderr, "plugin_changes:", err)
	}
	if err != nil || failed {
		os.Exit(1)
	}
}

// run reports whether a plugin needs a new version.
func run(w io.Writer, permissions bool) (bool, error) {
	s, err := newSources(buildWasm)
	if err != nil {
		return false, err
	}
	changes, err := compare(s)
	if err != nil {
		return false, err
	}
	if permissions {
		printPermissions(w, changes)
	} else {
		printChanges(w, changes)
	}
	return slices.ContainsFunc(changes, func(c change) bool { return c.state == needsVersion }), nil
}

// compare returns every plugin that has a source or is embedded, by id.
func compare(s *sources) ([]change, error) {
	files, err := filepath.Glob(filepath.Join(pluginsRoot, "*", "plugin.yaml"))
	if err != nil {
		return nil, err
	}
	staged, err := filepath.Glob(filepath.Join(stagedRoot, "*", "*", "plugin.yaml"))
	if err != nil {
		return nil, err
	}
	embedded := map[string]string{}
	for _, f := range staged {
		embedded[filepath.Base(filepath.Dir(filepath.Dir(f)))] = f
	}
	var out []change
	for _, f := range files {
		src, err := readManifest(f)
		if err != nil {
			return nil, err
		}
		c := change{id: src.ID, state: added, src: src}
		if old, ok := embedded[src.ID]; ok {
			delete(embedded, src.ID)
			if c, err = changeOf(s, filepath.Dir(f), src, old); err != nil {
				return nil, fmt.Errorf("%s: %w", src.ID, err)
			}
		}
		out = append(out, c)
	}
	for id, f := range embedded {
		old, err := readManifest(f)
		if err != nil {
			return nil, err
		}
		out = append(out, change{id: id, state: noSource, old: old})
	}
	slices.SortFunc(out, func(a, b change) int { return strings.Compare(a.id, b.id) })
	return out, nil
}

func changeOf(s *sources, dir string, src *pluginbundle.Manifest, stagedManifest string) (change, error) {
	old, err := readManifest(stagedManifest)
	if err != nil {
		return change{}, err
	}
	c := change{id: src.ID, old: old, src: src}
	if old.Version != src.Version {
		c.state = newVersion
		return c, nil
	}
	if !reflect.DeepEqual(old, src) {
		c.state, c.why = needsVersion, "plugin.yaml"
		return c, nil
	}
	c.why, err = s.changedCode(dir, filepath.Join(filepath.Dir(stagedManifest), old.Runtime.Entry))
	if c.why != "" {
		c.state = needsVersion
	}
	return c, err
}

// readManifest leaves the key id out: it is set when a plugin is signed.
func readManifest(file string) (*pluginbundle.Manifest, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if m.ID == "" || m.Version == "" || m.Runtime.Entry == "" {
		return nil, errors.New(file + ": id, version or runtime.entry is missing")
	}
	m.Signature.KeyID = ""
	return m, nil
}
