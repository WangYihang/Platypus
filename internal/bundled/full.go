//go:build full

package bundled

import (
	"embed"
	"io/fs"
)

//go:embed all:payload
var embedded embed.FS

// Full reports whether this is a "full" build.
const Full = true

func payload() fs.FS {
	sub, err := fs.Sub(embedded, "payload")
	if err != nil {
		return nil
	}
	return sub
}
