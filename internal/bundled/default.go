//go:build !full

package bundled

import "io/fs"

// Full reports whether this is a "full" build.
const Full = false

func payload() fs.FS { return nil }
