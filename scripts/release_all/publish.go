package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

func (r *release) releasePage() string {
	return "https://github.com/" + repo + "/releases/tag/" + r.version
}

// signs says whether git has a key to sign with.
func (r *release) signs(ctx context.Context) bool {
	key, err := r.read(ctx, "git", "config", "user.signingkey")
	return err == nil && key != ""
}

// pushTag makes the tag and pushes it, and nothing else.
func (r *release) pushTag(ctx context.Context) (result, error) {
	link := "https://github.com/" + repo + "/tree/" + r.version
	if r.state.tagThere.commit != "" {
		return result{state: already, link: link}, nil
	}
	if r.state.tagHere.commit == "" {
		kind := "-a"
		if r.signs(ctx) {
			kind = "-s"
		}
		if _, err := r.do(ctx, command{effect: works, screen: true, args: []string{"git", "tag", kind, r.version, "-m", r.version, r.state.commit}}); err != nil {
			return result{}, err
		}
	}
	// No force: GitHub refuses it when somebody else was faster.
	if _, err := r.do(ctx, command{effect: publishes, screen: true, args: []string{"git", "push", "origin", "refs/tags/" + r.version}}); err != nil {
		return result{}, err
	}
	return result{state: done, link: link}, nil
}

// publishRelease is scripts/release.sh, which does the whole of it and can be
// repeated until the release is public.
func (r *release) publishRelease(ctx context.Context) (result, error) {
	res := result{state: done, link: r.releasePage()}
	if r.state.public {
		res.state = already
		return res, nil
	}
	_, failure := r.do(ctx, command{effect: publishes, screen: true, args: []string{"scripts/release.sh", r.version}})
	if r.dry {
		return res, nil
	}
	// Public is its last step, and its answer can be lost.
	s := r.state
	if err := r.lookAtReleases(ctx, &s); err != nil {
		return result{}, errors.Join(failure, err)
	}
	if !s.public {
		if failure == nil {
			failure = errors.New("scripts/release.sh ended, and GitHub does not show the release")
		}
		return result{}, fmt.Errorf("the release is not public, and what was uploaded is replaced by the next run: repair it, and run the same command again\n%w", failure)
	}
	r.state = s
	return res, nil
}

// publishWebsite writes what the website says about the release, and moves main
// on GitHub to it. Cloudflare builds the website from there.
func (r *release) publishWebsite(ctx context.Context) (result, error) {
	res := result{state: done, link: "https://platypus.overflow.host"}
	if !r.state.latest {
		return result{state: byHand, note: "not the newest final version: main and the website stay, see docs/releasing.md"}, nil
	}
	if r.state.websiteThere {
		res.state = already
		return res, nil
	}
	if r.dry || !r.websiteNames(ctx, "HEAD") {
		if err := r.commitWebsite(ctx); err != nil {
			return result{}, err
		}
	}
	if !r.dry {
		// Again, as an hour has passed since the checks.
		if err := r.look(ctx); err != nil {
			return result{}, err
		}
		if !r.state.mainBelow {
			return result{}, errors.New("main on GitHub has new commits. `git merge origin/main`, look at it, and run the same command again")
		}
	}
	if _, err := r.do(ctx, command{effect: publishes, screen: true, args: []string{"git", "push", "origin", "HEAD:" + mainRef}}); err != nil {
		return result{}, err
	}
	return res, nil
}

func (r *release) commitWebsite(ctx context.Context) error {
	run := func(e effect, dir string, args ...string) error {
		_, err := r.do(ctx, command{effect: e, screen: true, dir: dir, args: args})
		return err
	}
	// "since" reads all tags. Without force: one that differs here is a fault.
	if err := run(works, "", "git", "fetch", "origin", "refs/tags/v2.*:refs/tags/v2.*"); err != nil {
		return err
	}
	for _, args := range [][]string{{"pnpm", "install", "--frozen-lockfile"}, {"pnpm", "since"}, {"pnpm", "release:save"}, {"pnpm", "build"}, {"pnpm", "check"}} {
		if err := run(works, "website", args...); err != nil {
			return err
		}
	}
	changed, err := r.changed(ctx)
	if err != nil {
		return err
	}
	for _, f := range changed {
		if !slices.Contains([]string{savedRelease, savedSince}, f) {
			return fmt.Errorf("%s changed while the website was built, and does not belong into its commit", f)
		}
	}
	return run(works, "", "git", "commit", "-m", "docs(website): "+r.version, "--", savedSince, savedRelease)
}
