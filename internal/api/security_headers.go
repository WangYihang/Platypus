package api

import (
	"mime"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

// ContentSecurityPolicy is the policy of every response but the swagger UI.
// Only the server's own scripts run, so markup in a file name or a plugin's
// output cannot. The web UI needs:
//
//   - 'wasm-unsafe-eval': the player of recordings uses WebAssembly;
//   - style-src 'unsafe-inline': React, Radix and the editor set styles,
//     which cannot run script;
//   - blob: file previews and the worker of the PDF viewer;
//   - data: icons and fonts inlined by the bundler.
//
// connect-src 'self' covers the WebSockets.
const ContentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' 'wasm-unsafe-eval'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"font-src 'self' data:; " +
	"media-src 'self' blob:; " +
	"worker-src 'self' blob:; " +
	"connect-src 'self' data:; " + // PROTOTYPE (#645): IronRDP has its WebAssembly in a data: URL
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// swaggerContentSecurityPolicy loosens the policy for /swagger/: the
// generated swagger UI page starts itself with an inline script.
const swaggerContentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' 'unsafe-inline'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// SecurityHeaders sets the browser hardening headers on every
// response: the content security policy, no framing (CSP
// frame-ancestors and X-Frame-Options for older browsers), no MIME
// sniffing, and no Referer to other origins.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		csp := ContentSecurityPolicy
		if strings.HasPrefix(c.Request.URL.Path, "/swagger/") {
			csp = swaggerContentSecurityPolicy
		}
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		// A page elsewhere that opened this one cannot change its address.
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		c.Next()
	}
}

// fileAttachment is a Content-Disposition value that makes a browser save
// the response as a file named after p's last element, never render
// it, so a file read from a host cannot run as a page of the server.
func fileAttachment(p string) string {
	name := path.Base(strings.ReplaceAll(p, "\\", "/"))
	if name == "." || name == "/" || name == "" {
		name = "download"
	}
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return "attachment"
}
