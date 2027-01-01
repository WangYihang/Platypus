package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/WangYihang/Platypus/internal/shellquote"
)

const tokenVariable = "UV_PUBLISH_TOKEN"

// outside is all that the release touches beyond the files of the repository.
type outside struct {
	start    func(context.Context, command) (string, error)
	http     *http.Client
	terminal terminal
	getenv   func(string) string
	token    string // of PyPI, if the environment had one
	now      func() time.Time
	pause    func(context.Context, time.Duration)
	out      io.Writer
	room     uint64 // that the disk has to have, in bytes
	at       places
}

// places are addresses. No variable of the environment changes them: one that
// did could send the token elsewhere.
type places struct {
	origins                                  []string // what the remote origin may be
	github, api, ghcr, pypi, pypiUpload, npm string
}

// An effect says when a command may run.
type effect int

const (
	reads     effect = iota // also in a dry run
	works                   // changes files on this machine
	publishes               // others see it; only after the stop
)

type command struct {
	effect effect
	args   []string
	dir    string   // within the repository
	env    []string // added to the environment
	stdin  string
	// screen gives the command the terminal: one sees what it does, and can
	// answer when it asks. What it writes is not returned then.
	screen bool
	// stranger runs it without the logins and settings of the maintainer.
	stranger bool
	// secret: its answer is one, and does not go into an error.
	secret bool
	// token is for uv. It is in its environment, and not in String.
	token string
}

func (c command) String() string {
	line := shellquote.Line(append(slices.Clone(c.env), c.args...))
	if c.dir != "" {
		line = "(cd " + shellquote.Line([]string{c.dir}) + " && " + line + ")"
	}
	return line
}

// do runs one command, if it may run now.
func (r *release) do(ctx context.Context, c command) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c.effect != reads {
		r.say("$ %s", c)
		if r.dry {
			return "", nil
		}
	}
	if c.effect == publishes && !r.confirmed {
		return "", fmt.Errorf("%s: refused, as the version was not typed", c.args[0])
	}
	return r.start(ctx, c)
}

func (r *release) read(ctx context.Context, args ...string) (string, error) {
	out, err := r.do(ctx, command{args: args})
	return strings.TrimSpace(out), err
}

// start is the only place where a process begins.
func start(ctx context.Context, root string, environ []string, c command) (string, error) {
	cmd := exec.CommandContext(ctx, c.args[0], c.args[1:]...) //nolint:gosec // G204: the commands of this package
	cmd.Env = childEnv(environ, c)
	secrets := secretsOf(cmd.Env, c)
	cmd.Dir = filepath.Join(root, c.dir)
	// Ctrl-C reaches the whole group by the terminal. This is for the rest, and
	// gives a script time to clean up.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 30 * time.Second
	if c.screen {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if c.token == "" {
			return "", named(c, cmd.Run(), "")
		}
		// uv asks nothing. What it writes comes through here, so that the token
		// does not show even if it prints its environment.
		screen := &redactor{out: os.Stdout, secrets: secrets}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, screen, screen
		err := cmd.Run()
		screen.flush()
		return "", named(c, err, "")
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(c.stdin), &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), named(c, err, redact(stdout.String()+stderr.String(), secrets))
}

func named(c command, err error, output string) error {
	if err == nil {
		return nil
	}
	if output = strings.TrimSpace(output); output != "" && !c.secret {
		err = fmt.Errorf("%w: %s", err, lastLines(output, 5))
	}
	return fmt.Errorf("%s: %w", strings.Join(c.args[:min(3, len(c.args))], " "), err)
}

func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

// These change what scripts/release.sh publishes, or where. A release has all of
// it, in the usual place.
var notForRelease = []string{"IMAGE_REPO", "CHART_REPO", "SKIP_IMAGES"}

