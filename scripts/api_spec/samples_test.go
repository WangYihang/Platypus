package main

import (
	"maps"
	"testing"
)

func TestSamplesIn(t *testing.T) {
	got := samplesIn("func run() {\n\t// operation: one\n\tfor {\n\t\tstop()\n\t}\n\n\tleft out\n\n\t// operation: two\n\tb()\n}\n")
	if want := map[string]string{"one": "for {\n\tstop()\n}", "two": "b()\n}"}; !maps.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
