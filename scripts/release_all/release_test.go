package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// whole checks that everything is public, once and right.
func (w *world) whole() {
	w.t.Helper()
	commit := w.git(w.root, "rev-parse", v+"^{commit}")
	for what, ok := range map[string]bool{
		"the release is public":  w.public && !w.draft,
		"images":                 len(w.images) == 4,
		"chart":                  w.charts["2.14.0"],
		"tag":                    w.git(w.origin, "rev-parse", v+"^{commit}") == commit,
		"tag of the Go client":   w.ref("refs/tags/sdk/go/"+v) == commit,
		"website":                strings.Contains(w.git(w.origin, "show", "main:"+savedRelease), v) && strings.Contains(w.git(w.origin, "show", "main:"+savedSince), v),
		"one commit for it":      w.git(w.origin, "rev-list", "--count", v+"..main") == "1",
		"PyPI":                   len(w.pypi) == 2,
		"npm":                    w.npm["2.14.0"] != nil && w.npmTags["latest"] == "2.14.0",
		"HEAD is main on GitHub": w.ref(mainRef) == w.git(w.root, "rev-parse", "HEAD"),
		"clean":                  w.git(w.root, "status", "--porcelain") == "",
	} {
		if !ok {
			w.t.Errorf("not so: %s", what)
		}
	}
}

// rules are true of every run, whatever happened in it.
func (w *world) rules() {
	w.t.Helper()
	for _, c := range w.commands {
		line := c.String()
		if strings.Contains(line, goodToken) || strings.Contains(strings.Join(c.env, " ")+c.stdin, goodToken) {
			w.t.Errorf("the token is in %s", line)
		}
		if c.token != "" && c.args[0] != clientsDir+"/uv/bin/uv" {
			w.t.Errorf("%s got the token", line)
		}
		push := strings.HasPrefix(line, "git push") && !slices.Contains(c.args, "--dry-run")
		if outside := push || strings.Contains(line, " publish ") || strings.HasPrefix(line, "scripts/release.sh v"); outside != (c.effect == publishes) {
			w.t.Errorf("effect %d of %s", c.effect, line)
		}
		if push && (strings.Contains(line, "--force") || strings.Contains(line, " +")) {
			w.t.Errorf("forced: %s", line)
		}
	}
	if strings.Contains(w.out.String(), goodToken) {
		w.t.Errorf("the token is on the screen")
	}
}

func TestEverything(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.good("all")
	w.whole()
	w.rules()
	// In this order: what a person has to wait for comes last.
	order := []string{"scripts/release.sh --snapshot", "git tag -a", "git push origin refs/tags/" + v, "scripts/release.sh " + v, "pnpm build", "git push origin HEAD:refs/heads/main", "uv publish", "npm publish"}
	all := strings.Join(w.steps, "\n")
	for _, part := range order {
		_, rest, ok := strings.Cut(all, part)
		if !ok {
			t.Fatalf("no %q after the one before in\n%s", part, strings.Join(w.steps, "\n"))
		}
		all = rest
	}
	// And once more: nothing is left to do, so nobody is asked.
	w.typed, w.secret = nil, ""
	before := w.snapshot()
	w.good("all")
	if w.snapshot() != before || strings.Count(w.out.String(), string(already)) < 5 {
		t.Errorf("the second run did something\n%s", &w.out)
	}
}

// TestAfterAnyFault breaks a run off at each call to the outside, and starts
// the same command again.
func TestAfterAnyFault(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.good("all")
	commands := map[string]command{}
	for _, c := range w.commands {
		commands[c.String()] = c
	}
	for i, name := range w.steps {
		faults := []fault{{at: i + 1}}
		// What only reads has no effect that could be half done.
		if c, isCommand := commands[name]; isCommand && c.effect != reads || strings.HasPrefix(name, "release.sh:") || strings.HasPrefix(name, "PyPI gets") {
			faults = append(faults, fault{at: i + 1, kill: true}, fault{at: i + 1, late: true}, fault{at: i + 1, late: true, kill: true})
		}
		for _, f := range faults {
			t.Run(fmt.Sprintf("%d kill=%t late=%t", f.at, f.kill, f.late), func(t *testing.T) {
				t.Parallel()
				w := newWorld(t)
				w.fault = f
				untouched := w.snapshot()
				err, killed := w.run("all", false)
				w.rules()
				if killed != f.kill {
					t.Fatalf("killed: %t", killed)
				}
				if !w.public && (len(w.pypi) > 0 || w.npm["2.14.0"] != nil || w.git(w.origin, "log", "-1", "--format=%s", "main") != "before") {
					t.Errorf("the rest went on without the release")
				}
				if _, built := os.Stat(w.root + "/build"); built != nil && w.snapshot() == untouched && w.git(w.root, "tag") == "" {
					if err == nil && !killed {
						t.Errorf("the fault at %q was not noticed\n%s", name, &w.out)
					}
					return // the next run begins like the first, as in TestEverything
				}
				first := w.out.String()
				w.fault = fault{}
				if err2, _ := w.run("all", false); err2 != nil {
					t.Fatalf("at %q: %v\nFIRST RUN: %v\n%s\nSECOND RUN\n%s", name, err2, err, first, &w.out)
				}
				w.rules()
				w.whole()
			})
		}
	}
}

