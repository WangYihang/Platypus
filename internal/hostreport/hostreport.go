// Package hostreport turns a host report (#471) into one HTML file that
// needs nothing else: no script, no font, no image. It prints well, so
// the browser's print dialog makes the PDF.
//
// Nearly all of its text comes from the host and is untrusted.
// html/template escapes it, showInvisible makes characters visible that
// would hide or reorder text, no link is made from it, and the file
// forbids scripts and requests by a Content-Security-Policy of its own.
package hostreport

import (
	"bytes"
	"crypto/sha256"
	_ "embed" // the template and its style
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/WangYihang/Platypus/internal/operations"
)

//go:embed report.css
var style string

//go:embed report.html
var page string

var tmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"time": formatTime, "age": age, "number": anyNumber, "plural": plural, "words": words,
	"micros":   func(us int64) int64 { return us / 1_000_000 },
	"millis":   func(ms int64) int64 { return ms / 1000 },
	"deref":    func(v *int64) int64 { return *v },
	"severity": severity, "state": state,
	"included": func(sec operations.ReportSection) bool { return sec.State == operations.ReportIncluded },
}).Parse(page))

// ContentSecurityPolicy allows the file its own style sheet and nothing
// else. It is in the file; a server sends it with the file too.
var ContentSecurityPolicy = contentSecurityPolicy()

func contentSecurityPolicy() string {
	sum := sha256.Sum256([]byte(style))
	return "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; base-uri 'none'; form-action 'none'"
}

type document struct {
	*operations.HostReport
	Style  template.CSS
	Policy string
}

// WriteHTML writes the report as an HTML file.
func WriteHTML(w io.Writer, r *operations.HostReport) error {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, document{
		HostReport: r, Style: template.CSS(style), Policy: ContentSecurityPolicy, //nolint:gosec // G203: our own style sheet
	}); err != nil {
		return fmt.Errorf("render host report: %w", err)
	}
	_, err := io.WriteString(w, showInvisible(buf.String()))
	return err
}

// showInvisible writes control and format characters, such as those that
// change the reading direction, as \u202e.
func showInvisible(s string) string {
	hidden := func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp))
	}
	if strings.IndexFunc(s, hidden) < 0 {
		return s
	}
	var out strings.Builder
	for _, r := range s {
		if hidden(r) {
			fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// Shown is how many rows a section in the report has, of how many when it
// is cut. Logins have no one list.
func (d document) Shown(section string) string {
	count, ok := map[string]func() string{
		"findings":    func() string { return shown(d.Findings.ReportList) },
		"alerts":      func() string { return shown(*d.Alerts) },
		"config":      func() string { return shown(*d.Config) },
		"ssh":         func() string { return shown(d.SSH.Keys) + " keys" },
		"autostart":   func() string { return shown(*d.Autostart) },
		"containers":  func() string { return shown(d.Containers.ReportList) },
		"environment": func() string { return shown(*d.Environment) },
		"history":     func() string { return shown(d.History.Users) + " users" },
		"processes":   func() string { return shown(*d.Processes) },
		"listeners":   func() string { return shown(d.Listeners.ReportList) },
		"services":    func() string { return shown(d.Services.ReportList) },
		"packages":    func() string { return shown(d.Packages.ReportList) },
	}[section]
	if !ok {
		return ""
	}
	return count()
}

func shown[T any](l operations.ReportList[T]) string {
	if l.Cut() {
		return number(len(l.Items)) + " of " + number(l.Total)
	}
	return number(len(l.Items))
}

func state(sec operations.ReportSection) string {
	switch sec.State {
	case operations.ReportNotCollected:
		return "No data."
	case operations.ReportNotPermitted:
		return "Not permitted: needs " + string(sec.Needs) + "."
	case operations.ReportLeftOut:
		return "Left out by the author."
	case operations.ReportFailed:
		return "Failed."
	}
	out := "Included"
	if sec.Old {
		out += ", old"
	}
	if sec.Incomplete {
		out += ", incomplete"
	}
	return out
}

func formatTime(unix int64) string {
	if unix == 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04")
}

// age is how long before now at was, in its largest unit.
func age(at, now int64) string {
	d := max(now-at, 0)
	switch {
	case d < 2*60:
		return "less than 2 minutes"
	case d < 2*3600:
		return strconv.FormatInt(d/60, 10) + " minutes"
	case d < 2*86400:
		return strconv.FormatInt(d/3600, 10) + " hours"
	}
	return number(d/86400) + " days"
}

// anyNumber is number for the template, which has both kinds.
func anyNumber(n any) string {
	if v, ok := n.(int64); ok {
		return number(v)
	}
	return number(n.(int))
}

func number[T int | int64](n T) string {
	s := strconv.FormatInt(int64(n), 10)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return number(n) + " " + many
}

// words turns an identifier into words.
func words(id string) string { return strings.ReplaceAll(id, "_", " ") }

// severity is the CSS class of a severity: only a known one, since it is
// from the agent.
func severity(s string) string {
	switch s {
	case "critical", "high", "medium", "low":
		return s
	}
	return "info"
}
