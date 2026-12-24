package main

import "testing"

func TestIsLatest(t *testing.T) {
	tags := []string{"v2.9.0", "v2.10.0", "v3.0.0-rc.1", "v1.5.1", "nightly"}
	for version, want := range map[string]bool{
		"v2.10.1":     true,
		"v2.10.0":     true, // a second attempt
		"v3.0.0":      true,
		"v2.9.1":      false,
		"v3.0.0-rc.2": false,
	} {
		if got := isLatest(version, tags); got != want {
			t.Errorf("%s: %v", version, got)
		}
	}
	if !isLatest("v2.0.0", nil) {
		t.Error("the first release is not the latest")
	}
}
