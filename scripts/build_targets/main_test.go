package main

import (
	"slices"
	"testing"
)

func TestTargets(t *testing.T) {
	list, err := targets([]byte(`
env: [CGO_ENABLED=0]
builds:
  - main: ./server
    goos: [linux]
    goarch: [amd64]
  - main: ./agent
    goos: [linux, darwin]
    goarch: [amd64, "386", mips]
    gomips: [softfloat]
    ignore:
      - { goos: darwin, goarch: "386" }
      - { goos: darwin, goarch: mips }
`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range list {
		got = append(got, x.platform.String())
	}
	if want := []string{"linux/amd64", "linux/386", "linux/mips", "darwin/amd64"}; !slices.Equal(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	if want := []string{"./server", "./agent"}; !slices.Equal(list[0].mains, want) {
		t.Errorf("linux/amd64 has %v, want %v", list[0].mains, want)
	}
	if want := []string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=mips", "GOMIPS=softfloat", "GOMIPS64=softfloat"}; !slices.Equal(list[2].env, want) {
		t.Errorf("linux/mips is built with %v, want %v", list[2].env, want)
	}
}
