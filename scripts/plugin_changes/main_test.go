package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo is a repository with the plugins a and b, both staged; b uses the
// shared crate.
type repo struct{ *testing.T }

const testManifest = `api_version: 1
id: com.platypus.NAME
name: NAME
version: 1.0.0
runtime:
  type: wasm
  entry: NAME.wasm
  abi: extism/1
rpc:
  - name: get
capabilities:
  fs.read:
    paths: ["/etc/NAME"]
resources:
  max_memory_mb: 16
  max_invocation_ms: 1000
signature:
  algo: minisign-ed25519
  key_id: KEY
  sig_file: NAME.wasm.minisig
`

func newRepo(t *testing.T) repo {
	t.Chdir(t.TempDir())
	r := repo{t}
	r.git("init", "-q")
	r.git("config", "core.autocrlf", "false")
	r.write(".gitignore", "build/\n")
	r.write("plugins/shared/collector/src/lib.rs", "shared")
	for _, name := range []string{"a", "b"} {
		dir := filepath.Join(pluginsRoot, name)
		r.write(dir+"/plugin.yaml", manifestOf(name, "0"))
		r.write(dir+"/src/lib.rs", "code of "+name)
		r.write(dir+"/Cargo.toml", "[dependencies]\n")
		r.write(stagedRoot+"/com.platypus."+name+"/1.0.0/plugin.yaml", manifestOf(name, "0123456789ABCDEF"))
		r.write(stagedRoot+"/com.platypus."+name+"/1.0.0/"+name+".wasm", "bytes of another compiler")
	}
	r.write(pluginsRoot+"/b/Cargo.toml", "[dependencies]\ncollector = { path = \"../../shared/collector\" }\n")
	r.commit()
	return r
}

func manifestOf(name, key string) string {
	return strings.NewReplacer("NAME", name, "KEY", key).Replace(testManifest)
}

func (r repo) git(args ...string) {
	r.Helper()
	args = append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		r.Fatalf("git %v: %v %s", args, err, out)
	}
}

func (r repo) commit() {
	r.Helper()
	r.git("add", "-A")
	r.git("commit", "-qm", "x")
}

func (r repo) write(file, text string) {
	r.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		r.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		r.Fatal(err)
	}
}

// changes compares with a compiler that only drops comments, and returns what
// was printed and how many builds it took.
func (r repo) changes() (string, int) {
	r.Helper()
	builds := 0
	s, err := newSources(func(dir, _ string) ([]byte, error) {
		builds++
		var out []byte
		for _, f := range []string{dir + "/src/lib.rs", dir + "/../../shared/collector/src/lib.rs"} {
			raw, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			code, _, _ := bytes.Cut(raw, []byte("//"))
			out = append(out, code...)
		}
		return out, nil
	})
	if err != nil {
		r.Fatal(err)
	}
	got, err := compare(s)
	if err != nil {
		r.Fatal(err)
	}
	var out bytes.Buffer
	printChanges(&out, got)
	return out.String(), builds
}

