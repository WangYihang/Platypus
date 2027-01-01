package main

import (
	"strings"
	"testing"
)

// TestEachCheckRefuses: one thing is wrong, it is named with what to do, and
// nothing starts.
func TestEachCheckRefuses(t *testing.T) {
	t.Parallel()
	login := func(token string) func(*world) {
		return func(w *world) {
			w.write(w.home+"/.docker/config.json", `{"auths":{"ghcr.io":{"auth":"`+token+`"}}}`)
		}
	}
	file := func(name, text string) func(*world) {
		return func(w *world) {
			w.write(w.root+"/"+name, text)
			w.commit("other")
		}
	}
	for name, c := range map[string]struct {
		change func(*world)
		texts  []string
	}{
		"not clean":           {func(w *world) { w.write(w.root+"/new", "") }, []string{"not clean: new", "git stash"}},
		"website half made":   {func(w *world) { w.write(w.root+"/"+savedRelease, "x") }, []string{"not clean: website/data/release.json"}},
		"version not named":   {file("deploy/helm/platypus/Chart.yaml", "appVersion: v2.13.0\n"), []string{"not named v2.14.0 yet: deploy/helm/platypus/Chart.yaml", "scripts/set-release.sh v2.14.0"}},
		"changelog old":       {file("CHANGELOG.md", "## v2.14.0 (2026-12-30)\n"), []string{"is of 2026-12-30", "write 2027-01-02"}},
		"changelog tomorrow":  {file("CHANGELOG.md", "## v2.14.0 (2027-01-03)\n"), []string{"is of 2027-01-03"}},
		"changelog not named": {file("CHANGELOG.md", "## Unreleased\n"), []string{`has no "## v2.14.0 (date)"`}},
		"main went on": {func(w *world) {
			w.git(w.root, "push", "-q", "origin", "HEAD~1:refs/heads/x")
			w.git(w.root, "checkout", "-q", "-b", "x", "HEAD~1")
			w.write(w.root+"/fix", "")
			w.commit("a fix on main")
			w.git(w.root, "push", "-q", "origin", "x:main")
			w.git(w.root, "checkout", "-q", "main")
		}, []string{"main on GitHub has commits", "git merge origin/main"}},
		"tag here elsewhere":      {func(w *world) { w.git(w.root, "tag", v, "HEAD~1") }, []string{"is not on HEAD", "git tag -d v2.14.0"}},
		"tag on GitHub elsewhere": {func(w *world) { w.git(w.root, "push", "-q", "origin", "HEAD~1:refs/tags/"+v) }, []string{"HEAD is another commit", "git checkout v2.14.0"}},
		"two tags": {func(w *world) {
			w.git(w.root, "push", "-q", "origin", "HEAD:refs/tags/"+v)
			w.git(w.root, "tag", "-a", v, "-m", "another")
		}, []string{"here is another one than on GitHub"}},
		"tag of Go elsewhere": {func(w *world) { w.git(w.root, "push", "-q", "origin", "HEAD~1:refs/tags/sdk/go/"+v) }, []string{"Go never forgets"}},
		"origin": {func(w *world) {
			w.git(w.root, "remote", "set-url", "--push", "origin", "https://me:secret@github.com/someone/Platypus.git")
		}, []string{"origin is github.com/someone/platypus, not WangYihang/Platypus"}},
		"may not push":       {func(w *world) { w.noPush = true }, []string{"git may not push to main"}},
		"disk":               {func(w *world) { w.env["full"] = "1" }, []string{"GB are free here"}},
		"key":                {func(w *world) { w.broken["go run ./scripts/release_tool check"] = true }, []string{"signing key does not fit"}},
		"key as value":       {func(w *world) { w.env["RELEASE_SIGNING_KEY"] = "-----BEGIN secret" }, []string{"signing key is not there", "the path of the file"}},
		"key is a folder":    {func(w *world) { w.env["RELEASE_SIGNING_KEY"] = w.home }, []string{"signing key is not there"}},
		"gh scope":           {func(w *world) { w.env["gh scopes"] = "gist, public_repo" }, []string{"no scope repo"}},
		"immutable":          {func(w *world) { w.env["immutable"] = "true" }, []string{"release immutability is on"}},
		"no login":           {login(""), []string{"docker has no login for ghcr.io", "helm has no login for ghcr.io", "write:packages"}},
		"only reads":         {login("b3duZXI6cmVhZGVy"), []string{"the token of docker for ghcr.io may not write packages"}}, // owner:reader
		"expired":            {login("b3duZXI6b2xk"), []string{"has expired or was deleted"}},                                 // owner:old
		"npm registry":       {func(w *world) { w.env["npm registry"] = "https://mirror.example/\n" }, []string{"npm uses the registry https://mirror.example/"}},
		"npm login":          {func(w *world) { w.npmUser = "" }, []string{"npm is not logged in"}},
		"npm stranger":       {func(w *world) { w.npmUser = "other" }, []string{"npm is logged in as other, who may not publish", "as owner"}},
		"PyPI has it":        {func(w *world) { w.pypi["x"] = []byte("x") }, []string{"PyPI has platypus-client 2.14.0 already", "next version"}},
		"npm has it":         {func(w *world) { w.npm["2.14.0"] = []byte("x") }, []string{"npm has platypus-client 2.14.0 already"}},
		"PyPI has a fault":   {func(w *world) { w.down = "/pypi.org/" }, []string{"PyPI does not answer", "HTTP 503"}},
		"npm has a fault":    {func(w *world) { w.down = "/npm/" }, []string{"npm does not answer", "HTTP 503"}},
		"GitHub has a fault": {func(w *world) { w.broken["gh api repos/WangYihang/Platypus/releases?"] = true }, []string{"GitHub or git:"}},
		"git has a fault":    {func(w *world) { w.broken["git ls-remote"] = true }, []string{"GitHub or git:"}},
		"token in origin": {func(w *world) {
			w.git(w.root, "remote", "set-url", "--push", "origin", "https://ghp_secret@github.com/WangYihang/Platypus")
		}, []string{"has a token or password in it"}},
		"network is off": {func(w *world) { w.web.Close() }, []string{"PyPI does not answer", "npm does not answer"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			c.change(w)
			w.refused("all", c.texts...)
			w.refused("check", c.texts...)
			for _, c := range w.commands {
				if c.effect != reads {
					t.Errorf("ran %s", c)
				}
			}
			if strings.Contains(w.out.String(), "secret") {
				t.Errorf("a login is on the screen\n%s", &w.out)
			}
		})
	}
	for _, tool := range []string{"gh", "cargo", "goreleaser", "helm", "docker info", "docker buildx", "pnpm", "node", "npm", "python3", "java", "perl"} {
		t.Run("without "+tool, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.broken[tool] = true
			w.refused("all", "`"+tool, "does not work")
		})
	}
}

func TestAllProblemsAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.root+"/new", "")
	w.npmUser, w.nobody, w.broken["cargo"] = "", true, true
	w.refused("all", "not clean", "npm is not logged in", "`cargo", "nobody can type", "4 problems")
}

// The login may be in a key store, as with Docker Desktop.
func TestKeyStore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.write(w.home+"/.docker/config.json", `{"auths":{"ghcr.io":{}},"credsStore":"osxkeychain"}`)
	w.keyStore = `{"Username":"owner","Secret":"packages"}`
	w.good("check")
	w.keyStore = `{"Username":"owner","Secret":"reader"}`
	w.refused("check", "may not write packages")
}

func TestVersions(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "2.14.0", "v2.14", "v2.14.0-dev", "v2.14.0+1", "v2.14.0; ls", "--help", "v2.14.0\n"} {
		if _, err := newRelease(bad, "", outside{}); err == nil {
			t.Errorf("%q is a version", bad)
		}
	}
	for bare, want := range map[string]string{"2.14.0": "2.14.0", "2.14.0-rc.1": "2.14.0rc1", "2.14.0-beta.2": "2.14.0b2"} {
		if got := pythonVersion(bare); got != want {
			t.Errorf("%s in Python: %s", bare, got)
		}
	}
	for _, c := range []struct{ version, other, want string }{
		{"v2.14.0", "v2.13.0", "latest"}, {"v2.14.0", "v2.15.0-rc.1", "latest"}, {"v2.13.1", "v2.14.0", "release-2.13"}, {"v2.14.0-rc.1", "v2.13.0", "next"},
	} {
		if got := npmTag(c.version, []string{c.other}); got != c.want {
			t.Errorf("%s beside %s: %s", c.version, c.other, got)
		}
	}
	for _, url := range []string{"https://github.com/WangYihang/Platypus", "git@github.com:WangYihang/Platypus.git", "ssh://git@github.com/wangyihang/platypus", "https://x:y@github.com/WangYihang/Platypus.git"} {
		if got := repositoryOf(url); got != "github.com/wangyihang/platypus" {
			t.Errorf("%s is %s", url, got)
		}
	}
	for _, url := range []string{"https://github.com.example/WangYihang/Platypus", "https://example/github.com/wangyihang/platypus"} {
		if got := repositoryOf(url); got == "github.com/wangyihang/platypus" {
			t.Errorf("%s is taken for the repository", url)
		}
	}
}

func TestWhatAStrangerSees(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*world)
		text   string
	}{
		"private images":   {func(w *world) { w.private = true }, "Change visibility"},
		"another image":    {func(w *world) { w.images["agent:latest"] = digestOf("other") }, "something else pushed it"},
		"no chart":         {func(w *world) { w.charts = map[string]bool{} }, "chart"},
		"another script":   {func(w *world) { w.otherInstall = true }, "another install.sh than its tag"},
		"another key":      {func(w *world) { w.key[0]++ }, "signature"},
		"does not install": {func(w *world) { w.broken["sh"] = true }, "install.sh on this machine"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.broken["pnpm build"] = true
			_, _ = w.run("all", false)
			w.broken = map[string]bool{}
			c.change(w)
			w.refused("verify", c.text)
			if err, _ := w.run("website", false); err == nil || !strings.Contains(w.out.String(), c.text) || strings.Contains(w.out.String(), "$ pnpm") {
				t.Errorf("the website went on\n%s", &w.out)
			}
		})
	}
}
