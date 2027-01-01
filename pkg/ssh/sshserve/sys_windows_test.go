package sshserve

import "testing"

func TestNoFailureLooksLikeSuccess(t *testing.T) {
	for code, want := range map[int]int{0: 0, 7: 7, 300: 300, 256: 255, 512: 255} {
		if got := howEnded(nil, code).Code; got != want {
			t.Errorf("a program that ended with %d gives %d, not %d", code, got, want)
		}
	}
}