func TestAFaultHoldsBackOnlyWhatNeedsIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		broken                     string
		public, website, pypi, npm bool
	}{
		{"scripts/release.sh --snapshot", false, false, false, false},
		{"git push origin refs/tags", false, false, false, false},
		{"scripts/release.sh v", false, false, false, false},
		{"docker run", true, false, false, false},
		{"pnpm build", true, false, true, true},
		{clientsDir + "/uv/bin/uv publish", true, true, false, true},
		{"npm publish", true, true, true, false},
	} {
		t.Run(c.broken, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.broken[c.broken] = true
			if err, _ := w.run("all", false); err == nil {
				t.Errorf("no error\n%s", &w.out)
			}
			w.rules()
			website := strings.Contains(w.git(w.origin, "show", "main:"+savedRelease), v)
			if got := []bool{w.public, website, len(w.pypi) == 2, w.npm["2.14.0"] != nil}; !slices.Equal(got, []bool{c.public, c.website, c.pypi, c.npm}) {
				t.Errorf("release, website, PyPI, npm: %v\n%s", got, &w.out)
			}
			w.broken = map[string]bool{}
			w.good("all")
			w.whole()
		})
	}
}

func TestDryRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.typed, w.secret, w.nobody = nil, "", true
	before, files := w.snapshot(), w.git(w.root, "status", "--porcelain", "--ignored")
	if err, _ := w.run("all", true); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	if w.snapshot() != before || w.git(w.root, "tag") != "" || w.git(w.root, "status", "--porcelain", "--ignored") != files {
		t.Errorf("a dry run did something")
	}
	for _, c := range w.commands {
		if c.effect != reads {
			t.Errorf("ran: %s", c)
		}
	}
	for _, text := range []string{"$ scripts/release.sh --snapshot v2.14.0", "$ scripts/release.sh v2.14.0", "$ git push origin refs/tags/v2.14.0", "$ git push origin HEAD:refs/heads/main", "uv publish --no-config", "$ npm publish ./"} {
		if !strings.Contains(w.out.String(), text) {
			t.Errorf("no %q in\n%s", text, &w.out)
		}
	}
	// With problems it names them, shows the rest, and ends with an error.
	w.npmUser = ""
	if err, _ := w.run("all", true); err == nil || !strings.Contains(w.out.String(), "npm is not logged in") || !strings.Contains(w.out.String(), "$ npm publish ./") {
		t.Errorf("%v\n%s", err, &w.out)
	}
}

func TestParts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.refused("clients", "is not released yet", "release:all")
	w.refused("website", "is not released yet")
	w.broken[clientsDir+"/uv/bin/uv publish"], w.broken["npm publish"], w.broken["pnpm build"] = true, true, true
	_, _ = w.run("all", false)
	w.broken = map[string]bool{}
	w.good("verify")
	w.good("check")
	w.good("clients")
	if len(w.pypi) != 2 || w.npm["2.14.0"] == nil || w.git(w.origin, "log", "-1", "--format=%s", "main") != "before" {
		t.Errorf("clients\n%s", &w.out)
	}
	if !strings.Contains(w.out.String(), "delete the token of PyPI") {
		t.Errorf("clients say nothing of the token\n%s", &w.out)
	}
	w.good("website")
	if strings.Contains(w.out.String(), "By hand") {
		t.Errorf("the website asked for no token\n%s", &w.out)
	}
	w.whole()
}

