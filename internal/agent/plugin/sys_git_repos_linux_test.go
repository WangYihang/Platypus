//go:build linux

package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// collectAll pages a collector to the end. It returns the items by their
// "item", and all replies as text.
func collectAll(t *testing.T, reg *plugin.Registry, pluginID, method string, maxItems int) (map[string][]map[string]any, string) {
	t.Helper()
	items := map[string][]map[string]any{}
	var raw strings.Builder
	cursor := ""
	for range 10_000 {
		payload, _ := json.Marshal(map[string]any{"cursor": cursor, "max_items": maxItems})
		resp := reg.Invoke(context.Background(), &v2pb.PluginCallRequest{PluginId: pluginID, Method: method, Payload: payload})
		if resp.GetError() != "" {
			t.Fatal(resp.GetError())
		}
		raw.Write(resp.GetPayload())
		var page struct {
			Items      []map[string]any `json:"items"`
			NextCursor string           `json:"next_cursor"`
			Done       bool             `json:"done"`
		}
		if err := json.Unmarshal(resp.GetPayload(), &page); err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			kind, _ := it["item"].(string)
			items[kind] = append(items[kind], it)
		}
		if page.Done {
			return items, raw.String()
		}
		if page.NextCursor == cursor {
			t.Fatalf("cursor %q does not move", cursor)
		}
		cursor = page.NextCursor
	}
	t.Fatal("collection did not finish")
	return nil, ""
}

// sourceManifest is a plugin's plugin.yaml in the repository.
func sourceManifest(t *testing.T, crate string) *pluginbundle.Manifest {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system", crate, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestSysGitReposLinux_Scope: the plugin cannot run anything, git included.
func TestSysGitReposLinux_Scope(t *testing.T) {
	m := sourceManifest(t, "sys-git-repos-linux")
	if got := m.DeclaredCapabilities(); !slices.Equal(got, []pluginbundle.CapabilityID{"log", "fs.read"}) {
		t.Errorf("capabilities = %v; want fs.read, and log, which all have", got)
	}
}

// TestSysGitReposLinux_Collects compares what the plugin says about
// repositories on this machine with what git says.
func TestSysGitReposLinux_Collects(t *testing.T) {
	const id = "com.platypus.sys-git-repos-linux"
	reg := installSourceInventoryPlugin(t, "sys-git-repos-linux", id, "sys_git_repos_linux.wasm")
	home, err := os.MkdirTemp("/home", "platypus-git-test-")
	if err != nil {
		t.Skipf("cannot create a home in /home: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", filepath.Join(home, dir)}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=hunter2", "GIT_AUTHOR_EMAIL=hunter2@example.com", "GIT_COMMITTER_NAME=x", "GIT_COMMITTER_EMAIL=x@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(dir string) { git(dir, "commit", "-q", "--allow-empty", "-m", "hunter2") }

	git(".", "init", "-q", "--bare", "-b", "main", "server.git")
	git(".", "init", "-q", "-b", "main", "work")
	commit("work")
	git("work", "remote", "add", "origin", home+"/server.git")
	git("work", "push", "-q", "-u", "origin", "main")
	git("work", "remote", "add", "web", "https://ann:hunter2@example.com/work.git")
	git("work", "worktree", "add", "-q", "-b", "fix/a", home+"/tree")
	commit("tree")
	git("work", "pack-refs", "--all")
	git(".", "clone", "-q", home+"/server.git", "behind")
	commit("behind")
	git("behind", "checkout", "-q", "--detach")
	git("behind", "checkout", "-q", "main")
	ran := filepath.Join(home, "git-was-run")
	git("behind", "config", "core.fsmonitor", "touch "+ran)

	items, raw := collectAll(t, reg, id, "collect_git_repos", 2)
	if strings.Contains(raw, "hunter2") {
		t.Error("a password, author or message was sent")
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the program of a repository was started")
	}
	got := map[string]map[string]any{}
	for _, it := range items["repository"] {
		if path, _ := it["path"].(string); strings.HasPrefix(path, home+"/") {
			got[strings.TrimPrefix(path, home+"/")] = it
		}
	}
	for _, want := range []struct {
		dir, kind, branch, upstream string
		inSync                      any
	}{
		{"server.git", "bare", "main", "", nil},
		{"work", "normal", "main", "origin/main", true},
		{"tree", "worktree", "fix/a", "", nil},
		{"behind", "normal", "main", "origin/main", false},
	} {
		it := got[want.dir]
		if it["type"] != want.kind || it["branch"] != want.branch || it["upstream"] != want.upstream || it["in_sync"] != want.inSync {
			t.Errorf("%s = %v; want %+v", want.dir, it, want)
		}
		if hash := git(want.dir, "rev-parse", "HEAD"); it["commit"] != hash {
			t.Errorf("%s: commit %v; git says %s", want.dir, it["commit"], hash)
		}
		// A bare repository keeps no log of HEAD.
		if (it["changed_unix"] == nil) != (want.kind == "bare") {
			t.Errorf("%s: last change %v", want.dir, it["changed_unix"])
		}
	}
	if len(got) != 4 || got["tree"]["main"] != home+"/work" {
		t.Errorf("repositories = %v", got)
	}
	if flags, _ := got["behind"]["flags"].([]any); !slices.Contains(flags, any("runs_programs")) {
		t.Errorf("flags = %v", flags)
	}
	t.Logf("%d repositories, warnings %v", len(items["repository"]), items["warning"])
}
