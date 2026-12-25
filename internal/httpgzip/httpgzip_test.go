package httpgzip

import "testing"

func TestAccepted(t *testing.T) {
	for header, want := range map[string]bool{
		"":                        false,
		"gzip":                    true,
		"deflate, gzip;q=0.8":     true,
		"GZIP":                    true,
		"br, gzip;q=0":            false,
		"identity":                false,
		"x-gzip":                  false,
		"gzip ; q=0.000, deflate": false,
		"gzip;Q=0":                false,
		"gzip;q=0.":               false,
		"gzip;Q=0.5":              true,
	} {
		if got := Accepted(header); got != want {
			t.Errorf("Accepted(%q) = %v; want %v", header, got, want)
		}
	}
}