func TestTheStop(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*world)
		text   string
	}{
		"another version": {func(w *world) { w.typed = []string{"v2.13.0", "yes", "y"} }, "was not typed"},
		"no answer":       {func(w *world) { w.typed = nil }, "Nothing of this run is public"},
		"no terminal":     {func(w *world) { w.nobody = true }, "nobody can type here"},
		"not a token":     {func(w *world) { w.secret = "password" }, "no token for PyPI"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			c.change(w)
			w.refused("all", c.text)
			w.rules()
		})
	}
	t.Run("a mistake in typing", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.typed = []string{"2.14.0", v}
		w.good("all")
		w.whole()
	})
	t.Run("PyPI for another day", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.secret = ""
		if err, _ := w.run("all", false); err == nil || !strings.Contains(w.out.String(), "no token was given") || w.npm["2.14.0"] == nil {
			t.Errorf("%v\n%s", err, &w.out)
		}
		w.secret = goodToken
		w.good("clients")
		w.whole()
	})
	t.Run("a change while it waits", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		r, err := newRelease(v, w.root, w.outside())
		if err != nil {
			t.Fatal(err)
		}
		r.terminal = meanwhile{w, func() { w.write(w.root+"/scripts/release.sh", "other") }}
		if err := r.run(t.Context(), "all"); err == nil || !strings.Contains(err.Error(), "scripts/release.sh has changed") || w.ref("refs/tags") != "" {
			t.Errorf("%v\n%s", err, &w.out)
		}
	})
}

type meanwhile struct {
	*world
	do func()
}

func (m meanwhile) Secret(context.Context, string) (string, error) { m.do(); return goodToken, nil }

func TestLoginOfNPMEnds(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	r, err := newRelease(v, w.root, w.outside())
	if err != nil {
		t.Fatal(err)
	}
	r.terminal = meanwhile{w, func() { w.npmUser = "" }}
	if err := r.run(t.Context(), "all"); err != nil {
		t.Fatalf("%v\n%s", err, &w.out)
	}
	w.whole()
}

// A release that is not the newest leaves main, the website and latest alone.
func TestRepairOfAnOlderVersion(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.releases = append(w.releases, "v2.15.0")
	w.npm["2.15.0"] = []byte("newer")
	main := w.ref(mainRef)
	w.good("all")
	if w.ref(mainRef) != main || w.npmTags["latest"] != "" || w.npmTags["release-2.14"] != "2.14.0" || w.images["server:latest"] != "" {
		t.Errorf("%v %v\n%s", w.npmTags, w.images, &w.out)
	}
}

func TestOtherContent(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*world){
		"PyPI":            func(w *world) { w.pypi["platypus_client-2.14.0.tar.gz"] = tarOf(w.outside().now(), "other") },
		"a file too many": func(w *world) { w.pypi["platypus_client-2.14.0-cp313-none-any.whl"] = []byte("other") },
		"npm":             func(w *world) { w.npm["2.14.0"] = tarOf(w.outside().now(), "other") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.broken[clientsDir+"/uv/bin/uv publish"], w.broken["npm publish"] = true, true
			_, _ = w.run("all", false)
			w.broken = map[string]bool{}
			change(w)
			w.refused("all", "with other content")
			w.refused("clients", "with other content")
		})
	}
}

func TestProductionIsOutOfReach(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("production() gave a test the real registries")
		}
	}()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	production(dir)
}

func TestTheTestServerIsTheOnlyOne(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, url := range []string{"https://pypi.org/", "https://registry.npmjs.org/", "https://ghcr.io/", "https://github.com/"} {
		if resp, err := w.outside().http.Get(url); err == nil || !strings.Contains(err.Error(), "a test wanted to reach") {
			t.Errorf("%s: %v %v", url, resp, err)
		}
	}
	if _, err := w.start(t.Context(), command{args: []string{"git", "ls-remote", "https://github.com/WangYihang/Platypus"}}); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("git: %v", err)
	}
	if _, err := w.start(t.Context(), command{args: []string{"curl", "https://pypi.org"}}); err == nil {
		t.Error("curl ran")
	}
}

// No answer is not "not published": a run that goes on later stops and says so.
func TestNoAnswerWhenItGoesOn(t *testing.T) {
	t.Parallel()
	for _, down := range []string{"/pypi.org/", "/npm/"} {
		w := newWorld(t)
		w.broken["pnpm build"] = true
		_, _ = w.run("all", false)
		w.broken, w.down = map[string]bool{}, down
		w.refused("all", "does not answer", "HTTP 503")
		w.down = ""
		w.good("all")
		w.whole()
	}
}

// Registries show a new version late, also when the answer to the upload was lost.
func TestRegistriesAreLate(t *testing.T) {
	t.Parallel()
	for _, program := range []string{clientsDir + "/uv/bin/uv publish", "npm publish"} {
		for _, lost := range []bool{false, true} {
			w := newWorld(t)
			o := w.outside()
			o.start = func(ctx context.Context, c command) (string, error) {
				out, err := w.start(ctx, c)
				if strings.HasPrefix(strings.Join(c.args, " "), program) {
					if w.late = 4; lost {
						err = errors.New("the answer was lost")
					}
				}
				return out, err
			}
			r, err := newRelease(v, w.root, o)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.run(t.Context(), "all"); err != nil {
				t.Errorf("%s, lost %t: %v\n%s", program, lost, err, &w.out)
			}
			w.whole()
		}
	}
}
