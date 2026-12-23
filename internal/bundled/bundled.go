// Package bundled has the files in a "full" build: the signed agent releases
// and the ip2region databases, so that the server needs no network. `task
// build:full` stages them and builds with -tags full; without the tag FS
// returns nil.
//
// internal/bundled/payload/, not committed:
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
