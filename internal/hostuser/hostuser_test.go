package hostuser

import (
	"strings"
	"testing"
)

func TestValidName(t *testing.T) {
	for _, name := range []string{"deploy", "_apt", "www-data", "li@corp.example.com", `CORP\li`, "svc$", "李雷", "7zip", "a.b"} {
		if !ValidName(name) {
			t.Errorf("%q is refused", name)
		}
	}
	// getent takes a number, also one with a sign, for a uid.
	for _, name := range []string{"", "0", "1000", "+0", "-1", "-u", "+x", "a b", " root", "root ", "root\n", "a:b", "a/b", "a\x00", "\xff", "a,b", strings.Repeat("a", 257)} {
		if ValidName(name) {
			t.Errorf("%q is accepted", name)
		}
	}
}
