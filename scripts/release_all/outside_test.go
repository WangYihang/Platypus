//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestEnvironmentOfCommands(t *testing.T) {
	t.Parallel()
	environ := []string{"PATH=/bin", "HOME=/me", "UV_PUBLISH_TOKEN=pypi-x", "UV_PUBLISH_URL=https://evil.example", "UV_INSECURE_HOST=evil.example",
		"SKIP_IMAGES=1", "IMAGE_REPO=ghcr.io/other", "GITHUB_TOKEN=gh", "DOCKER_CONFIG=/me/.docker", "HTTPS_PROXY=http://proxy"}
	for name, c := range map[string]struct {
		command command
		want    []string
	}{
		"any":         {command{}, []string{"PATH=/bin", "HOME=/me", "UV_INSECURE_HOST=evil.example", "GITHUB_TOKEN=gh", "DOCKER_CONFIG=/me/.docker", "HTTPS_PROXY=http://proxy"}},
		"uv":          {command{token: "pypi-y"}, []string{"PATH=/bin", "HOME=/me", "GITHUB_TOKEN=gh", "DOCKER_CONFIG=/me/.docker", "HTTPS_PROXY=http://proxy", "UV_PUBLISH_TOKEN=pypi-y"}},
		"no stranger": {command{stranger: true, env: []string{"HOME=/new"}}, []string{"PATH=/bin", "HTTPS_PROXY=http://proxy", "HOME=/new"}},
	} {
		if got := childEnv(environ, c.command); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestErrorsOfCommands(t *testing.T) {
	t.Parallel()
	run := func(c command) error {
		_, err := start(t.Context(), t.TempDir(), []string{"PATH=/bin:/usr/bin"}, c)
		return err
	}
	if err := run(command{args: []string{"sh", "-c", "echo why >&2; exit 3"}}); err == nil || !strings.Contains(err.Error(), "why") {
		t.Errorf("%v", err)
	}
	if err := run(command{args: []string{"sh", "-c", "echo password; exit 3"}, secret: true}); err == nil || strings.Contains(err.Error(), "exit status 3: password") {
		t.Errorf("%v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	began := time.Now()
	if _, err := start(ctx, t.TempDir(), []string{"PATH=/bin:/usr/bin"}, command{args: []string{"sleep", "20"}}); err == nil || time.Since(began) > 10*time.Second {
		t.Errorf("%v after %s", err, time.Since(began))
	}
}

// TestTerminal types into a real terminal.
func TestTerminal(t *testing.T) {
	t.Parallel()
	maintainer, screen, err := pty.Open()
	if err != nil {
		t.Skip("no terminal here: ", err)
	}
	defer maintainer.Close()
	shown := make(chan string, 1)
	go func() {
		var b bytes.Buffer
		_, _ = io.Copy(&b, maintainer) // ends with an error when the other side closes
		shown <- b.String()
	}()
	c := console{in: screen, out: screen}
	if !c.Present() {
		t.Error("a terminal is not seen as one")
	}
	typeSoon := func(text string) {
		go func() { time.Sleep(200 * time.Millisecond); _, _ = maintainer.Write([]byte(text)) }()
	}
	typeSoon("pypi-hidden\n")
	if got, err := c.Secret(t.Context(), "Token: "); got != "pypi-hidden" || err != nil {
		t.Errorf("%q %v", got, err)
	}
	// Two lines at once: the second is for whoever asks next.
	typeSoon("v2.14.0\n123456\n")
	if got, err := c.Line(t.Context(), "Version: "); got != "v2.14.0" || err != nil {
		t.Errorf("%q %v", got, err)
	}
	if got, err := c.Line(t.Context(), "Code: "); got != "123456" || err != nil {
		t.Errorf("%q %v", got, err)
	}
	// Ctrl-C while it waits, and what is typed afterwards shows again.
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	if _, err := c.Secret(ctx, "Token: "); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	_, _ = maintainer.Write([]byte("seen\n"))
	time.Sleep(200 * time.Millisecond)
	_ = screen.Close()
	select {
	case text := <-shown:
		if strings.Contains(text, "hidden") || !strings.Contains(text, "v2.14.0") || !strings.Contains(text, "seen") {
			t.Errorf("on the screen: %q", text)
		}
	case <-time.After(5 * time.Second):
		t.Error("the terminal did not close")
	}
}

func TestCompareArchives(t *testing.T) {
	t.Parallel()
	day, later := time.Unix(1_700_000_000, 0), time.Unix(1_800_000_000, 0)
	for name, c := range map[string]struct {
		a, b []byte
		want string
	}{
		"times":  {tarOf(day, "x"), tarOf(later, "x"), ""},
		"zip":    {zipOf(day, "x"), zipOf(later, "x"), ""},
		"text":   {tarOf(day, "x"), tarOf(day, "y"), "package/client differs"},
		"wheels": {zipOf(day, "x"), zipOf(day, "y"), "client.py differs"},
		"names":  {zipOf(day, "x"), tarOf(day, "x"), "client.py is only in ours"},
	} {
		if got, err := compareArchives(c.a, c.b); got != c.want || err != nil {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if _, err := compareArchives(tarOf(day, "x"), []byte("<html>")); err == nil {
		t.Error("a page is a package")
	}
}

// TestSecretsDoNotShow: the programs print their whole environment.
func TestSecretsDoNotShow(t *testing.T) {
	environ := []string{"PATH=/bin:/usr/bin", "GITHUB_TOKEN=gh-hidden-1", "NPM_TOKEN=npm-hidden-2", "SSH_TOKEN=1"}
	_, err := start(t.Context(), t.TempDir(), environ, command{args: []string{"sh", "-c", "env; exit 3"}})
	if err == nil || strings.Contains(err.Error(), "hidden-") || !strings.Contains(err.Error(), "GITHUB_TOKEN=[hidden]") {
		t.Errorf("%v", err)
	}
	// uv writes to the screen. In two pieces, and without an end of the line.
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	screen := os.Stdout
	os.Stdout = write
	_, err = start(t.Context(), t.TempDir(), environ, command{screen: true, token: "pypi-hidden-3",
		args: []string{"sh", "-c", "env; printf pypi-hid; sleep 0.1; printf den-3 >&2; exit 3"}})
	os.Stdout = screen
	_ = write.Close()
	shown, _ := io.ReadAll(read)
	if err == nil || strings.Contains(err.Error()+string(shown), "hidden-") || strings.Count(string(shown), "[hidden]") != 4 {
		t.Errorf("%v\n%s", err, shown)
	}
}
