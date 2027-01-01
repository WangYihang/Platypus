package main

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
)

// stop is the one place where the maintainer says yes, by typing the version.
func (r *release) stop(ctx context.Context) error {
	r.step("Stop: what comes now cannot all be taken back")
	r.plan(ctx)
	if r.dry {
		r.say("\nHere one types the version. Then:")
		return nil
	}
	if r.wants(clients) && len(r.packages.missing) > 0 {
		if err := r.askToken(ctx); err != nil {
			return err
		}
	}
	for range 3 {
		typed, err := r.terminal.Line(ctx, "\nType the version to publish it, or press Ctrl-C: ")
		if err != nil {
			return err
		}
		if typed == r.version {
			if err := r.unchanged(ctx); err != nil {
				return err
			}
			r.confirmed = true
			return nil
		}
		r.say("That is not %s.", r.version)
	}
	return errors.New("the version was not typed")
}

// plan shows what goes where.
func (r *release) plan(ctx context.Context) {
	s, p := r.state, r.packages
	row := func(wanted, there bool, what, back string) {
		switch {
		case !wanted:
		case there:
			r.say("  ✓ %s: there already", what)
		default:
			r.say("  • %s\n      %s", what, back)
		}
	}
	subject, _ := r.read(ctx, "git", "log", "-1", "--format=%h %s", s.commit)
	r.say("Commit %s, on branch %s\n", subject, s.branch)
	signature := "without a signature, as git has no user.signingkey"
	if s.tagHere.object != "" {
		signature = "made before"
	} else if r.signs(ctx) {
		signature = "signed"
	}
	latest := ""
	if s.latest {
		latest = " and latest"
	}
	main := r.wants(mainRelease)
	row(main, s.tagThere.commit != "", "Tag "+r.version+" ("+signature+") → github.com/"+repo, "Can be deleted until the release is public.")
	row(main, s.public, "Images ghcr.io/"+images+"{server,agent}:"+r.version+latest, "Public at once. Can be deleted, and whoever pulled them keeps them.")
	row(main, s.public, "Chart "+r.bare+" → ghcr.io/"+chart, "Likewise.")
	row(main, s.goTag.commit != "", "Tag sdk/go/"+r.version+" → github.com/"+repo, "FOR EVER: Go remembers what a version was.")
	row(main, s.public, "GitHub Release, last → "+r.releasePage(), "Can be deleted, and servers may have upgraded by then. Never other files under this version.")
	if r.wants(website) && s.latest {
		count, _ := r.read(ctx, "git", "rev-list", "--count", s.main+".."+s.head)
		row(true, s.websiteThere, "main on GitHub: "+count+" commits and that of the website → platypus.overflow.host", "Only another commit takes it back.")
	}
	for _, f := range p.python {
		row(r.wants(clients), !strings.Contains(strings.Join(p.missing, "\n"), f), path.Base(f)+" → PyPI", "FOR EVER: a deleted version cannot be uploaded again.")
	}
	row(r.wants(clients), p.npmThere, path.Base(p.npm)+" → npm, tag "+p.npmTag, "FOR EVER: likewise. npm asks for your one-time code at that moment, at the very end.")
	if main && !s.public {
		r.say(`
This command cannot know whether
  - the slow tests passed, and an upgrade from the release before worked with a copy of real data;
  - scripts/secure-from is right: %s. Servers with an older version warn their administrators;
  - the notes are right. Read them now: build/release/notes.md`, strings.TrimSpace(r.file("scripts/secure-from")))
		if s.latest && !s.mainBelow {
			r.say("\nNOTE: main on GitHub has commits that the release does not have. The website will wait for a merge.")
		}
	}
}

// askToken gets the token of PyPI. It stays in the memory of this process.
func (r *release) askToken(ctx context.Context) error {
	for range 3 {
		if r.token == "" {
			r.say("\nPyPI needs an API token. Safest is one only for the project %s:\nhttps://pypi.org/manage/account/token/", pkg)
			typed, err := r.terminal.Secret(ctx, "Token (not shown; Enter alone leaves PyPI for another run): ")
			if err != nil {
				return err
			}
			if typed == "" {
				r.packages.withoutPy = true
				return nil
			}
			r.token = typed
		}
		if strings.HasPrefix(r.token, "pypi-") && !strings.ContainsAny(r.token, " \t\r\n") {
			return nil
		}
		r.token = ""
		r.say("That is no API token of PyPI: they begin with pypi-")
	}
	return errors.New("no token for PyPI")
}

// unchanged: the rehearsal and the maintainer took their time. What was checked
// and shown has to be what is published.
func (r *release) unchanged(ctx context.Context) error {
	before := r.state
	if err := r.look(ctx); err != nil {
		return err
	}
	if r.state != before {
		return errors.New("GitHub or this clone has changed since the checks")
	}
	changed, err := r.changed(ctx)
	if err != nil {
		return err
	}
	for _, f := range changed {
		if !before.public || f != savedRelease && f != savedSince {
			return fmt.Errorf("%s has changed since the checks", f)
		}
	}
	return nil
}

// What became of a step.
type outcome string

const (
	done       outcome = "done"
	already    outcome = "there already"
	failed     outcome = "FAILED"
	notStarted outcome = "not started"
	leftOut    outcome = "left out"
	byHand     outcome = "by hand"
)

type result struct {
	name       string
	state      outcome
	link, note string
}

func (r *release) table() error {
	if r.dry {
		r.say("\nDry run: nothing was built or published.")
		return nil
	}
	r.step(r.version)
	open := 0
	for _, x := range r.results {
		if x.state == failed || x.state == notStarted || x.state == leftOut {
			open++
		}
		about := x.link
		if x.note != "" {
			about = strings.TrimSpace(x.note + "  " + x.link)
		}
		r.say("%-30s  %-13s  %s", x.name, x.state, about)
	}
	if open > 0 {
		return fmt.Errorf("%d of %d steps are open. Repair what is named above and run the same command again: it goes on from there", open, len(r.results))
	}
	if r.wants(clients) || r.wants(mainRelease) {
		r.say("\nBy hand:")
	}
	if r.wants(clients) {
		r.say("  - delete the token of PyPI if it is not only for %s; npm logout", pkg)
	}
	if r.wants(mainRelease) {
		r.say(`  - docker logout ghcr.io, helm registry logout ghcr.io, and delete that token
  - upgrade your servers: docs/upgrading.md
  - merge main into dev; desktop packages: docs/release-checklist.md; Homebrew and Scoop: docs/releasing.md`)
	}
	return nil
}
