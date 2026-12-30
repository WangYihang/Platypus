package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent"
	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// sourceBuiltSysFilesRead installs the sys-files-read built from
// plugins/system/sys-files-read (or $CARGO_TARGET_DIR) into a
// fresh agent plugin registry. Skipped when that build is absent.
func sourceBuiltSysFilesRead(t *testing.T) *agentplugin.Registry {
	t.Helper()
	src := filepath.Join("..", "..", "plugins", "system", "sys-files-read")
	targetDir := filepath.Join(src, "target")
	if d := os.Getenv("CARGO_TARGET_DIR"); d != "" {
		targetDir = d
	}
	wasm, err := os.ReadFile(filepath.Join(targetDir, "wasm32-unknown-unknown", "release", "sys_files_read.wasm"))
	if err != nil {
		t.Skipf("sys_files_read.wasm not built (%v) — run `cargo build --release --target wasm32-unknown-unknown` in %s", err, src)
	}
	manifest, err := os.ReadFile(filepath.Join(src, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^version:\s*(\S+)`).FindSubmatch(manifest)
	if m == nil {
		t.Fatal("no version in plugin.yaml")
	}

	paths := agentplugin.NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)),
		[]byte(pluginbundle.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest = regexp.MustCompile(`(?m)^(\s*key_id:).*$`).ReplaceAll(manifest,
		[]byte("${1} "+pluginbundle.HumanKeyID(pk)))
	sig, err := pluginbundle.SignPackage(sk, manifest, wasm)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := agentplugin.New(agentplugin.Options{Paths: paths, SystemPublisherKey: []byte(pluginbundle.EncodePublicKey(pk, ""))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })
	if err := reg.InstallFromBytes(context.Background(), agentplugin.InstallParams{
		PluginID:            "com.platypus.sys-files-read",
		Version:             string(m[1]),
		PublisherPubkey:     []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest:            manifest,
		Wasm:                wasm,
		Signature:           sig,
		Actor:               "test",
		GrantedCapabilities: []pluginbundle.CapabilityID{"fs.read"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

// Server + agent, end to end: GET /fs/list over a real link
// session, the agent's RPC dispatcher and ListDir bridge, and the
// source-built sys-files-read, paging a 25,000-entry directory to the
// end with next_cursor.
func TestListDirPaging_ServerAgent25k(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	if testing.Short() {
		t.Skip("creates 25k files")
	}
	reg := sourceBuiltSysFilesRead(t)

	const n = 25_000
	dir := t.TempDir()
	for i := range n {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("f%05d", i)))
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}

	handlers := agent.AgentRPCHandlers{ListDir: bridge.ListDir(reg)}
	env := setupRPCAgentStreams(t, "a1", func(s io.ReadWriteCloser) {
		_ = agent.ServeRPCStream(context.Background(), s, handlers)
	})

	var names []string
	var pageSizes []int
	cursor := ""
	for {
		q := url.Values{"path": {dir}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		status, body, raw := getListDir(t, env, q)
		if status != http.StatusOK {
			t.Fatalf("page %d: status %d: %s", len(pageSizes)+1, status, raw)
		}
		if !body.Paged {
			t.Fatalf("page %d: paged=false", len(pageSizes)+1)
		}
		pageSizes = append(pageSizes, len(body.Entries))
		for _, e := range body.Entries {
			names = append(names, e.Name)
		}
		if body.NextCursor == nil {
			if !body.Complete {
				t.Fatal("last page not marked complete")
			}
			break
		}
		if body.Complete {
			t.Fatalf("page %d has a next_cursor but is marked complete", len(pageSizes))
		}
		if len(pageSizes) > 10 {
			t.Fatal("paging does not end")
		}
		cursor = *body.NextCursor
	}
	if fmt.Sprint(pageSizes) != "[10000 10000 5000]" {
		t.Fatalf("page sizes = %v, want [10000 10000 5000]", pageSizes)
	}
	if len(names) != n {
		t.Fatalf("got %d names, want %d", len(names), n)
	}
	for i, name := range names {
		if want := fmt.Sprintf("f%05d", i); name != want {
			t.Fatalf("entry %d = %q, want %q", i, name, want)
		}
	}

	// A smaller limit is honoured end to end.
	status, body, raw := getListDir(t, env, url.Values{"path": {dir}, "limit": {"7"}})
	if status != http.StatusOK || len(body.Entries) != 7 || body.NextCursor == nil || !strings.HasPrefix(body.Entries[0].Name, "f00000") {
		t.Fatalf("limit=7: status %d body %s", status, raw[:min(len(raw), 300)])
	}
}

// Server + agent, end to end: GET /fs/list browse pages over a
// real link session and the source-built sys-files-read. The total and
// a jump to the last page come from one snapshot; search and sort run
// over the whole directory.
func TestListDirBrowse_ServerAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	reg := sourceBuiltSysFilesRead(t)
	const n = 1_234
	dir := t.TempDir()
	for i := range n {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("f%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	handlers := agent.AgentRPCHandlers{ListDir: bridge.ListDir(reg)}
	env := setupRPCAgentStreams(t, "a1", func(s io.ReadWriteCloser) {
		_ = agent.ServeRPCStream(context.Background(), s, handlers)
	})

	status, first, raw := getBrowse(t, env, url.Values{"path": {dir}, "browse": {"1"}, "limit": {"100"}})
	if status != http.StatusOK || !first.Browse || first.Total == nil || *first.Total != n || first.Snapshot == "" ||
		first.TakenAt == "" || !first.HasMore {
		t.Fatalf("first page: status %d body %s", status, raw[:min(len(raw), 300)])
	}
	// Natural order: f0, f1, f2, ... f9, f10.
	if first.Entries[0].Name != "f0" || first.Entries[10].Name != "f10" {
		t.Fatalf("first page starts %q, %q", first.Entries[0].Name, first.Entries[10].Name)
	}

	status, last, raw := getBrowse(t, env, url.Values{"path": {dir}, "snapshot": {first.Snapshot}, "offset": {"1200"}, "limit": {"100"}})
	if status != http.StatusOK || last.Snapshot != first.Snapshot || len(last.Entries) != 34 || last.HasMore ||
		!last.Complete || last.Entries[33].Name != "f1233" {
		t.Fatalf("last page: status %d body %s", status, raw[:min(len(raw), 300)])
	}

	status, found, raw := getBrowse(t, env, url.Values{"path": {dir}, "snapshot": {first.Snapshot}, "q": {"F123"}, "sort": {"name"}, "desc": {"1"}})
	if status != http.StatusOK || found.Total == nil || *found.Total != 5 || found.Entries[0].Name != "f1233" {
		t.Fatalf("search: status %d body %s", status, raw)
	}
}
