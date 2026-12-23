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
    targets: &programs [linux_amd64]
  - main: ./cli
    targets: *programs
  - main: ./agent
    targets: [linux_amd64, linux_arm, darwin_amd64]
`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range list {
		got = append(got, x.platform)
	}
	if want := []string{"linux/amd64", "linux/arm", "darwin/amd64"}; !slices.Equal(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	if want := []string{"./server", "./cli", "./agent"}; !slices.Equal(list[0].mains, want) {
		t.Errorf("linux/amd64 has %v, want %v", list[0].mains, want)
	}
	if want := []string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=arm", "GOARM=6"}; !slices.Equal(list[1].env, want) {
		t.Errorf("linux/arm is built with %v, want %v", list[1].env, want)
	}
}
