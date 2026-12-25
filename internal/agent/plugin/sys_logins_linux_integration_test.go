//go:build linux

package plugin_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const loginsID = "com.platypus.sys-logins-linux"

type loginsPage struct {
	Events     []map[string]any `json:"events"`
	NextCursor string           `json:"next_cursor"`
	Done       bool             `json:"done"`
	Truncated  bool             `json:"truncated"`
	Errors     []string         `json:"errors"`
	Sources    []struct {
		Source    string `json:"source"`
		Path      string `json:"path"`
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
		Covers    *int64 `json:"covers_from_ts"`
	} `json:"sources_status"`
}

func installLogins(t *testing.T) *plugin.Registry {
	t.Helper()
	return installSourceInventoryPluginCaps(t, "sys-logins-linux", loginsID,
		"sys_logins_linux.wasm", []pluginbundle.CapabilityID{"fs.read", "exec"})
}

// collectLogins pages collect_auth_events to the end and returns the
// joined pages.
func collectLogins(t *testing.T, reg *plugin.Registry, req map[string]any) loginsPage {
	t.Helper()
	var all loginsPage
	cursor := ""
	for range 1000 {
		req["cursor"] = cursor
		payload, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
			PluginId: loginsID, Method: "collect_auth_events", Payload: payload,
		})
		if resp.GetError() != "" {
			t.Fatal(resp.GetError())
		}
		if len(resp.GetPayload()) > 400_000 {
			t.Errorf("a page of %d bytes; want at most 400000", len(resp.GetPayload()))
		}
		var pg loginsPage
		if err := json.Unmarshal(resp.GetPayload(), &pg); err != nil {
			t.Fatal(err)
		}
		t.Logf("page: %d events, %d bytes, %s", len(pg.Events), len(resp.GetPayload()), time.Since(start).Round(time.Millisecond))
		if pg.Events == nil || pg.Errors == nil || pg.Sources == nil || pg.Done != (pg.NextCursor == "") {
			t.Fatalf("page = %.500s", resp.GetPayload())
		}
		all.Events = append(all.Events, pg.Events...)
		all.Errors = append(all.Errors, pg.Errors...)
		all.Sources = append(all.Sources, pg.Sources...)
		all.Truncated = all.Truncated || pg.Truncated
		if pg.Done {
			return all
		}
		if pg.NextCursor == cursor {
			t.Fatal("cursor did not advance")
		}
		cursor = pg.NextCursor
	}
	t.Fatal("collection did not finish")
	return all
}

// TestSysLoginsLinux_ThisMachine collects whatever this machine has. Each
// source must say whether it was there.
func TestSysLoginsLinux_ThisMachine(t *testing.T) {
	got := collectLogins(t, installLogins(t), map[string]any{"max_items": 200})
	seen := map[string]bool{}
	for _, s := range got.Sources {
		seen[s.Source] = true
		if !s.Available && s.Reason == "" {
			t.Errorf("%s %s: unavailable without a reason", s.Source, s.Path)
		}
	}
	for _, s := range []string{"utmp", "journal", "auth_log", "wtmp", "btmp", "wtmpdb"} {
		if !seen[s] {
			t.Errorf("no status for %s: %+v", s, got.Sources)
		}
	}
	t.Logf("%d events, errors %q, sources %+v", len(got.Events), got.Errors, got.Sources)
}

// utmpRecord is a 384-byte record as x86-64 writes it.
func utmpRecord(kind int16, user, line, host string, at time.Time) []byte {
	raw := make([]byte, 384)
	binary.LittleEndian.PutUint16(raw, uint16(kind))
	binary.LittleEndian.PutUint32(raw[4:], 4242)
	copy(raw[8:40], line)
	copy(raw[44:76], user)
	copy(raw[76:332], host)
	binary.LittleEndian.PutUint32(raw[340:], uint32(at.Unix()))
	binary.LittleEndian.PutUint32(raw[344:], uint32(at.Nanosecond()/1000))
	return raw
}

const loginsChildEnv = "PLATYPUS_TEST_LOGINS_CHILD"

// inPrivateLogs runs the rest of the calling test again in a private
// mount namespace with an empty file system on /var/log and /run, because
// the plugin's paths are fixed: this machine's files are not touched. It
// returns true there, and false in the caller, which then has nothing
// left to do. Skipped where that is not allowed.
func inPrivateLogs(t *testing.T) bool {
	t.Helper()
	if os.Getenv(loginsChildEnv) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), loginsChildEnv+"=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Unshareflags: syscall.CLONE_NEWNS}
		out, err := cmd.CombinedOutput()
		if out == nil && err != nil {
			t.Skipf("no private mount namespace: %v", err)
		}
		t.Logf("%s", out)
		if err != nil {
			t.Fatalf("in the namespace: %v", err)
		}
		if bytes.Contains(out, []byte("--- SKIP")) {
			t.Skip("skipped in the namespace")
		}
		return false
	}
	// Before anything is mounted: nothing may reach the machine.
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		t.Skipf("cannot make mounts private: %v", err)
	}
	// With the modes that Ubuntu has.
	for dir, mode := range map[string]string{"/var/log": "mode=775,gid=104", "/run": "mode=755"} {
		if err := syscall.Mount("tmpfs", dir, "tmpfs", 0, mode); err != nil {
			t.Skipf("cannot mount on %s: %v", dir, err)
		}
	}
	return true
}

