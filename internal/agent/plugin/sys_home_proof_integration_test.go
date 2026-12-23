package plugin_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

type proofWriteResponse struct {
	Path         string `json:"path"`
	BytesWritten int    `json:"bytes_written"`
	Status       string `json:"status"`
	Error        string `json:"error"`
}

type proofFile struct {
	Schema    int    `json:"schema"`
	Token     string `json:"token"`
	IssuedAt  string `json:"issued_at"`
	WrittenAt string `json:"written_at"`
	HostID    string `json:"host_id"`
}

func proofRequest(token, writtenAt string) map[string]any {
	return map[string]any{
		"token":      token,
		"issued_at":  "2026-01-02T03:04:05Z",
		"written_at": writtenAt,
		"host_id":    "h_proof_test",
	}
}

func TestSysHomeProof_WritesAtomicallyAndProtectsSymlinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	reg := installStagedInventoryPlugin(t, "com.platypus.sys-home-proof",
		"sys_home_proof.wasm", []pluginbundle.CapabilityID{"fs.write", "sysinfo"})

	const token = "AbCdEf0123456789_-token"
	var resp proofWriteResponse
	invokePluginJSON(t, reg, "com.platypus.sys-home-proof", "write_proof",
		proofRequest(token, "2026-01-02T03:05:06Z"), &resp)
	if resp.Status != "written" || resp.Error != "" {
		t.Fatalf("write_proof = %+v; want written", resp)
	}
	dir := filepath.Join(home, ".platypus")
	proofPath := filepath.Join(dir, "proof.json")
	if resp.Path != proofPath {
		t.Fatalf("path = %q; want %q", resp.Path, proofPath)
	}
	raw, err := os.ReadFile(proofPath)
	if err != nil {
		t.Fatalf("read proof: %v", err)
	}
	if resp.BytesWritten != len(raw) {
		t.Fatalf("bytes_written = %d; file size = %d", resp.BytesWritten, len(raw))
	}
	var got proofFile
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode proof: %v (%s)", err, raw)
	}
	want := proofFile{
		Schema: 1, Token: token,
		IssuedAt:  "2026-01-02T03:04:05Z",
		WrittenAt: "2026-01-02T03:05:06Z",
		HostID:    "h_proof_test",
	}
	if got != want {
		t.Fatalf("proof = %+v; want %+v", got, want)
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(dir); err != nil || st.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode = %v (err=%v); want 0700", st.Mode().Perm(), err)
		}
		if st, err := os.Stat(proofPath); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("file mode = %v (err=%v); want 0600", st.Mode().Perm(), err)
		}
	}

	// Overwrite rewrites the same token with the new written_at.
	invokePluginJSON(t, reg, "com.platypus.sys-home-proof", "write_proof",
		proofRequest(token, "2026-01-02T04:00:00Z"), &resp)
	if resp.Status != "written" || resp.Error != "" {
		t.Fatalf("rewrite = %+v", resp)
	}
	raw, _ = os.ReadFile(proofPath)
	got = proofFile{}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Token != token || got.WrittenAt != "2026-01-02T04:00:00Z" {
		t.Fatalf("rewritten proof = %+v", got)
	}

	// Invalid token is rejected without touching the file.
	invokePluginJSON(t, reg, "com.platypus.sys-home-proof", "write_proof",
		proofRequest("not a valid token", "2026-01-02T05:00:00Z"), &resp)
	if resp.Status != "error" || resp.Error == "" {
		t.Fatalf("invalid token response = %+v; want error", resp)
	}
	afterInvalid, _ := os.ReadFile(proofPath)
	if string(afterInvalid) != string(raw) {
		t.Fatalf("invalid request modified proof file")
	}

	// An existing proof.json symlink pointing outside the allowlist must
	// not be overwritten.
	outsideDir := t.TempDir()
	victim := filepath.Join(outsideDir, "victim.json")
	if err := os.WriteFile(victim, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(proofPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, proofPath); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}
	invokePluginJSON(t, reg, "com.platypus.sys-home-proof", "write_proof",
		proofRequest(token, "2026-01-03T00:00:00Z"), &resp)
	if resp.Status != "error" || resp.Error == "" {
		t.Fatalf("symlink overwrite response = %+v; want error", resp)
	}
	victimData, err := os.ReadFile(victim)
	if err != nil || string(victimData) != "untouched" {
		t.Fatalf("symlink target modified: %q (err=%v)", victimData, err)
	}

	// A .platypus directory symlinked outside home is refused as well.
	home2 := t.TempDir()
	t.Setenv("HOME", home2)
	t.Setenv("USERPROFILE", home2)
	if err := os.Symlink(outsideDir, filepath.Join(home2, ".platypus")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	invokePluginJSON(t, reg, "com.platypus.sys-home-proof", "write_proof",
		proofRequest(token, "2026-01-04T00:00:00Z"), &resp)
	if resp.Status != "error" || resp.Error == "" {
		t.Fatalf(".platypus symlink response = %+v; want error", resp)
	}
	if _, err := os.Stat(filepath.Join(outsideDir, "proof.json")); !os.IsNotExist(err) {
		t.Fatalf("proof written through .platypus symlink: %v", err)
	}
}
