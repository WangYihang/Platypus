package runas

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

// other is a user without a line in passwd, with a second group. The test
// needs root.
func other(t *testing.T) *User {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	return &User{name: "other", uid: 70001, gid: 70002, groups: []uint32{70002, 70003}}
}

// openFolder is a folder that every user can enter.
func openFolder(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "runas")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0o777); err != nil { //nolint:gosec // for another user
		t.Fatal(err)
	}
	return dir
}

func file(t *testing.T, path string, mode fs.FileMode, uid, gid int) {
	t.Helper()
	if err := errors.Join(os.WriteFile(path, []byte("x"), 0o600), os.Chown(path, uid, gid), os.Chmod(path, mode)); err != nil {
		t.Fatal(err)
	}
}

func TestDo_HasTheRightsOfTheUser(t *testing.T) {
	u, dir := other(t), openFolder(t)
	can := map[string]bool{"root": false, "own": true, "group": true, "second": true, "rootgroup": false, "world": true}
	file(t, filepath.Join(dir, "root"), 0o600, 0, 0)
	file(t, filepath.Join(dir, "own"), 0o400, 70001, 0)
	file(t, filepath.Join(dir, "group"), 0o040, 0, 70002)
	file(t, filepath.Join(dir, "second"), 0o040, 0, 70003)
	file(t, filepath.Join(dir, "rootgroup"), 0o040, 0, 0)
	file(t, filepath.Join(dir, "world"), 0o004, 0, 0)
	made := filepath.Join(dir, "made")
	err := u.Do(func() {
		if !InDo() {
			t.Error("InDo is false in Do")
		}
		for name, want := range can {
			if _, err := os.ReadFile(filepath.Join(dir, name)); (err == nil) != want {
				t.Errorf("%s: %v", name, err)
			}
		}
		if err := os.WriteFile(made, nil, 0o600); err != nil {
			t.Error(err)
		}
		if err := os.Chown(made, 0, 0); err == nil {
			t.Error("the user gave a file to root")
		}
		if status, err := os.ReadFile("/proc/thread-self/status"); err != nil || !strings.Contains(string(status), "CapEff:\t0000000000000000\n") {
			t.Errorf("capabilities are left: %v, %s", err, status)
		}
		// What needs the agent in between gets it, and only that.
		AsAgent(func() {
			if _, err := os.ReadFile(filepath.Join(dir, "root")); err != nil || InDo() {
				t.Errorf("AsAgent: %v", err)
			}
		})
		if _, err := os.ReadFile(filepath.Join(dir, "root")); err == nil {
			t.Error("AsAgent left its rights behind")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var st unix.Stat_t
	if err := unix.Stat(made, &st); err != nil || st.Uid != 70001 || st.Gid != 70002 {
		t.Errorf("the new file belongs to %d:%d, %v", st.Uid, st.Gid, err)
	}
}

// Whatever runs beside a Do and after it has the rights of the agent.
func TestDo_LeavesTheAgentAlone(t *testing.T) {
	u, dir := other(t), openFolder(t)
	closed := filepath.Join(dir, "root")
	file(t, closed, 0o600, 0, 0)
	var wg sync.WaitGroup
	for range 300 {
		wg.Go(func() {
			if err := u.Do(func() {
				if _, err := os.ReadFile(closed); err == nil {
					t.Error("the user read a file of root")
				}
			}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := os.ReadFile(closed); err != nil || InDo() {
				t.Errorf("the agent lost its rights: %v", err)
			}
		})
	}
	wg.Wait()
	threads, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatal(err)
	}
	if len(threads) > 200 {
		t.Errorf("%d threads are left", len(threads))
	}
}

func TestDo_PassesAPanicOn(t *testing.T) {
	u := other(t)
	defer func() {
		if recover() != "boom" {
			t.Error("the panic is lost")
		}
	}()
	_ = u.Do(func() { panic("boom") })
}

// An agent that may not switch does not run f at all.
func TestDo_CannotSwitch(t *testing.T) {
	u := other(t)
	var inner error
	err := u.Do(func() {
		// Without capabilities now, as an agent in a container can be.
		inner = u.takeThread()
	})
	if err != nil || inner == nil {
		t.Fatalf("%v, %v", err, inner)
	}
}

func TestDo_AsItself(t *testing.T) {
	u := &User{name: strconv.Itoa(os.Geteuid()), self: true}
	ran := false
	if err := u.Do(func() { ran = !InDo() }); err != nil || !ran {
		t.Fatalf("%v, %v", err, ran)
	}
}
