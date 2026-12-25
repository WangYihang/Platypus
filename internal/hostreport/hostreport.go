// Package hostreport turns a host report into a PDF, or into one HTML file
// without scripts, fonts or images.
//
// Nearly all of its text comes from the host and is untrusted. html/template
// escapes it, a PDF has it as glyphs only, characters that would hide or
// reorder text are shown, no link is made from it, and a
// Content-Security-Policy in the HTML file forbids scripts and requests.
package hostreport

import (
	"bytes"
	"crypto/sha256"
	_ "embed" // the template and its style
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pdfbook"
)

//go:embed report.css
var stylesheet string

//go:embed report.html
var page string

var tmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"isCode": func(s style) bool { return strings.HasPrefix(string(s), string(code)) },
}).Parse(page))

// ContentSecurityPolicy allows the file its own style sheet and nothing
// else. It is in the file; a server sends it with the file too.
var ContentSecurityPolicy = contentSecurityPolicy()

func contentSecurityPolicy() string {
	sum := sha256.Sum256([]byte(stylesheet))
	return "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; base-uri 'none'; form-action 'none'"
}

type htmlPage struct {
	*document
	Style  template.CSS
	Policy string
}

// WriteHTML writes the report as an HTML file.
func WriteHTML(w io.Writer, r *operations.HostReport, l Language) error {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, htmlPage{
		document: newDocument(r, l), Style: template.CSS(stylesheet), Policy: ContentSecurityPolicy, //nolint:gosec // G203: our own style sheet
	}); err != nil {
		return fmt.Errorf("render host report: %w", err)
	}
	_, err := io.WriteString(w, showInvisible(buf.String()))
	return err
}

// WritePDF writes the report as a PDF for A4 paper.
func WritePDF(w io.Writer, r *operations.HostReport, l Language) error {
	_, err := pdfbook.Write(w, newBook(r, l))
	return err
}
