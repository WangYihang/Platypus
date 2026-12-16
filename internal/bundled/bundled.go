// Package bundled exposes the files a "full" server build embeds: the
// signed agent release tree and the ip2region geo databases, so that
// build needs no network and no files next to it.
//
// Build it with `task build:full`, which stages the payload and links
// with -tags full. The default build embeds nothing and FS returns nil.
//
// Payload layout (internal/bundled/payload/, gitignored):
//
//	releases/manifest/<channel>.json(.sig)
//	releases/artifacts/<version>/<os>/<arch>/platypus-agent[.exe]
//	geo/ip2region_v4.xdb, geo/ip2region_v6.xdb
package bundled

import "io/fs"

// Sub returns the embedded subtree dir ("releases" or "geo"), or nil
// when this build embeds nothing there.
func Sub(dir string) fs.FS {
	root := payload()
	if root == nil {
		return nil
	}
	sub, err := fs.Sub(root, dir)
	if err != nil {
		return nil
	}
	if entries, err := fs.ReadDir(sub, "."); err != nil || len(entries) == 0 {
		return nil
	}
	return sub
}
