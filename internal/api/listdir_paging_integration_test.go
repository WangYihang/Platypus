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
)

// sourceBuiltSysFilesRead installs the sys-files-read built from
// examples/plugins/system/sys-files-read (or $CARGO_TARGET_DIR) into a
// fresh agent plugin registry. Skipped when that build is absent.
func sourceBuiltSysFilesRead(t *testing.T) *agentplugin.Registry {
	t.Helper()
	src := filepath.Join("..", "..", "examples", "plugins", "system", "sys-files-read")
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
	sk, pk, err := agentplugin.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(agentplugin.HumanKeyID(pk)),
		[]byte(agentplugin.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest = regexp.MustCompile(`(?m)^(\s*key_id:).*$`).ReplaceAll(manifest,
		[]byte("${1} "+agentplugin.HumanKeyID(pk)))
	sig, err := agentplugin.Sign(sk, wasm, agentplugin.DefaultTrustedComment("sys_files_read.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := agentplugin.New(agentplugin.Options{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })
	if err := reg.InstallFromBytes(context.Background(), agentplugin.InstallParams{
		PluginID:            "com.platypus.sys-files-read",
		Version:             string(m[1]),
		PublisherPubkey:     []byte(agentplugin.EncodePublicKey(pk, "")),
		Manifest:            manifest,
		Wasm:                wasm,
		Signature:           []byte(agentplugin.EncodeSignature(sig)),
		Actor:               "test",
		GrantedCapabilities: []agentplugin.CapabilityID{"fs.read"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

// Server + agent, end to end (#409): GET /fs/list over a real link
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
	for i := 0; i < n; i++ {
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
