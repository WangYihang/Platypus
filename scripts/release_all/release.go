package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	repo    = "WangYihang/Platypus"
	images  = "wangyihang/platypus-" // on ghcr.io, with server or agent
	chart   = "wangyihang/charts/platypus"
	pkg     = "platypus-client" // on PyPI and on npm
	mainRef = "refs/heads/main"
)

// A part is what one can ask for by itself.
type part int

const (
	mainRelease part = iota // the tag, the GitHub Release, the images, the chart
	website                 // its commit, and main
	clients                 // PyPI and npm
)

type release struct {
	outside
	root    string
	version string // v2.14.0
	bare    string // 2.14.0
	dry     bool

	parts     []part
	state     state
	packages  packages
	problems  []problem
	confirmed bool // the version was typed
	untyped   bool // this run only looks
	results   []result
}

func newRelease(version, root string, o outside) (*release, error) {
	if !versionForm.MatchString(version) {
		return nil, fmt.Errorf("VERSION %q is not vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-rc.N", version)
	}
	return &release{outside: o, root: root, version: version, bare: version[1:]}, nil
}

func (r *release) say(format string, args ...any) { _, _ = fmt.Fprintf(r.out, format+"\n", args...) }
func (r *release) step(title string)              { r.say("\n==> %s", title) }
func (r *release) wants(p part) bool              { return slices.Contains(r.parts, p) }

func (r *release) run(ctx context.Context, what string) error {
	switch what {
	case "verify":
		if err := r.look(ctx); err != nil {
			return err
		}
		if err := r.stranger(ctx); err != nil {
			return err
		}
		r.say("\n%s is there for everybody.", r.version)
		return nil
	case "check", "all":
		r.parts = []part{mainRelease, website, clients}
	case "website":
		r.parts = []part{website}
	case "clients":
		r.parts = []part{clients}
	default:
		return errors.New(usage)
	}
	r.untyped = what == "check" || r.dry
	err := r.check(ctx)
	// A dry run goes on with problems, unless nothing is known at all.
	if what == "check" || err != nil && (!r.dry || r.state.commit == "") {
		return err
	}
	if prepared := r.publish(ctx); prepared != nil {
		return prepared
	}
	return err
}

// publish is all after the checks.
func (r *release) publish(ctx context.Context) error {
	if err := r.rehearse(ctx); err != nil {
		return fmt.Errorf("%w\nNothing of this run is public. Repair it and run the same command again", err)
	}
	if !r.complete() {
		if err := r.stop(ctx); err != nil {
			return fmt.Errorf("%w\nNothing of this run is public. The same command starts again", err)
		}
	}
	r.publishAll(ctx)
	return r.table()
}

// rehearse does everything that can fail before something is public.
func (r *release) rehearse(ctx context.Context) error {
	if r.wants(mainRelease) && r.state.tagThere.commit == "" {
		r.step("Rehearsal: everything of scripts/release.sh, with a key of its own, nothing published")
		if _, err := r.do(ctx, command{effect: works, screen: true, args: []string{"scripts/release.sh", "--snapshot", r.version}}); err != nil {
			return err
		}
	}
	if r.wants(website) && r.state.latest && !r.state.websiteThere {
		r.step("Packages that the website is built with")
		if _, err := r.do(ctx, command{effect: works, screen: true, dir: "website", args: []string{"pnpm", "install", "--frozen-lockfile"}}); err != nil {
			return err
		}
	}
	if r.wants(clients) {
		return r.prepareClients(ctx)
	}
	return nil
}

// complete says whether all of it is public.
func (r *release) complete() bool {
	return (!r.wants(mainRelease) || r.state.tagThere.commit != "" && r.state.public) &&
		(!r.wants(website) || !r.state.latest || r.state.websiteThere) &&
		(!r.wants(clients) || r.packages.complete())
}

// publishAll runs the steps in their order. After a fault in the main release
// nothing else starts, as what follows cannot be taken back. The website, PyPI
// and npm do not wait for each other.
func (r *release) publishAll(ctx context.Context) {
	main := r.wants(mainRelease)
	steps := []struct {
		name string
		want bool
		gate bool // the next ones need it
		do   func(context.Context) (result, error)
	}{
		{"Tag", main, true, r.pushTag},
		{"GitHub Release, images, chart", main, true, r.publishRelease},
		{"Seen from outside", main || r.wants(website), true, func(ctx context.Context) (result, error) {
			return result{state: done, link: r.releasePage()}, r.stranger(ctx)
		}},
		{"Website and main", r.wants(website), false, r.publishWebsite},
		{"PyPI", r.wants(clients), false, r.publishPyPI},
		{"npm", r.wants(clients), false, r.publishNPM},
	}
	closed := ""
	for _, s := range steps {
		if !s.want {
			continue
		}
		if closed == "" && ctx.Err() != nil {
			closed = "interrupted"
		}
		if closed != "" {
			r.results = append(r.results, result{name: s.name, state: notStarted, note: closed})
			continue
		}
		r.step(s.name)
		res, err := s.do(ctx)
		res.name = s.name
		if err != nil {
			r.say("FAILED: %v", err)
			res.state, res.note = failed, firstLine(err.Error())
			if s.gate {
				closed = `after the fault in "` + s.name + `"`
			}
		}
		r.results = append(r.results, res)
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
