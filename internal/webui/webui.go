// Package webui serves the web UI embedded in the binary. `task build -- ts`
// puts it into dist/, which is not committed; without it a page (stub.html)
// says so, and the server still compiles.
//
//	GET /                     dist/index.html or stub.html (no-cache)
//	GET /favicon.ico          dist/favicon.ico
//	GET /assets/*filepath     dist/assets/... (immutable, 1y cache, gzip)
//	anything else             JSON 404 under /api/, /swagger/, etc.; else a
//	                          file of dist/, else index.html, so that links
//	                          into the UI survive a reload
package webui

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/httpgzip"
)

//go:embed all:dist
var distFS embed.FS

// stubHTML is the fallback served when dist/ holds only the .gitkeep
// marker — i.e. nobody ran `task build -- ts` before `go build`.
//
//go:embed stub.html
var stubHTML []byte

// apiPrefixes lists the path prefixes owned by the API/WebSocket layer.
// A NoRoute miss under any of these returns a JSON 404 so curl clients
// don't get an HTML body for a missing /api/v1/foo. Keep this list in
// sync with the route registrations in internal/server/engine.go.
var apiPrefixes = []string{
	"/api/",
	"/swagger/",
	"/v1/",          // manifests and agent binaries: an agent must never get a page
	"/.well-known/", // MCP clients look for JSON here
	"/notify",
	"/ws/",
	"/install/",
}

// unknownPathJSON is the answer for a path no API route has.
type unknownPathJSON struct {
	apierror.Body
	Path string `json:"path"`
}

// RegisterRoutes wires the embedded frontend onto engine. Must be
// called AFTER all API route registrations so explicit API paths win
// first-match and only true misses hit the SPA fallback.
func RegisterRoutes(engine *gin.Engine) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		// Build-time invariant: //go:embed all:dist guarantees the dist
		// directory exists (the .gitkeep marker is committed). A failure
		// here means the package was built in a way that broke the
		// embed (e.g. dist/ was deleted between codegen and `go build`).
		panic(err)
	}

	// vite emits content-hashed filenames under /assets/, so a long
	// immutable cache is safe — a new build produces new hashes and
	// the index.html (which references them, served with no-cache)
	// updates the manifest in lockstep.
	engine.Match([]string{http.MethodGet, http.MethodHead}, "/assets/*filepath", func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		serveFile(c, sub, "assets"+c.Param("filepath"))
	})

	engine.GET("/", spaIndex(sub))
	engine.GET("/favicon.ico", func(c *gin.Context) {
		serveFile(c, sub, "favicon.ico")
	})

	engine.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		for _, pre := range apiPrefixes {
			if strings.HasPrefix(p, pre) {
				apierror.WriteBody(c, unknownPathJSON{Body: apierror.New(apierror.CodeNotFound, "not found"), Path: p})
				return
			}
		}
		// Top-level real files first (manifest.webmanifest, robots.txt,
		// etc.) so PWA-style assets keep working; React Router deep
		// links fall through to index.html.
		clean := strings.TrimPrefix(path.Clean("/"+p), "/")
		if clean != "" && clean != "." {
			if data, err := fs.ReadFile(sub, clean); err == nil {
				ct := mime.TypeByExtension(path.Ext(clean))
				if ct == "" {
					ct = "application/octet-stream"
				}
				c.Data(http.StatusOK, ct, data)
				return
			}
		}
		spaIndex(sub)(c)
	})
}

func spaIndex(sub fs.FS) gin.HandlerFunc {
	// Resolve once at registration. The choice between real bundle and
	// stub is fixed by what go:embed captured at build time; no point
	// paying for the lookup on every request.
	body, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		body = stubHTML
	}
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", body)
	}
}

func serveFile(c *gin.Context, sub fs.FS, p string) {
	p = strings.TrimPrefix(p, "/")
	data, err := fs.ReadFile(sub, p)
	if err != nil {
		// A file of another version of the server, which may come back.
		c.Header("Cache-Control", "no-store")
		c.Status(http.StatusNotFound)
		return
	}
	ct := mime.TypeByExtension(path.Ext(p))
	if ct == "" {
		ct = "application/octet-stream"
	}
	if compressible[path.Ext(p)] {
		c.Header("Vary", "Accept-Encoding")
		if httpgzip.Accepted(c.GetHeader("Accept-Encoding")) {
			c.Header("Content-Encoding", "gzip")
			data = compressed(p, data)
		}
	}
	c.Data(http.StatusOK, ct, data)
}

// compressible are the files of the bundle that shrink. Fonts and images
// are compressed already.
var compressible = map[string]bool{".js": true, ".mjs": true, ".css": true, ".json": true, ".svg": true}

// gzipped holds a func() []byte per embedded file, which compresses it the
// first time someone asks for it: the files never change while the server
// runs, and together take a third of their size in memory.
var gzipped sync.Map

func compressed(p string, data []byte) []byte {
	once, _ := gzipped.LoadOrStore(p, sync.OnceValue(func() []byte {
		var buf bytes.Buffer
		// Only an unknown level or a failing writer is an error.
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		_, _ = zw.Write(data)
		_ = zw.Close()
		return buf.Bytes()
	}))
	return once.(func() []byte)()
}