// The source of what was staged is found at the path it had then.
func TestChangesAfterTheMove(t *testing.T) {
	r := newRepo(t)
	r.write(filepath.Dir(oldCratesRoot)+"/README.md", "x")
	r.git("mv", cratesRoot, oldCratesRoot)
	for _, name := range []string{"a", "b"} {
		r.write(stagedRoot+"/com.platypus."+name+"/1.0.0/"+name+".wasm", "staged before the move")
	}
	r.commit()
	r.git("mv", oldCratesRoot, cratesRoot)
	r.write(pluginsRoot+"/a/src/lib.rs", "new code of a")
	r.commit()
	out, _ := r.changes()
	if want := "1 unchanged, 1 need a new version"; !strings.Contains(out, want) {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestChanges(t *testing.T) {
	const a, b, shared = pluginsRoot + "/a", pluginsRoot + "/b", "plugins/shared/collector/src/lib.rs"
	for name, c := range map[string]struct {
		change func(repo)
		want   string
		builds int
	}{
		"only another key and another compiler": {func(repo) {}, "0 new, 0 with a new version, 2 unchanged, 0 need a new version\n", 0},
		"a file that is not shipped":            {func(r repo) { r.write(a+"/platforms.yaml", "x") }, "0 new, 0 with a new version, 2 unchanged", 0},
		"a comment":                             {func(r repo) { r.write(a+"/src/lib.rs", "code of a// why") }, "2 unchanged, 0 need", 2},
		"code":                                  {func(r repo) { r.write(a+"/src/lib.rs", "new") }, "NEEDS A VERSION  a 1.0.0: changed system/a/src/lib.rs\n", 2},
		"code of a shared crate":                {func(r repo) { r.write(shared, "new") }, "NEEDS A VERSION  b 1.0.0: changed shared/collector/src/lib.rs\n0 new, 0 with a new version, 1 unchanged", 2},
		"a permission": {func(r repo) {
			r.write(a+"/plugin.yaml", strings.Replace(manifestOf("a", "0"), "/etc/a", "/etc", 1))
		}, "NEEDS A VERSION  a 1.0.0: changed plugin.yaml\n", 0},
		"a new version": {func(r repo) {
			r.write(a+"/src/lib.rs", "new")
			r.write(a+"/plugin.yaml", strings.Replace(manifestOf("a", "0"), "1.0.0", "1.0.1", 1))
		}, "new version      a 1.0.0 -> 1.0.1\n0 new, 1 with a new version, 1 unchanged, 0 need", 0},
		"staged again, not committed": {func(r repo) {
			r.write(a+"/src/lib.rs", "new")
			r.write(stagedRoot+"/com.platypus.a/1.0.0/a.wasm", "new bytes")
		}, "2 unchanged, 0 need", 0},
		"a new plugin":            {func(r repo) { r.write(pluginsRoot+"/c/plugin.yaml", manifestOf("c", "0")) }, "new              c 1.0.0\n1 new,", 0},
		"a plugin without source": {func(r repo) { r.git("rm", "-rq", b) }, "no source        b 1.0.0\n", 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			c.change(r)
			uncommitted, builds := r.changes()
			if !strings.Contains(uncommitted, c.want) || builds != c.builds {
				t.Errorf("%d builds, want %d, and\n%s\nwant\n%s", builds, c.builds, uncommitted, c.want)
			}
			r.git("add", "-A")
			r.git("commit", "-qm", "x", "--allow-empty")
			if committed, _ := r.changes(); committed != uncommitted {
				t.Errorf("after the commit:\n%s\nbefore:\n%s", committed, uncommitted)
			}
		})
	}
}

// A shallow clone would show the wrong commit as the one that staged a plugin.
func TestChangesNeedTheHistory(t *testing.T) {
	r := newRepo(t)
	r.write("x", "x")
	r.commit()
	from, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	to := t.TempDir()
	r.git("clone", "-q", "--depth", "1", "file://"+from, to)
	t.Chdir(to)
	if _, err := newSources(nil); err == nil || !strings.Contains(err.Error(), "--unshallow") {
		t.Errorf("got %v", err)
	}
}

func TestPermissions(t *testing.T) {
	r := newRepo(t)
	r.write(pluginsRoot+"/a/plugin.yaml", strings.NewReplacer("1.0.0", "1.1.0", `["/etc/a"]`, `["/etc/x"]`, "resources:", "  exec:\n    commands: [\"/bin/ls\"]\nresources:").Replace(manifestOf("a", "0")))
	s, err := newSources(nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := compare(s)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printPermissions(&out, got)
	for _, want := range []string{"| a | 1.0.0 → 1.1.0 | ", "**fs.read** `/etc/x`", "**exec** `/bin/ls`", " | **fs.read** `/etc/a` |\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "| b |") {
		t.Errorf("b did not change:\n%s", out.String())
	}
}
