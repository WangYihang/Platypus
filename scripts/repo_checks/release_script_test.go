//go:build unix

package repo_checks

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestReleaseScript runs scripts/release.sh from its beginning to its end, as a
// release and as a snapshot. Every program that could reach something is a stub:
// the folder of stubs and links below is the whole PATH, and git may only use
// files. On a Mac the bash is 3.2, where an empty "${list[@]}" is an error;
// elsewhere PLATYPUS_TEST_BASH can name one.
func TestReleaseScript(t *testing.T) {
	for name, c := range map[string]struct {
		args, env []string
		released  string // the versions that are public before
		want      []string
		not       []string
		fails     string
	}{
		"release": {args: []string{"v2.0.0"}, released: "v1.0.0",
			want: []string{"buildx build --platform linux/amd64,linux/arm64 --push", "platypus-server:latest", "gh release upload v2.0.0", "helm push", "gh release edit v2.0.0 --repo WangYihang/Platypus --draft=false --latest=true"}, not: []string{"--load", "--snapshot"}},
		"repair of an older version": {args: []string{"v2.0.0"}, released: "v3.0.0",
			want: []string{"--push", "--draft=false --latest=false"}, not: []string{":latest"}},
		"snapshot": {args: []string{"--snapshot", "v2.0.0"},
			want: []string{"goreleaser release --clean --release-notes build/release/notes.md --snapshot", "buildx build --load"}, not: []string{"gh ", "helm push", "--push"}},
		"snapshot without a name, images and network": {args: []string{"--snapshot"}, env: []string{"SKIP_IMAGES=1", "OFFLINE=1"},
			want: []string{"goreleaser release"}, not: []string{"gh ", "helm push", "docker"}},
		"key as value": {args: []string{"v2.0.0"}, env: []string{"RELEASE_SIGNING_KEY=hidden-key"}, fails: "has to be the path of a file",
			not: []string{"goreleaser", "hidden-key"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newReleaseScript(t, c.released)
			out, err := s.run(c.env, s.bash, append([]string{"scripts/release.sh"}, c.args...)...)
			if (err != nil) != (c.fails != "") || !strings.Contains(out, c.fails) || strings.Contains(out, "hidden-key") {
				t.Fatalf("%v\n%s", err, out)
			}
			log, _ := os.ReadFile(s.log)
			for _, text := range c.want {
				if !strings.Contains(string(log), text) {
					t.Errorf("no %q in\n%s", text, log)
				}
			}
			for _, text := range c.not {
				if strings.Contains(string(log), text) {
					t.Errorf("%q in\n%s", text, log)
				}
			}
			tagged, _ := s.run(nil, "git", "--git-dir", s.origin, "tag", "-l", "sdk/*")
			if want := c.fails == "" && !slices.Contains(c.args, "--snapshot"); (tagged != "") != want {
				t.Errorf("tag of the Go client: %q", tagged)
			}
		})
	}
}

type releaseScript struct {
	t                           *testing.T
	dir, bin, origin, log, bash string
}

func newReleaseScript(t *testing.T, released string) releaseScript {
	t.Helper()
	top := t.TempDir()
	s := releaseScript{t, top + "/clone", top + "/bin", top + "/origin.git", top + "/log", os.Getenv("PLATYPUS_TEST_BASH")}
	if s.bash == "" {
		s.bash = "bash"
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The real ones, none of which reaches anything by itself.
	write(s.bin+"/.keep", "")
	for _, name := range []string{"bash", "sh", "git", "sed", "perl", "grep", "tr", "cut", "cat", "mkdir", "rm", "dirname", "basename", "env", "cmp"} {
		path, err := systemProgram(name)
		if err != nil {
			t.Skipf("no %s here", name)
		}
		if err := os.Symlink(path, filepath.Join(s.bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	stub := func(name, body string) {
		write(name, "#!/bin/sh\necho \""+filepath.Base(name)+" $*\" >>"+s.log+"\n"+body)
	}
	stub(s.bin+"/goreleaser", "mkdir -p dist\n")
	stub(s.bin+"/cargo", "")
	stub(s.bin+"/helm", "")
	stub(s.bin+"/docker", `[ "$1" != create ] || echo container`+"\n")
	stub(s.bin+"/gh", `case "$*" in "auth token") echo token ;; *releases/tags/*) exit 1 ;; *"per_page"*) echo `+released+" ;; esac\n")
	stub(s.bin+"/go", `case "$*" in *" latest "*) read -r tag; [ "$tag" = v1.0.0 ] && echo true || echo false ;;
*" describe "*) echo '{}' >build/release/release.json ;;
*" keygen "*) echo key >build/release-snapshot/signing.pub ;; esac
`)
	stub(s.dir+"/scripts/task", "[ -z \"${OFFLINE:-}\" ]\n")
	stub(s.dir+"/deploy/helm/deps.sh", "")
	stub(s.dir+"/deploy/helm/sync-grafana.sh", "")
	script, err := os.ReadFile("../release.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"scripts/release.sh": string(script), ".gitignore": "build/\ndist/\n*.secret\n*.xdb\n", "go.mod": "module x\n\ntoolchain go1.0\n",
		"scripts/release-signing.pub": "key\n", "scripts/.release-signing.secret": "key\n", "scripts/secure-from": "v1.0.0\n",
		"deploy/helm/platypus/Chart.yaml": "appVersion: v2.0.0\n", "docs/whats-new.md": "# New\n\nv2.0.0\n",
		"website/data/docs.yaml": "{ tag: v2.0.0, }\n", "internal/ipinfo/data/README": "",
	} {
		write(s.dir+"/"+name, text)
	}
	for _, args := range [][]string{{"init", "-q"}, {"init", "-q", "--bare", s.origin}, {"remote", "add", "origin", s.origin}, {"add", "."},
		{"commit", "-q", "-m", "release"}, {"tag", "-a", "v2.0.0", "-m", "v2.0.0"}, {"push", "-q", "origin", "v2.0.0"}} {
		if out, err := s.run(nil, filepath.Join(s.bin, "git"), args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return s
}

// systemProgram prefers the program of the system to a wrapper in the PATH, which
// may need more than the links here.
func systemProgram(name string) (string, error) {
	for _, dir := range []string{"/bin/", "/usr/bin/"} {
		if _, err := os.Stat(dir + name); err == nil {
			return dir + name, nil
		}
	}
	return exec.LookPath(name)
}

func (s releaseScript) run(env []string, name string, args ...string) (string, error) {
	if !strings.Contains(name, "/") {
		name = filepath.Join(s.bin, name)
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = s.dir
	cmd.Env = append([]string{"PATH=" + s.bin, "HOME=" + s.dir, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com"}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
