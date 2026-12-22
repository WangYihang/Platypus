//go:build windows

package plugin

import "testing"

func TestFromCodePage(t *testing.T) {
	for _, c := range []struct {
		page     uint32
		in, want string
	}{
		{936, "\xd6\xd0\xce\xc4.txt", "中文.txt"},
		{932, "\x93\xfa\x96\x7b\x8c\xea", "日本語"},
		{850, "Gr\x94\xe1e", "Größe"},
		{437, "\x81", "ü"},
	} {
		if got, ok := fromCodePage(c.page, []byte(c.in)); !ok || got != c.want {
			t.Errorf("code page %d: got %q, %v, want %q", c.page, got, ok, c.want)
		}
	}
	if _, ok := fromOEM([]byte("dir\x81")); !ok {
		t.Error("the system's code page does not decode")
	}
}
