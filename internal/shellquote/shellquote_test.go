package shellquote

import (
	"os/exec"
	"strings"
	"testing"
)

var values = []struct{ value, sh, powerShell string }{
	{"", `''`, `''`},
	{"srv.example.com", `'srv.example.com'`, `'srv.example.com'`},
	{"a'; id; '", `'a'\''; id; '\'''`, `'a''; id; '''`},
	{"443\u2019; x; \u2018", "'443\u2019; x; \u2018'", "'443\u2019\u2019; x; \u2018\u2018'"},
	{"\u201a\u201b\u201c", "'\u201a\u201b\u201c'", "'\u201a\u201a\u201b\u201b\u201c'"},
	{"$(id) `id` \"%PATH%\" \\\n&|", "'$(id) `id` \"%PATH%\" \\\n&|'", "'$(id) `id` \"%PATH%\" \\\n&|'"},
}

func TestQuotes(t *testing.T) {
	for _, v := range values {
		if got := Sh(v.value); got != v.sh {
			t.Errorf("Sh(%q) = %q, want %q", v.value, got, v.sh)
		}
		if got := PowerShell(v.value); got != v.powerShell {
			t.Errorf("PowerShell(%q) = %q, want %q", v.value, got, v.powerShell)
		}
	}
}

// The shells themselves read each value back as it was.
func TestShellsReadTheValues(t *testing.T) {
	var sh, ps strings.Builder
	want := ""
	for _, v := range values {
		sh.WriteString("printf '%s|' " + Sh(v.value) + "\n")
		ps.WriteString("[Console]::Write(" + PowerShell(v.value) + " + '|')\n")
		want += v.value + "|"
	}
	for _, c := range [][]string{
		{"sh", "-c", sh.String()},
		{"pwsh", "-NoProfile", "-NonInteractive", "-Command", ps.String()},
	} {
		t.Run(c[0], func(t *testing.T) {
			if _, err := exec.LookPath(c[0]); err != nil {
				t.Skip(err)
			}
			got, err := exec.Command(c[0], c[1:]...).Output() //nolint:gosec // G204: the scripts above
			if err != nil || string(got) != want {
				t.Fatalf("got %q, %v, want %q", got, err, want)
			}
		})
	}
}

func TestLine(t *testing.T) {
	if got, want := Line([]string{"sh", "-c", "a | b", "", "--x=/y"}), "sh -c 'a | b' '' --x=/y"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
