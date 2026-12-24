package hostreport

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/WangYihang/Platypus/internal/operations"
)

// showInvisible writes control and format characters, such as those that
// change the reading direction, as \u202e.
func showInvisible(s string) string {
	return escape(s, func(r rune) bool {
		return r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}

// escape writes the characters that hidden finds as \u202e.
func escape(s string, hidden func(rune) bool) string {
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

func (l Language) state(sec *operations.ReportSection) string {
	switch sec.State {
	case operations.ReportNotCollected:
		return l.t("No data.")
	case operations.ReportNotPermitted:
		return l.t("Not permitted: needs %s.", sec.Needs)
	case operations.ReportLeftOut:
		return l.t("Left out by the author.")
	case operations.ReportFailed:
		return l.t("Failed.")
	}
	out := l.t("Included")
	if sec.Old {
		out += l.t(", old")
	}
	if sec.Incomplete {
		out += l.t(", incomplete")
	}
	return out
}

func formatTime(unix int64) string {
	if unix == 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04")
}

func micros(us int64) string { return formatTime(us / 1_000_000) }

func millis(ms int64) string { return formatTime(ms / 1000) }

// age is how long before now at was, in its largest unit.
func (l Language) age(at, now int64) string {
	d := max(now-at, 0)
	switch {
	case d < 2*60:
		return l.t("less than 2 minutes")
	case d < 2*3600:
		return l.t("%d minutes", d/60)
	case d < 2*86400:
		return l.t("%d hours", d/3600)
	}
	return l.t("%s days", number(d/86400))
}

func number[T int | int64](n T) string {
	s := strconv.FormatInt(int64(n), 10)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// count is a number with its noun: oneOf is "%s image", manyOf "%s images".
func (l Language) count(n int, oneOf, manyOf string) string {
	if n == 1 {
		return l.t(oneOf, "1")
	}
	return l.t(manyOf, number(n))
}

func withLine(path string, at int64) string {
	if at == 0 {
		return path
	}
	return path + ":" + strconv.FormatInt(at, 10)
}
