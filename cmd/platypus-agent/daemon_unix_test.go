//go:build unix

package main

import (
	"reflect"
	"testing"

	"github.com/WangYihang/Platypus/pkg/options"
)

func TestReexecArgsDropsSelfDelete(t *testing.T) {
	got := reexecArgs("/home/a/.platypus/agent/bin/platypus-agent", []string{"--detach", "--self-delete", "--data-dir", "/x", "--self-delete=true"})
	want := []string{"/home/a/.platypus/agent/bin/platypus-agent", "--detach", "--data-dir", "/x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reexecArgs = %q, want %q", got, want)
	}
}

// Only a detached agent re-executes after an upgrade; a supervised one
// exits for its supervisor (os.Exit, not a closure).
func TestUpgradeExitFnSupervisedExits(t *testing.T) {
	fn := upgradeExitFn(quietLogger(), &options.Options{Detach: false}, "/bin/agent")
	if reflect.ValueOf(fn).Pointer() == 0 {
		t.Fatal("nil exit fn")
	}
	if fn2 := upgradeExitFn(quietLogger(), &options.Options{Detach: true}, ""); reflect.ValueOf(fn2).Pointer() != reflect.ValueOf(fn).Pointer() {
		t.Fatal("detached agent without a binary path should fall back to exiting")
	}
}
