package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests cannot reach PyPI, npm, ghcr.io or GitHub, for these reasons:
//
//   - production, the only code that names their addresses, panics in a test;
//   - a command does not start: world.start answers it here, and fails for one
//     it does not know. Only git, tar, mkdir and rm are real, and git gets an
//     environment without logins that allows no protocol but files;
//   - a request can only be dialled to the test server, see newWorld;
//   - origin is a bare repository in the temporary folder of the test.

const (
	v         = "v2.14.0"
	goodToken = "pypi-good"
)

// errKilled stands for the end of the process at that moment.
var errKilled = errors.New("killed")

// A fault happens at one of the calls to the outside.
type fault struct {
	at   int
	kill bool // the process ends; otherwise it gets an error
	late bool // what the call does has happened, and only the answer is lost
}

type world struct {
	t        *testing.T
	root     string // the clone
	home     string
	origin   string
	web      *httptest.Server
	key      ed25519.PrivateKey
	out      bytes.Buffer
	commands []command
	env      map[string]string

	// The public side.
	draft, public, otherInstall bool
	releases                    []string
	images                      map[string]string // name:tag → digest
	charts                      map[string]bool
	pypi                        map[string][]byte
	npm                         map[string][]byte
	npmTags                     map[string]string
	npmOwners                   []string
	private                     bool   // the images
	down                        string // what begins with this answers 503
	late                        int    // so many more answers of the registries are old

	// The machine of the maintainer.
	broken    map[string]bool // commands that fail, by how they begin
	npmUser   string
	noPush    bool
	typed     []string // what is typed at the lines
	secret    string
	nobody    bool
	builds    int
	clientSrc string // what is in the packages
	keyStore  string // the answer of docker-credential-osxkeychain

	calls int
	steps []string // what calls were, for the message of a failed test
	fault fault
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{
		t: t, root: dir + "/clone", home: dir + "/home", origin: dir + "/origin.git", key: key,
		releases: []string{"v2.13.0", "v2.9.0"}, images: map[string]string{}, charts: map[string]bool{},
		pypi: map[string][]byte{}, npm: map[string][]byte{"2.1.0": []byte("old")}, npmTags: map[string]string{},
		npmOwners: []string{"owner"}, npmUser: "owner", broken: map[string]bool{},
		typed: []string{v}, secret: goodToken, clientSrc: "code",
	}
	w.env = map[string]string{"HOME": w.home}
	w.web = httptest.NewServer(http.HandlerFunc(w.serve))
	t.Cleanup(w.web.Close)
	w.write(w.home+"/.docker/config.json", `{"auths":{"ghcr.io":{"auth":"`+base64.StdEncoding.EncodeToString([]byte("owner:packages"))+`"}}}`)
	w.env["RELEASE_SIGNING_KEY"] = w.home + "/key"
	w.write(w.home+"/key", "a key")
	w.git(dir, "init", "-q", "--bare", "-b", "main", w.origin)
	w.git(dir, "clone", "-q", w.origin, w.root)
	w.git(w.root, "checkout", "-q", "-b", "main")
	w.write(w.root+"/README.md", "v2.13.0\n")
	w.write(w.root+"/"+savedRelease, `{"tag":"v2.13.0"}`)
	w.write(w.root+"/"+savedSince, "v2.13.0")
	w.commit("before")
	w.git(w.root, "push", "-q", "origin", "main")
	for name, text := range map[string]string{
		".gitignore":                      "build/\n",
		"CHANGELOG.md":                    "# Changelog\n\n## v2.14.0 (2027-01-02)\n",
		"deploy/helm/platypus/Chart.yaml": "version: 2.14.0\nappVersion: v2.14.0\n",
		"docs/whats-new.md":               "What v2.14.0 has\n",
		"scripts/install.sh":              "#!/bin/sh\n",
		"scripts/release.sh":              "#!/bin/sh\n",
		"scripts/release-signing.pub":     base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)) + "\n",
		"scripts/secure-from":             "v2.10.0\n",
		"website/data/docs.yaml":          "  - { id: v2.14, tag: v2.14.0, label: 2.14.0 }\n",
		"website/site.config.ts":          "export const RELEASE = \"v2.14.0\";\n",
	} {
		w.write(w.root+"/"+name, text)
	}
	w.commit("chore(release): v2.14.0")
	return w
}

func (w *world) write(name, text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// safeEnv is that of the real programs: no login, no settings, only files.
func (w *world) safeEnv() []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + w.home, "GIT_ALLOW_PROTOCOL=file", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com",
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com"}
}