// What a command of a stranger keeps: how to find programs and the network.
var strangerKeeps = []string{"PATH", "TMPDIR", "LANG", "SSL_CERT_FILE", "SSL_CERT_DIR", "CURL_CA_BUNDLE",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"}

// childEnv is the environment of a command. Only uv sees the token, and no
// setting of uv from outside decides where it goes.
func childEnv(environ []string, c command) []string {
	var env []string
	for _, pair := range environ {
		name, _, _ := strings.Cut(pair, "=")
		switch {
		case strings.HasPrefix(name, "UV_PUBLISH_"), slices.Contains(notForRelease, name):
		case c.token != "" && strings.HasPrefix(name, "UV_"):
		case c.stranger && !slices.Contains(strangerKeeps, name):
		default:
			env = append(env, pair)
		}
	}
	env = append(env, c.env...)
	if c.token != "" {
		env = append(env, tokenVariable+"="+c.token)
	}
	return env
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

const maxAnswer = 200 << 20

// get asks without any login, unless a header has one. It tries again when the
// network or the other side has a fault.
func (r *release) get(ctx context.Context, url string, header ...string) (answer, error) {
	var a answer
	var err error
	for try := range 3 {
		if try > 0 {
			r.pause(ctx, 3*time.Second)
		}
		if a, err = r.getOnce(ctx, url, header); err == nil && a.status < 500 && a.status != http.StatusTooManyRequests {
			return a, nil
		}
		if ctx.Err() != nil {
			return a, ctx.Err()
		}
	}
	if err == nil {
		err = fmt.Errorf("%s: HTTP %d", url, a.status)
	}
	return a, err
}

func (r *release) getOnce(ctx context.Context, url string, header []string) (answer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return answer{}, err
	}
	req.Header.Set("User-Agent", "platypus-release")
	req.Header.Set("Cache-Control", "no-cache")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := r.http.Do(req)
	if err != nil {
		return answer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err == nil && len(body) > maxAnswer {
		err = fmt.Errorf("%s: too large", url)
	}
	return answer{resp.StatusCode, resp.Header, body}, err
}

// terminal is the maintainer.
type terminal interface {
	// Present says whether someone can answer.
	Present() bool
	Line(ctx context.Context, prompt string) (string, error)
	// Secret does not show what is typed.
	Secret(ctx context.Context, prompt string) (string, error)
}

type console struct{ in, out *os.File }

func (c console) Present() bool {
	return term.IsTerminal(int(c.in.Fd())) && term.IsTerminal(int(c.out.Fd()))
}

func (c console) Line(ctx context.Context, prompt string) (string, error) {
	return c.ask(ctx, prompt, func() (string, error) {
		// Byte by byte: what follows the line is for the next to ask, such as npm.
		var line []byte
		for b := make([]byte, 1); ; {
			if _, err := c.in.Read(b); err != nil {
				return "", err
			}
			if b[0] == '\n' {
				return string(line), nil
			}
			line = append(line, b[0])
		}
	})
}

func (c console) Secret(ctx context.Context, prompt string) (string, error) {
	return c.ask(ctx, prompt, func() (string, error) {
		secret, err := term.ReadPassword(int(c.in.Fd()))
		_, _ = fmt.Fprintln(c.out)
		return string(secret), err
	})
}

// ask ends at Ctrl-C too, and leaves the terminal as it was.
func (c console) ask(ctx context.Context, prompt string, read func() (string, error)) (string, error) {
	if !c.Present() {
		return "", errors.New("this needs a terminal to type in")
	}
	before, err := term.GetState(int(c.in.Fd()))
	if err != nil {
		return "", err
	}
	type typed struct {
		text string
		err  error
	}
	done := make(chan typed, 1)
	_, _ = fmt.Fprint(c.out, prompt)
	go func() {
		text, err := read()
		done <- typed{text, err}
	}()
	select {
	case t := <-done:
		return strings.TrimSpace(t.text), t.err
	case <-ctx.Done():
		_ = term.Restore(int(c.in.Fd()), before)
		return "", ctx.Err()
	}
}
