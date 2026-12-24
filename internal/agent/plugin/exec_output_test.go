package plugin

import "testing"

func TestHead(t *testing.T) {
	h := &Head{Limit: 4}
	for _, part := range []string{"ab", "cd"} {
		if n, err := h.Write([]byte(part)); n != 2 || err != nil {
			t.Errorf("%d, %v", n, err)
		}
	}
	if h.Truncated || string(h.Text()) != "abcd" {
		t.Errorf("all of it: %+v", h)
	}
	if n, err := h.Write([]byte("ef")); n != 2 || err != nil || !h.Truncated || string(h.Text()) != "abcd" {
		t.Errorf("more: %d, %v, %+v", n, err, h)
	}
}
