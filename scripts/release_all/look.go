package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// state is what is there now, on GitHub and here. It is looked up at each run.
type state struct {
	head      string
	branch    string
	commit    string // what the release is made of: the tag's, or HEAD before there is a tag
	tagHere   tag
	tagThere  tag
	goTag     tag    // sdk/go/VERSION on GitHub
	main      string // on GitHub
	mainBelow bool   // main can go forward to HEAD
	public    bool   // the GitHub Release
	latest    bool   // no higher final version is published, and it is final
	// websiteThere: main on GitHub has the release and the commit of the website.
	websiteThere bool
}

// A tag: object is the annotation, or the commit when there is none.
type tag struct{ object, commit string }

const savedRelease, savedSince = "website/data/release.json", "website/data/since.json"

// look finds out the state. It fetches from GitHub, but moves no branch.
func (r *release) look(ctx context.Context) error {
	s := state{}
	var err error
	if s.head, err = r.read(ctx, "git", "rev-parse", "HEAD"); err != nil {
		return err
	}
	if s.branch, err = r.read(ctx, "git", "rev-parse", "--abbrev-ref", "HEAD"); err != nil {
		return err
	}
	there, err := r.remoteRefs(ctx)
	if err != nil {
		return err
	}
	s.main, s.tagThere, s.goTag = there[mainRef], tagOf(there, r.version), tagOf(there, "sdk/go/"+r.version)
	if s.main == "" {
		return fmt.Errorf("origin has no branch main")
	}
	if _, err := r.read(ctx, "git", "fetch", "--no-tags", "origin", "+"+mainRef+":refs/remotes/origin/main"); err != nil {
		return err
	}
	if s.tagHere, err = r.localTag(ctx); err != nil {
		return err
	}
	if s.tagHere.object == "" && s.tagThere.object != "" {
		if _, err := r.read(ctx, "git", "fetch", "--no-tags", "origin", "refs/tags/"+r.version+":refs/tags/"+r.version); err != nil {
			return err
		}
		s.tagHere = s.tagThere
	}
	s.commit = s.head
	if s.tagThere.commit != "" {
		s.commit = s.tagThere.commit
	}
	s.mainBelow = r.contains(ctx, s.head, s.main)
	if err := r.lookAtReleases(ctx, &s); err != nil {
		return err
	}
	s.websiteThere = s.tagThere.commit != "" && r.contains(ctx, s.main, s.commit) && r.websiteNames(ctx, s.main)
	r.state = s
	return nil
}

func (r *release) remoteRefs(ctx context.Context) (map[string]string, error) {
	out, err := r.read(ctx, "git", "ls-remote", "origin", mainRef, "refs/tags/"+r.version, "refs/tags/"+r.version+"^{}",
		"refs/tags/sdk/go/"+r.version, "refs/tags/sdk/go/"+r.version+"^{}")
	refs := map[string]string{}
	for line := range strings.Lines(out) {
		if object, name, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			refs[name] = object
		}
	}
	return refs, err
}

func tagOf(refs map[string]string, name string) tag {
	t := tag{object: refs["refs/tags/"+name], commit: refs["refs/tags/"+name+"^{}"]}
	if t.commit == "" {
		t.commit = t.object
	}
	return t
}

func (r *release) localTag(ctx context.Context) (tag, error) {
	out, err := r.read(ctx, "git", "for-each-ref", "--format=%(objectname) %(*objectname)", "refs/tags/"+r.version)
	object, commit, _ := strings.Cut(out, " ")
	if commit == "" {
		commit = object
	}
	return tag{object, commit}, err
}

// contains says whether the history of commit has ancestor.
func (r *release) contains(ctx context.Context, commit, ancestor string) bool {
	_, err := r.read(ctx, "git", "merge-base", "--is-ancestor", ancestor, commit)
	return err == nil
}

// websiteNames says whether the website of a commit has this release as its newest.
func (r *release) websiteNames(ctx context.Context, commit string) bool {
	out, err := r.read(ctx, "git", "show", commit+":"+savedRelease)
	var saved struct{ Tag string }
	return err == nil && json.Unmarshal([]byte(out), &saved) == nil && saved.Tag == r.version
}

func (r *release) lookAtReleases(ctx context.Context, s *state) error {
	out, err := r.read(ctx, "gh", "api", "repos/"+repo+"/releases?per_page=100")
	if err != nil {
		return err
	}
	var all []struct {
		Tag   string `json:"tag_name"`
		Draft bool   `json:"draft"`
	}
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		return fmt.Errorf("the list of releases on GitHub: %w", err)
	}
	var public []string
	for _, x := range all {
		if !x.Draft {
			public = append(public, x.Tag)
			s.public = s.public || x.Tag == r.version
		}
	}
	// The rule of scripts/release.sh, which moves the image tag latest by it.
	out, err = r.do(ctx, command{args: []string{"go", "run", "./scripts/release_tool", "latest", "-version", r.version}, stdin: strings.Join(public, "\n")})
	s.latest = strings.TrimSpace(out) == "true"
	return err
}
