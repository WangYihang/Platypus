//go:build !windows

package plugin

import (
	"os/exec"
	"reflect"
	"testing"
)

// brewOwnerAdjust sets the process to run as the brew owner — credential,
// environment, directory — without starting anything, with the agent's uid and
// the owner lookup replaced so no Mac or real brew is needed.
func TestBrewOwnerAdjust(t *testing.T) {
	alice := ownerRun{uid: 501, gid: 20, groups: []uint32{20, 12}, home: "/Users/alice"}
	restore := func(euid func() int, stat func(string) (uint32, bool), look func(uint32) (ownerRun, bool)) func() {
		oe, os_, ol := brewEUID, brewStatOwner, brewLookupUser
		brewEUID, brewStatOwner, brewLookupUser = euid, stat, look
		return func() { brewEUID, brewStatOwner, brewLookupUser = oe, os_, ol }
	}
	pctx := &pluginCtx{}

	t.Run("root agent runs brew as its owner", func(t *testing.T) {
		defer restore(
			func() int { return 0 },
			func(string) (uint32, bool) { return 501, true },
			func(uint32) (ownerRun, bool) { return alice, true },
		)()
		cmd := exec.Command("/opt/homebrew/bin/brew", "list")
		handled, refuse := pctx.brewOwnerAdjust(cmd, "/opt/homebrew/bin/brew")
		if !handled || refuse {
			t.Fatalf("handled=%v refuse=%v, want handled", handled, refuse)
		}
		if cmd.Dir != "/" {
			t.Errorf("cwd = %q, want /", cmd.Dir)
		}
		if cmd.SysProcAttr == nil || cmd.SysProcAttr.Credential == nil {
			t.Fatal("no credential was set")
		}
		got := cmd.SysProcAttr.Credential
		if got.Uid != 501 || got.Gid != 20 || !reflect.DeepEqual(got.Groups, []uint32{20, 12}) {
			t.Errorf("credential = %+v, want uid 501 gid 20 groups [20 12]", got)
		}
		var home bool
		for _, e := range cmd.Env {
			if e == "HOME=/Users/alice" {
				home = true
			}
		}
		if !home {
			t.Errorf("env missing the owner HOME: %v", cmd.Env)
		}
	})

	t.Run("system-account owner refuses, nothing set", func(t *testing.T) {
		defer restore(
			func() int { return 0 },
			func(string) (uint32, bool) { return 200, true },
			func(uint32) (ownerRun, bool) { return ownerRun{}, true },
		)()
		cmd := exec.Command("/opt/homebrew/bin/brew", "list")
		handled, refuse := pctx.brewOwnerAdjust(cmd, "/opt/homebrew/bin/brew")
		if handled || !refuse {
			t.Fatalf("handled=%v refuse=%v, want refuse", handled, refuse)
		}
		if cmd.SysProcAttr != nil {
			t.Error("a refused brew should have no credential")
		}
	})

	t.Run("non-root agent is untouched", func(t *testing.T) {
		defer restore(
			func() int { return 1000 },
			func(string) (uint32, bool) { return 501, true },
			func(uint32) (ownerRun, bool) { return alice, true },
		)()
		cmd := exec.Command("/opt/homebrew/bin/brew", "list")
		handled, refuse := pctx.brewOwnerAdjust(cmd, "/opt/homebrew/bin/brew")
		if handled || refuse {
			t.Fatalf("handled=%v refuse=%v, want untouched", handled, refuse)
		}
		if cmd.SysProcAttr != nil && cmd.SysProcAttr.Credential != nil {
			t.Error("a non-root agent should set no credential")
		}
	})
}
