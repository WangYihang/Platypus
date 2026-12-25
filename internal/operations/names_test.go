package operations

import (
	"strings"
	"testing"
)

func TestNewUserName(t *testing.T) {
	if name, err := NewUserName("  李 雷\n"); name != "李 雷" || err != nil {
		t.Errorf("%q, %v", name, err)
	}
	for _, bad := range []string{"", " \n", "system", "System", "a\nb", "a\x1b[31mb", "a\u2028b", "root\u200b", "\u202eroot", "ro\u00a0ot", "\u3164", "root\u2800", "root\ufe0f", strings.Repeat("a", MaxName+1)} {
		if _, err := NewUserName(bad); err == nil {
			t.Errorf("%q is a name", bad)
		}
	}
}
