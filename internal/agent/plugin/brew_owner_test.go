package plugin

import (
	"reflect"
	"strings"
	"testing"
)

// brewDrop's decision matrix, with the owner lookup replaced: a root agent runs
// brew as its non-root owner, refuses a system-account or unknown owner, and
// otherwise runs brew as the agent. No Mac and no real brew are involved.
func TestBrewDrop(t *testing.T) {
	const brew = "/opt/homebrew/bin/brew"
	// owners: a path -> uid table; lookups: a uid -> ownerRun table.
	mk := func(owners map[string]uint32, users map[uint32]ownerRun) (
		func(string) (uint32, bool), func(uint32) (ownerRun, bool)) {
		ownerUID := func(p string) (uint32, bool) { u, ok := owners[p]; return u, ok }
		lookup := func(u uint32) (ownerRun, bool) { r, ok := users[u]; return r, ok }
		return ownerUID, lookup
	}
	alice := ownerRun{uid: 501, gid: 20, groups: []uint32{20, 12}, home: "/Users/alice"}

	t.Run("root agent, brew owned by a user -> drop to that user", func(t *testing.T) {
		o, l := mk(map[string]uint32{brew: 501}, map[uint32]ownerRun{501: alice})
		run, refuse := brewDrop(brew, 0, o, l)
		if refuse || run == nil || !reflect.DeepEqual(*run, alice) {
			t.Fatalf("run=%+v refuse=%v, want drop to alice", run, refuse)
		}
	})
	t.Run("brew root-owned but its directory is a user's -> drop", func(t *testing.T) {
		o, l := mk(map[string]uint32{brew: 0, "/opt/homebrew/bin": 501}, map[uint32]ownerRun{501: alice})
		run, refuse := brewDrop(brew, 0, o, l)
		if refuse || run == nil {
			t.Fatalf("run=%+v refuse=%v, want drop via the directory owner", run, refuse)
		}
	})
	t.Run("owner is a system account under 500 -> refuse", func(t *testing.T) {
		o, l := mk(map[string]uint32{brew: 200}, nil)
		run, refuse := brewDrop(brew, 0, o, l)
		if run != nil || !refuse {
			t.Fatalf("run=%+v refuse=%v, want refuse (system account)", run, refuse)
		}
	})
	t.Run("owner cannot be looked up -> refuse", func(t *testing.T) {
		o, l := mk(map[string]uint32{brew: 501}, map[uint32]ownerRun{}) // no such user
		run, refuse := brewDrop(brew, 0, o, l)
		if run != nil || !refuse {
			t.Fatalf("run=%+v refuse=%v, want refuse (unknown owner)", run, refuse)
		}
	})
	t.Run("brew and its directory are root's -> run as the agent", func(t *testing.T) {
		o, l := mk(map[string]uint32{brew: 0, "/opt/homebrew/bin": 0}, nil)
		run, refuse := brewDrop(brew, 0, o, l)
		if run != nil || refuse {
			t.Fatalf("run=%+v refuse=%v, want run as the agent", run, refuse)
		}
	})
	t.Run("agent is not root -> run as the agent, whoever owns brew", func(t *testing.T) {
		o, l := mk(map[string]uint32{brew: 501}, map[uint32]ownerRun{501: alice})
		run, refuse := brewDrop(brew, 1000, o, l)
		if run != nil || refuse {
			t.Fatalf("run=%+v refuse=%v, want untouched for a non-root agent", run, refuse)
		}
	})
	t.Run("not brew -> untouched even for a root agent", func(t *testing.T) {
		o, l := mk(map[string]uint32{"/usr/bin/ls": 501}, map[uint32]ownerRun{501: alice})
		run, refuse := brewDrop("/usr/bin/ls", 0, o, l)
		if run != nil || refuse {
			t.Fatalf("run=%+v refuse=%v, want untouched for a non-brew program", run, refuse)
		}
	})
	t.Run("Intel brew path is recognised too", func(t *testing.T) {
		const intel = "/usr/local/bin/brew"
		o, l := mk(map[string]uint32{intel: 501}, map[uint32]ownerRun{501: alice})
		run, _ := brewDrop(intel, 0, o, l)
		if run == nil {
			t.Fatal("the Intel brew path should be recognised")
		}
	})
}

func TestBrewEnv(t *testing.T) {
	env := brewEnv("/Users/alice")
	var home, path bool
	for _, e := range env {
		switch {
		case e == "HOME=/Users/alice":
			home = true
		case strings.HasPrefix(e, "PATH="):
			path = true
		case e == "HOME=/dev/null":
			t.Error("brewEnv still carries the agent's HOME=/dev/null")
		}
	}
	if !home {
		t.Error("brewEnv must set the owner's HOME")
	}
	if !path {
		t.Error("brewEnv must keep the fixed PATH")
	}
}

func TestIsBrewProgram(t *testing.T) {
	for _, p := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"} {
		if !isBrewProgram(p) {
			t.Errorf("%q should be recognised as brew", p)
		}
	}
	for _, p := range []string{"/usr/bin/brew", "/opt/homebrew/bin/wget", "brew", ""} {
		if isBrewProgram(p) {
			t.Errorf("%q should not be recognised as brew", p)
		}
	}
}
