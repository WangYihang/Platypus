//go:build linux

package plugin_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const sshAuditID = "com.platypus.sys-ssh-audit-linux"

func installSSHAudit(t *testing.T) *plugin.Registry {
	t.Helper()
	return installSourceInventoryPluginCaps(t, "sys-ssh-audit-linux", sshAuditID,
		"sys_ssh_audit_linux.wasm", []pluginbundle.CapabilityID{"fs.read", "exec"})
}

type sshAuditEffective struct {
	Source   string `json:"source"`
	Settings []struct {
		Keyword string `json:"keyword"`
		Value   string `json:"value"`
		Origin  string `json:"origin"`
	} `json:"settings"`
}

type sshAuditConfig struct {
	SSHD struct {
		Installed     *bool   `json:"installed"`
		Version       *string `json:"version"`
		ConfigPresent bool    `json:"config_present"`
	} `json:"sshd"`
	Files []struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
		UID    *int   `json:"uid"`
	} `json:"files"`
	Settings      []map[string]any  `json:"settings"`
	Effective     sshAuditEffective `json:"effective"`
	EffectiveRoot sshAuditEffective `json:"effective_root"`
	HostKeys      []map[string]any  `json:"host_keys"`
	Warnings      []struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"warnings"`
}

// sshAuditCall returns the raw reply too, to search it for secrets.
func sshAuditCall(t *testing.T, reg *plugin.Registry, method string, req, out any) string {
	t.Helper()
	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{
		PluginId: sshAuditID, Method: method, Payload: payload,
	})
	if resp.GetError() != "" {
		t.Fatalf("%s: %s", method, resp.GetError())
	}
	if len(resp.GetPayload()) > 400_000 {
		t.Errorf("%s: %d bytes; want at most 400000", method, len(resp.GetPayload()))
	}
	if err := json.Unmarshal(resp.GetPayload(), out); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return string(resp.GetPayload())
}

// TestSysSSHAuditLinux_NoSSHD: a host without /etc/ssh and sshd is an
// ordinary result, not an error.
func TestSysSSHAuditLinux_NoSSHD(t *testing.T) {
	for _, p := range []string{"/etc/ssh", "/usr/sbin/sshd"} {
		if _, err := os.Lstat(p); err == nil {
			t.Skipf("%s exists", p)
		}
	}
	var got sshAuditConfig
	sshAuditCall(t, installSSHAudit(t), "collect_ssh_config", map[string]any{}, &got)
	if got.SSHD.Installed == nil || *got.SSHD.Installed || got.SSHD.ConfigPresent {
		t.Errorf("sshd = %+v; want neither installed nor configured", got.SSHD)
	}
	if got.Effective.Source != "none" || got.EffectiveRoot.Source != "none" {
		t.Errorf("effective sources %q, %q; want none", got.Effective.Source, got.EffectiveRoot.Source)
	}
	if len(got.Warnings) != 2 || got.Warnings[0].Code != "config_missing" || got.Warnings[1].Code != "sshd_missing" {
		t.Errorf("warnings = %+v", got.Warnings)
	}
}

// TestSysSSHAuditLinux_RealConfig reads this machine's sshd_config, when
// it has one.
func TestSysSSHAuditLinux_RealConfig(t *testing.T) {
	if _, err := os.ReadFile("/etc/ssh/sshd_config"); err != nil {
		t.Skipf("no readable sshd_config: %v", err)
	}
	var got sshAuditConfig
	raw := sshAuditCall(t, installSSHAudit(t), "collect_ssh_config", map[string]any{}, &got)
	if !got.SSHD.ConfigPresent || len(got.Files) == 0 || got.Files[0].Path != "/etc/ssh/sshd_config" ||
		len(got.Files[0].SHA256) != 64 || got.Files[0].UID == nil {
		t.Errorf("sshd = %+v, files = %+v", got.SSHD, got.Files)
	}
	for _, e := range []sshAuditEffective{got.Effective, got.EffectiveRoot} {
		has := slices.ContainsFunc(e.Settings, func(s struct {
			Keyword string `json:"keyword"`
			Value   string `json:"value"`
			Origin  string `json:"origin"`
		}) bool {
			return s.Keyword == "permitrootlogin" && s.Value != ""
		})
		if !has || (e.Source != "sshd" && e.Source != "derived") {
			t.Errorf("effective: source %q, %d settings, permitrootlogin=%v", e.Source, len(e.Settings), has)
		}
	}
	if strings.Contains(raw, "PRIVATE KEY") || strings.Contains(raw, "b3BlbnNzaC1rZXkt") {
		t.Error("private key material in the reply")
	}
	version := "unknown"
	if got.SSHD.Version != nil {
		version = *got.SSHD.Version
	}
	t.Logf("version=%s effective=%s/%d root=%s/%d explicit=%d host_keys=%v warnings=%+v",
		version, got.Effective.Source, len(got.Effective.Settings), got.EffectiveRoot.Source,
		len(got.EffectiveRoot.Settings), len(got.Settings), got.HostKeys, got.Warnings)
}

// sshAuditHome makes a home directory under /home, where the collector
// finds it without an account, and removes it after the test.
func sshAuditHome(t *testing.T) string {
	t.Helper()
	home, err := os.MkdirTemp("/home", "platypus-ssh-audit-test-")
	if err != nil {
		t.Skipf("cannot create a home in /home: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	return home
}

func sshAuditKey(t *testing.T, passphrase string) (ssh.PublicKey, []byte) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(priv, "test")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "test", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return sshPub, pem.EncodeToMemory(block)
}

// sshAuditItems pages collect_ssh_keys to the end and returns home's
// items by kind.
func sshAuditItems(t *testing.T, reg *plugin.Registry, user string, maxItems int) (map[string][]map[string]any, string) {
	t.Helper()
	items := map[string][]map[string]any{}
	var raw strings.Builder
	cursor := ""
	for range 10_000 {
		var pg struct {
			Items      []map[string]any `json:"items"`
			NextCursor string           `json:"next_cursor"`
			Done       bool             `json:"done"`
			Errors     []string         `json:"errors"`
		}
		raw.WriteString(sshAuditCall(t, reg, "collect_ssh_keys",
			map[string]any{"cursor": cursor, "max_items": maxItems, "max_bytes": 64_000}, &pg))
		if pg.Errors == nil || len(pg.Items) > maxItems {
			t.Fatalf("errors=%v, %d items; want at most %d", pg.Errors, len(pg.Items), maxItems)
		}
		for _, it := range pg.Items {
			if it["user"] == user {
				kind := it["kind"].(string)
				items[kind] = append(items[kind], it)
			}
		}
		if pg.Done {
			return items, raw.String()
		}
		if pg.NextCursor == "" || pg.NextCursor == cursor {
			t.Fatalf("cursor did not advance: %q", cursor)
		}
		cursor = pg.NextCursor
	}
	t.Fatal("collection did not finish")
	return nil, ""
}

// TestSysSSHAuditLinux_CollectsHome runs the collector over a populated
// ~/.ssh, a FIFO and symlinks out of the scope included.
func TestSysSSHAuditLinux_CollectsHome(t *testing.T) {
	reg := installSSHAudit(t)
	home := sshAuditHome(t)
	user := filepath.Base(home)
	pub, plain := sshAuditKey(t, "")
	_, locked := sshAuditKey(t, "correct horse")
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	files := map[string]string{
		"authorized_keys": "# keys\n" + line + " me@laptop\nfrom=\"10.0.0.0/8\",restrict " + line + "\nnot a key\n",
		"id_ed25519":      string(plain),
		"id_rsa":          string(locked),
		"known_hosts":     "secret.example " + line + "\n|1|a=|b= " + line + "\n",
		"config":          "Host web\n  HostName 10.0.0.5\n  ProxyCommand nc -x hunter2 %h\n",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(home, ".ssh", name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(home, ".ssh", "id_ed25519"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Reading a FIFO would block the agent until something writes to it.
	if err := syscall.Mkfifo(filepath.Join(home, ".ssh", "authorized_keys2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "outside"), plain, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "outside"), filepath.Join(home, ".ssh", "id_ecdsa")); err != nil {
		t.Fatal(err)
	}

	for _, maxItems := range []int{500, 3} {
		items, raw := sshAuditItems(t, reg, user, maxItems)
		for kind, want := range map[string]int{
			"user": 1, "authorized_keys_file": 2, "authorized_key": 2, "invalid_key_lines": 1,
			"private_key": 2, "known_hosts": 1, "client_config": 1, "client_host": 1,
		} {
			if len(items[kind]) != want {
				t.Fatalf("%d %s items; want %d: %v", len(items[kind]), kind, want, items[kind])
			}
		}
		for _, k := range items["authorized_key"] {
			if k["fingerprint"] != ssh.FingerprintSHA256(pub) || k["key_type"] != "ssh-ed25519" {
				t.Errorf("key = %v; want fingerprint %s", k, ssh.FingerprintSHA256(pub))
			}
		}
		u := items["user"][0]
		dir := u["ssh_dir"].(map[string]any)
		if u["source"] != "home_dir" || dir["mode"] != float64(0o700) || dir["uid"] != float64(os.Getuid()) {
			t.Errorf("user = %v", u)
		}
		open, closed := items["private_key"][0], items["private_key"][1]
		if open["encrypted"] != false || open["mode"] != float64(0o644) || closed["encrypted"] != true {
			t.Errorf("private keys = %v, %v", open, closed)
		}
		if h := items["known_hosts"][0]; h["total"] != 2.0 || h["hashed"] != 1.0 {
			t.Errorf("known_hosts = %v", h)
		}
		if !slices.ContainsFunc(items["warning"], func(w map[string]any) bool {
			return w["code"] == "out_of_scope" && strings.HasSuffix(w["path"].(string), "/.ssh/id_ecdsa")
		}) {
			t.Errorf("no warning for the symlink out of the scope: %v", items["warning"])
		}
		secrets := []string{"hunter2", "secret.example", "PRIVATE KEY", "not a key"}
		for _, key := range [][]byte{plain, locked} {
			secrets = append(secrets, strings.Split(string(key), "\n")[1:4]...)
		}
		for _, s := range secrets {
			if s != "" && strings.Contains(raw, s) {
				t.Errorf("reply holds %.20q", s)
			}
		}
	}
}
