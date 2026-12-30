//go:build unix

package agent

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/pkg/options"
)

// An agent that has noticed the mark by itself does not restart once more.
func TestRestartOnSignal_OnlyWhenTheMarkIsAnother(t *testing.T) {
	t.Cleanup(func() { lookonly.SetActive(false) })
	dir := t.TempDir()
	signals, restarted := make(chan os.Signal), make(chan bool, 9)
	go restartOnSignal(t.Context(), quietLogger(), dir, signals, func() error { restarted <- lookonly.Read(dir).Set; return nil })

	if err := lookonly.Enable(dir, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	lookonly.SetActive(true)
	signals <- syscall.SIGHUP // nothing to do
	if err := lookonly.Disable(dir); err != nil {
		t.Fatal(err)
	}
	signals <- syscall.SIGHUP
	if set := <-restarted; set {
		t.Error("restarted with the mark that it runs with")
	}
	if len(restarted) > 0 {
		t.Error("restarted twice")
	}
}

// The variable of an install command is gone with it: `off` works at once, and
// what the agent starts anew does not turn the mode on again.
func TestResolveLookOnly_OfAnInstallCommand(t *testing.T) {
	t.Cleanup(func() { lookonly.SetActive(false) })
	dir := t.TempDir()
	t.Setenv(options.EnvLookOnly, "1")
	if err := lookOnlyFromInstall(&options.Options{Token: "plt_x"}, dir); err != nil {
		t.Fatal(err)
	}
	resolveLookOnly(quietLogger(), dir, true)
	if !lookonly.Active() || lookonly.Read(dir).Env || os.Getenv(options.EnvLookOnly) != "" {
		t.Fatalf("active %t, mark %+v, variable %q", lookonly.Active(), lookonly.Read(dir), os.Getenv(options.EnvLookOnly))
	}
	if rc := lookOnlyMain([]string{"off", "--data-dir", dir}); rc != 0 {
		t.Fatalf("off = %d", rc)
	}
	resolveLookOnly(quietLogger(), dir, false)
	if lookonly.Active() {
		t.Error("the mode came back")
	}
}