func (w *world) git(dir string, args ...string) string {
	w.t.Helper()
	out, err := start(context.Background(), dir, w.safeEnv(), command{args: append([]string{"git"}, args...)})
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func (w *world) commit(subject string) {
	w.t.Helper()
	w.git(w.root, "add", "-A")
	w.git(w.root, "commit", "-q", "-m", subject)
}

// At the remote.
func (w *world) ref(name string) string {
	w.t.Helper()
	return w.git(w.origin, "for-each-ref", "--format=%(objectname)", name)
}

// run is one start of the command. killed says that the fault ended it.
func (w *world) run(what string, dry bool) (err error, killed bool) {
	w.t.Helper()
	defer func() {
		if p := recover(); p != nil {
			if p != errKilled { //nolint:errorlint // the value itself
				panic(p)
			}
			killed = true
		}
	}()
	w.calls, w.steps, w.commands = 0, nil, nil
	w.out.Reset()
	r, err := newRelease(v, w.root, w.outside())
	if err != nil {
		return err, false
	}
	r.dry = dry
	return r.run(context.Background(), what), false
}

// good runs it and wants no error.
func (w *world) good(what string) {
	w.t.Helper()
	if err, _ := w.run(what, false); err != nil {
		w.t.Fatalf("%v\n%s", err, &w.out)
	}
}

// refused wants an error, each of these texts on the screen or in it, and that
// nothing was published by the run.
func (w *world) refused(what string, texts ...string) {
	w.t.Helper()
	before := w.snapshot()
	err, _ := w.run(what, false)
	if err == nil {
		w.t.Fatalf("it went on\n%s", &w.out)
	}
	for _, text := range texts {
		if !strings.Contains(w.out.String()+err.Error(), text) {
			w.t.Errorf("no %q in\n%s\n%v", text, &w.out, err)
		}
	}
	if after := w.snapshot(); after != before {
		w.t.Errorf("something was published:\n%s\nbefore:\n%s", after, before)
	}
}

// snapshot is all that the public sees.
func (w *world) snapshot() string {
	return fmt.Sprint(w.git(w.origin, "for-each-ref"), w.draft, w.public, w.images, w.charts, w.npm, w.pypi, w.npmTags)
}

func (w *world) outside() outside {
	address := strings.TrimPrefix(w.web.URL, "http://")
	dialer := &net.Dialer{}
	transport := &http.Transport{DialContext: func(ctx context.Context, network, to string) (net.Conn, error) {
		if to != address {
			return nil, fmt.Errorf("a test wanted to reach %s", to)
		}
		return dialer.DialContext(ctx, network, to)
	}}
	w.t.Cleanup(transport.CloseIdleConnections)
	room := uint64(0)
	if w.env["full"] != "" {
		room = 1 << 62
	}
	return outside{
		room:     room,
		start:    w.start,
		http:     &http.Client{Transport: asked{w, transport}},
		terminal: w,
		getenv:   func(name string) string { return w.env[name] },
		now:      func() time.Time { return time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC) },
		pause:    func(context.Context, time.Duration) {},
		out:      &w.out,
		at: places{origins: []string{w.origin}, github: w.web.URL, api: w.web.URL + "/api", ghcr: w.web.URL + "/ghcr",
			pypi: w.web.URL + "/pypi.org", pypiUpload: "https://upload.example/legacy/", npm: w.web.URL + "/npm/"},
	}
}

// call counts one call to the outside, and has the fault happen at its turn.
func (w *world) call(name string, effect func() error) error {
	w.calls++
	w.steps = append(w.steps, name)
	now := w.calls == w.fault.at
	if !now || w.fault.late {
		if err := effect(); err != nil || !now {
			return err
		}
	}
	if w.fault.kill {
		panic(errKilled)
	}
	return errors.New("a fault of the test")
}

type asked struct {
	w    *world
	next http.RoundTripper
}

func (a asked) RoundTrip(req *http.Request) (resp *http.Response, err error) {
	failure := a.w.call("GET "+req.URL.Path, func() error {
		resp, err = a.next.RoundTrip(req)
		return err
	})
	return resp, failure
}

func (w *world) Present() bool { return !w.nobody }

func (w *world) Line(context.Context, string) (string, error) {
	if len(w.typed) == 0 {
		return "", errors.New("nobody types")
	}
	line := w.typed[0]
	if len(w.typed) > 1 {
		w.typed = w.typed[1:]
	}
	return line, nil
}

func (w *world) Secret(context.Context, string) (string, error) { return w.secret, nil }

// start stands for every program.
func (w *world) start(ctx context.Context, c command) (out string, err error) {
	w.commands = append(w.commands, c)
	err = w.call(c.String(), func() error {
		out, err = w.program(ctx, c)
		return err
	})
	return out, err
}

func (w *world) program(ctx context.Context, c command) (string, error) {
	line := strings.Join(c.args, " ")
	for begin := range w.broken {
		if strings.HasPrefix(line, begin) {
			return "", fmt.Errorf("%s: broken", begin)
		}
	}
	switch name := filepath.Base(c.args[0]); name {
	case "git", "tar", "mkdir", "rm":
		if w.noPush && strings.HasPrefix(line, "git push") {
			return "", errors.New("permission denied")
		}
		if !slices.Contains(c.args, "-C") || name == "tar" {
			c.screen = false
			return start(ctx, w.root, w.safeEnv(), c)
		}
	case "release.sh":
		if c.args[1] == "--snapshot" {
			return "", nil
		}
		return "", w.releaseScript(c.args[1])
	case "pnpm":
		return "", w.pnpm(c.args[1])
	case "task":
		if c.args[1] == "build" {
			w.buildClients(filepath.Join(w.root, c.dir, "build"))
		}
		return "", nil
	case "uv":
		if c.args[1] == "publish" {
			return "", w.upload(c)
		}
		return "uv 0", nil
	case "npm":
		return w.npmProgram(c)
	case "gh":
		return w.gh(line)
	case "go":
		return w.goProgram(c)
	case "helm":
		return w.helm(line)
	case "docker":
		return w.docker(line)
	case "docker-credential-osxkeychain":
		if c.stdin != "ghcr.io" || !c.secret {
			w.t.Errorf("%s", c)
		}
		return w.keyStore, nil
	case "platypus-server":
		return v, nil
	case "python3", "java", "node", "perl", "cargo", "goreleaser", "sh", "pip", "python":
		return "", nil
	}
	return "", fmt.Errorf("the test does not know %s", line)
}

// point is a moment within a program at which the fault may happen.
func (w *world) point(name string, effect func()) error {
	return w.call(name, func() error { effect(); return nil })
}
