// release_all is the whole of a release in one command:
//
//	scripts/task release:all VERSION=vX.Y.Z      everything, see below
//	scripts/task release:check VERSION=vX.Y.Z    only the checks
//	scripts/task release:verify VERSION=vX.Y.Z   only the look from outside
//	scripts/task release:website VERSION=vX.Y.Z  only the website and main
//	scripts/task release:clients VERSION=vX.Y.Z  only PyPI and npm
//
// With `-- --dry-run` it makes the checks and prints each other command.
//
// The order, and why: docs/releasing.md. In short: checks, rehearsal, the
// packages of the clients; then one stop, where the version is typed; then the
// tag, scripts/release.sh, the look from outside, the website with main, PyPI
// and npm. What is there already is looked up each time on GitHub, ghcr.io,
// PyPI and npm, and no file here remembers it, so after any fault the same
// command goes on.
//
// Three rules hold the code together:
//   - Each process starts in outside.start and each request goes through
//     outside.http. Tests give both, and production refuses to run in a test.
//   - A command says whether it reads, works on this machine or publishes.
//     release.do runs one that publishes only after the stop.
//   - Nothing is forced, deleted or replaced.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"
	"testing"
	"time"
)

var versionForm = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$`)

const usage = `usage: scripts/task release:all VERSION=vX.Y.Z[-rc.N] [-- --dry-run]
       release:check, release:verify, release:website and release:clients do one part`

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	cancel()
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nrelease: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("release_all", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	dry := flags.Bool("dry-run", false, "make the checks and print the other commands")
	if len(args) < 2 {
		return errors.New(usage)
	}
	if err := flags.Parse(args[2:]); err != nil || flags.NArg() > 0 {
		return errors.New(usage)
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "scripts/release.sh")); err != nil {
		return errors.New("run it from the top of the repository")
	}
	r, err := newRelease(args[1], root, production(root))
	if err != nil {
		return err
	}
	r.dry = *dry
	return r.run(ctx, args[0])
}

// production is the real world. Nothing else names it.
func production(root string) outside {
	if testing.Testing() {
		panic("a test must not reach the real registries")
	}
	token := os.Getenv(tokenVariable)
	// Not for any other process than uv, which gets it from us.
	_ = os.Unsetenv(tokenVariable)
	return outside{
		start:    func(ctx context.Context, c command) (string, error) { return start(ctx, root, os.Environ(), c) },
		http:     &http.Client{Timeout: 5 * time.Minute},
		terminal: console{in: os.Stdin, out: os.Stdout},
		getenv:   os.Getenv,
		token:    token,
		now:      time.Now,
		pause: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		},
		out: os.Stdout,
		// Measured with empty caches for v2.14.0: 13 GB of Go's cache, 12 of Docker
		// with the images for two processors, 3 of dist/, build/ and node_modules/.
		room: 30 << 30,
		at: places{
			origins:    []string{"github.com/wangyihang/platypus"},
			github:     "https://github.com",
			api:        "https://api.github.com",
			ghcr:       "https://ghcr.io",
			pypi:       "https://pypi.org",
			pypiUpload: "https://upload.pypi.org/legacy/",
			npm:        "https://registry.npmjs.org/",
		},
	}
}
