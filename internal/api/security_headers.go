package api

import (
	"mime"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

// ContentSecurityPolicy is the policy of every response but the
// swagger UI. It allows only the server's own scripts, so markup that
// reaches the page (a file name, a host label, a plugin's output)
// cannot run script. The web UI needs:
//
//   - 'wasm-unsafe-eval': the asciinema player decodes terminal
//     output in WebAssembly;
//   - style-src 'unsafe-inline': React, Radix and the code editor set
//     inline styles; styles cannot run script;
//   - blob: images, media and workers: file previews and the PDF
//     viewer's worker;
//   - data: images and fonts: icons inlined by the bundler.
//
// connect-src 'self' covers the same-origin WebSocket endpoints.
const ContentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' 'wasm-unsafe-eval'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"font-src 'self' data:; " +
	"media-src 'self' blob:; " +
	"worker-src 'self' blob:; " +
	"connect-src 'self'; " +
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