// TestSysLoginsLinux_Files runs the collector over logs of its own.
func TestSysLoginsLinux_Files(t *testing.T) {
	if !inPrivateLogs(t) {
		return
	}
	now := time.Now()
	writeLoginsFixtures(t, now)
	reg := installLogins(t)

	got := collectLogins(t, reg, map[string]any{"now": now.Unix()})
	t.Logf("errors %q, sources %+v", got.Errors, got.Sources)
	count := map[string]int{}
	keys := map[string]bool{}
	for _, e := range got.Events {
		count[fmt.Sprintf("%s/%s", e["source"], e["kind"])]++
		keys[e["event_key"].(string)] = true
	}
	for kind, want := range map[string]int{
		"utmp/session_active": 1, "wtmp/login": 1, "wtmp/logout": 1, "wtmp/boot": 1,
		"btmp/login_failed": 8_000, "auth_log/login": 1, "auth_log/sudo": 1,
	} {
		if count[kind] != want {
			t.Errorf("%s: %d events; want %d", kind, count[kind], want)
		}
	}
	if len(keys) != len(got.Events) {
		t.Errorf("%d keys for %d events", len(keys), len(got.Events))
	}
	all, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"hunter2", "top secret"} {
		if bytes.Contains(all, []byte(secret)) {
			t.Errorf("the reply holds %q", secret)
		}
	}
	if !strings.Contains(strings.Join(got.Errors, "\n"), "/var/log/btmp.2: outside the plugin's scope") {
		t.Errorf("no word of the link out of the scope: %q", got.Errors)
	}

	// Complete down to btmp.2, which may not be read; the first record
	// of wtmp is the boot three hours ago.
	for _, s := range got.Sources {
		want := map[string]int64{
			"/var/log/btmp": now.Unix() - 3_000,
			"/var/log/wtmp": now.Add(-3 * time.Hour).Unix(),
		}[s.Path]
		if want != 0 && (s.Covers == nil || *s.Covers != want || s.Reason == "") {
			t.Errorf("status of %s: %+v; want covers_from_ts %d and a reason", s.Path, s, want)
		}
	}

	// The same keys in small pages.
	small := collectLogins(t, reg, map[string]any{"now": now.Unix(), "max_items": 5000, "max_bytes": 100_000})
	for _, e := range small.Events {
		if !keys[e["event_key"].(string)] {
			t.Fatalf("new key for %v", e)
		}
	}
	if len(small.Events) != len(got.Events) {
		t.Errorf("%d events in small pages; want %d", len(small.Events), len(got.Events))
	}
}

func writeLoginsFixtures(t *testing.T, now time.Time) {
	t.Helper()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	attempts := func(n int, end time.Time) []byte {
		var b []byte
		for i := range n {
			b = append(b, utmpRecord(6, "root", "ssh:notty", "192.0.2.9", end.Add(time.Duration(i-n)*time.Second))...)
		}
		return b
	}
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	if _, err := w.Write(attempts(5_000, ago(24*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	stamp := ago(time.Hour).Local().Format(time.Stamp)
	text := ago(2*time.Hour).Format(time.RFC3339Nano) +
		" web sshd[7]: Accepted publickey for alice from 192.0.2.1 port 4 ssh2: ED25519 SHA256:abc\n" +
		stamp + " web sudo:    alice : TTY=pts/0 ; PWD=/ ; USER=root ; ENV=TOKEN=hunter2 ; COMMAND=/bin/ls\n" +
		stamp + " web app[1]: top secret\n"
	for path, data := range map[string][]byte{
		"/run/utmp": utmpRecord(7, "alice", "pts/0", "192.0.2.1", ago(90*24*time.Hour)),
		"/var/log/wtmp": bytes.Join([][]byte{
			utmpRecord(2, "reboot", "~", "6.8.0", ago(3*time.Hour)),
			utmpRecord(7, "alice", "pts/0", "192.0.2.1", ago(2*time.Hour)),
			utmpRecord(8, "", "pts/0", "", ago(time.Hour)),
		}, nil),
		"/var/log/btmp": attempts(3_000, now),
		"/var/log/btmp-" + ago(24*time.Hour).Format("20060102") + ".gz": gz.Bytes(),
		"/var/log/auth.log":  []byte(text),
		"/var/log/other.log": attempts(1, now),
	} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join("/var/log", "other.log"), "/var/log/btmp.2"); err != nil {
		t.Fatal(err)
	}
}
