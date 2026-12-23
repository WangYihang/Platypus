// Package page serves the web UI in the desktop app's window.
package page

import (
	"io/fs"
	"net/http"
	"path"
)

// Fallback answers what is no file of assets. The address of a page is its
// path (/projects/default/hosts), so a reload asks for it: that is
// index.html. A file that is missing stays missing.
func Fallback(assets fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || path.Ext(r.URL.Path) != "" {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, assets, "index.html")
	})
}
