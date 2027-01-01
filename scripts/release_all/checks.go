package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/diskfree"
)

// A problem is why a release cannot start, and what to do about it.
type problem struct{ what, todo string }

func (r *release) problem(todo, format string, args ...any) {
	r.problems = append(r.problems, problem{fmt.Sprintf(format, args...), todo})
}

// check is all that can be known without publishing. It goes on after a fault,
// so that one run names them all.
func (r *release) check(ctx context.Context) error {
	r.step("Checks for " + r.version)
	r.problems = nil
	r.checkTools(ctx)
	if err := r.look(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.problem("see docs/releasing.md; a login with `gh auth login` is needed, and a network", "GitHub or git: %v", err)
	} else {
		r.checkParts(ctx)
	}
	if !r.untyped && !r.terminal.Present() {
		r.problem("run it in a terminal window, without a pipe", "nobody can type here, and the version has to be typed before anything is published")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(r.problems) == 0 {
		r.say("No problem found.")
		return nil
	}
	for i, p := range r.problems {
		r.say("\n%d. %s\n   → %s", i+1, p.what, strings.ReplaceAll(p.todo, "\n", "\n     "))
	}
	if len(r.problems) == 1 {
		return errors.New("1 problem, see above")
	}
	return fmt.Errorf("%d problems, see above", len(r.problems))
}

func (r *release) checkParts(ctx context.Context) {
	r.checkRepository(ctx)
	if r.wants(mainRelease) && !r.state.public {
		r.checkMainRelease(ctx)
	}
	if r.wants(website) {
		r.checkWebsite(ctx)
	}
	if r.wants(clients) {
		r.checkClients(ctx)
	}
}

type tool struct {
	args  []string
	where string
	parts []part
}

func (r *release) python() string {
	if p := r.getenv("PYTHON"); p != "" {
		return p
	}
	return "python3"
}

func (r *release) checkTools(ctx context.Context) {
	all, builds := []part{mainRelease, website, clients}, []part{mainRelease}
	tools := []tool{
		{[]string{"git", "--version"}, "https://git-scm.com", all},
		{[]string{"go", "version"}, "https://go.dev/dl/", all},
		{[]string{"gh", "--version"}, "https://cli.github.com", all},
		{[]string{"perl", "-v"}, "your package manager", builds},
		{[]string{"cargo", "--version"}, "https://rustup.rs", builds},
		{[]string{"goreleaser", "--version"}, "go install github.com/goreleaser/goreleaser/v2@latest", builds},
		{[]string{"helm", "version"}, "https://helm.sh/docs/intro/install/", builds},
		{[]string{"docker", "info"}, "start Docker, or https://docs.docker.com/get-docker/", builds},
		{[]string{"docker", "buildx", "version"}, "https://docs.docker.com/build/", builds},
		{[]string{"pnpm", "--version"}, "corepack enable pnpm", all},
		{[]string{"node", "-e", `const [a, b] = process.versions.node.split("."); if (a < 22 || a == 22 && b < 18) throw process.version`}, "https://nodejs.org, 22.18 or newer", all},
		{[]string{"npm", "--version"}, "it comes with Node", []part{clients}},
		{[]string{r.python(), "-c", "import sys, venv; sys.exit(sys.version_info < (3, 11))"}, "Python 3.11 or newer, or PYTHON=…", []part{clients}},
		{[]string{"java", "-version"}, "Java 11 or newer", []part{clients}},
		{[]string{"tar", "--version"}, "your package manager", []part{clients}},
	}
	for _, t := range tools {
		for _, p := range t.parts {
			if !r.wants(p) {
				continue
			}
			if _, err := r.read(ctx, t.args...); err != nil && ctx.Err() == nil {
				r.problem(t.where, "`%s` does not work: %v", strings.Join(t.args[:min(2, len(t.args))], " "), err)
			}
			break
		}
	}
}

// checkRepository: what each part needs of the clone.
func (r *release) checkRepository(ctx context.Context) {
	r.checkOrigin(ctx)
	if r.wants(mainRelease) || r.wants(website) { // the clients come from the tag
		r.checkClean(ctx)
	}
	s := r.state
	if s.tagThere.object != "" && s.tagHere.object != s.tagThere.object {
		r.problem("git tag -d "+r.version+" && git fetch origin tag "+r.version,
			"the tag %s here is another one than on GitHub", r.version)
	}
	if s.goTag.commit != "" && s.goTag.commit != s.commit {
		r.problem("Go never forgets a version: take the next version",
			"the tag sdk/go/%s on GitHub is on commit %.12s, and this release is %.12s", r.version, s.goTag.commit, s.commit)
	}
	if !r.wants(mainRelease) && !s.public {
		r.problem("scripts/task release:all VERSION="+r.version, "%s is not released yet, and this part follows the release", r.version)
	}
}

func (r *release) checkOrigin(ctx context.Context) {
	out, err := r.read(ctx, "git", "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		r.problem("git remote add origin https://github.com/"+repo, "%v", err)
		return
	}
	for url := range strings.Lines(out) {
		if loginInURL.MatchString(url) {
			r.problem("git remote set-url origin https://github.com/"+repo+" && gh auth setup-git", "the address of origin has a token or password in it, which the list of processes shows at each push")
		}
		url = repositoryOf(strings.TrimSpace(url))
		ok := false
		for _, want := range r.at.origins {
			ok = ok || url == want
		}
		if !ok {
			r.problem("git remote set-url origin https://github.com/"+repo, "origin is %s, not %s", url, repo)
		}
	}
}

// A name alone is fine, unless it is a token of GitHub.
var loginInURL = regexp.MustCompile(`^https?://([^/@]*:[^/@]*|gh[a-z]_[^/@]*|github_pat_[^/@]*)@`)

var beforeHost = regexp.MustCompile(`^(?:(?:https|ssh)://)?(?:[^/@]*@)?(github\.com)[:/]`)

// repositoryOf makes one form of all those of a remote, without a login that is in it.
func repositoryOf(url string) string {
	if !beforeHost.MatchString(url) {
		return url
	}
	return strings.TrimSuffix(strings.ToLower(beforeHost.ReplaceAllString(url, "$1/")), ".git")
}

// checkClean: after the release an interrupted run may have left the two files
// that it writes for the website. It writes them again.
func (r *release) checkClean(ctx context.Context) {
	changed, err := r.changed(ctx)
	if err != nil {
		r.problem("see what git says", "%v", err)
		return
	}
	var wrong []string
	for _, f := range changed {
		if !r.state.public || f != savedRelease && f != savedSince {
			wrong = append(wrong, f)
		}
	}
	if len(wrong) > 0 {
		r.problem("commit, or put away with `git stash -u`", "the working tree is not clean: %s", strings.Join(wrong[:min(5, len(wrong))], ", "))
	}
}

// changed are the files that differ from HEAD, and new ones.
func (r *release) changed(ctx context.Context) ([]string, error) {
	out, err := r.do(ctx, command{args: []string{"git", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all"}})
	var files []string
	for entry := range strings.SplitSeq(out, "\x00") {
		if len(entry) > 3 {
			files = append(files, entry[3:])
		}
	}
	return files, err
}

// checkMainRelease: for the tag, scripts/release.sh and all it needs.
func (r *release) checkMainRelease(ctx context.Context) {
	s := r.state
	switch {
	case s.tagThere.commit != "" && s.head != s.commit:
		r.problem("git checkout "+r.version, "%s is tagged on GitHub and not released yet, and HEAD is another commit", r.version)
	case s.tagThere.commit == "" && s.tagHere.commit != "" && s.tagHere.commit != s.head:
		r.problem("git checkout "+r.version+"\nor, to release HEAD instead: git tag -d "+r.version, "the tag %s here is not on HEAD; GitHub does not have it", r.version)
	case s.tagThere.commit == "":
		r.checkNamed()
		r.checkMain()
	}
	if _, err := r.read(ctx, "git", "var", "GIT_COMMITTER_IDENT"); err != nil {
		r.problem("git config --global user.name … and user.email …", "git does not know who you are: %v", err)
	}
	if room, err := diskfree.Of(r.root); err == nil && room.Free < r.room {
		r.problem("docker buildx prune, go clean -cache, or scripts/task clean", "only %d GB are free here; a release with empty caches takes about %d", room.Free>>30, r.room>>30)
	}
	r.checkKey(ctx)
	r.checkGitHub(ctx)
	r.checkRegistries(ctx)
}

var changelogDate = `(?m)^## %s \((\d{4}-\d\d-\d\d)\)$`

// checkNamed: scripts/set-release.sh ran, and the day is right.
func (r *release) checkNamed() {
	todo := "scripts/set-release.sh " + r.version + ", look at `git diff`, commit"
	var without []string
	for _, x := range []struct{ file, text string }{
		{"deploy/helm/platypus/Chart.yaml", "appVersion: " + r.version + "\n"},
		{"docs/whats-new.md", r.version},
		{"website/data/docs.yaml", "tag: " + r.version + ","},
		{"website/site.config.ts", `export const RELEASE = "` + r.version + `";`},
	} {
		if !strings.Contains(r.file(x.file), x.text) {
			without = append(without, x.file)
		}
	}
	if len(without) > 0 {
		r.problem(todo, "not named %s yet: %s", r.version, strings.Join(without, ", "))
	}
	found := regexp.MustCompile(fmt.Sprintf(changelogDate, regexp.QuoteMeta(r.version))).FindStringSubmatch(r.file("CHANGELOG.md"))
	if found == nil {
		r.problem(todo, "CHANGELOG.md has no \"## %s (date)\"", r.version)
		return
	}
	// A release may begin in the evening and end after midnight.
	now := r.now()
	if found[1] != now.Format(time.DateOnly) && found[1] != now.AddDate(0, 0, -1).Format(time.DateOnly) {
		r.problem("write "+now.Format(time.DateOnly)+" there, and commit", "CHANGELOG.md says that %s is of %s", r.version, found[1])
	}
}

func (r *release) file(name string) string {
	data, _ := os.ReadFile(filepath.Join(r.root, name))
	return string(data)
}

func (r *release) checkMain() {
	if r.state.latest && !r.state.mainBelow {
		r.problem("git merge origin/main, and try it again", "main on GitHub has commits that HEAD does not have, so it cannot be moved forward to the release")
	}
}

func (r *release) checkKey(ctx context.Context) {
	secret := r.getenv("RELEASE_SIGNING_KEY")
	if secret == "" {
		secret = "scripts/.release-signing.secret"
	}
	file := secret
	if !filepath.IsAbs(file) {
		file = filepath.Join(r.root, file)
	}
	// Not shown, and not given to a command: it may be the key itself by mistake.
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		r.problem("put the key back from your backup, docs/releasing.md\nRELEASE_SIGNING_KEY, if you set it, is the path of the file and not the key",
			"the file with the signing key is not there")
		return
	}
	if _, err := r.read(ctx, "go", "run", "./scripts/release_tool", "check", "-secret", secret, "-pub", "scripts/release-signing.pub"); err != nil {
		r.problem("put the key back from your backup, docs/releasing.md", "the signing key does not fit scripts/release-signing.pub: %v", err)
	}
}

// checkWebsite: main moves to HEAD, so HEAD has to have the release and main.
func (r *release) checkWebsite(ctx context.Context) {
	s := r.state
	if !s.public || !s.latest || s.websiteThere {
		return
	}
	if !r.contains(ctx, s.head, s.commit) {
		r.problem("git checkout main && git merge --ff-only "+r.version, "%s is released, and HEAD does not have it", r.version)
		return
	}
	if !s.mainBelow {
		r.problem("git merge origin/main; the release stays as it is", "main on GitHub has commits that HEAD does not have")
	}
	r.checkPush(ctx)
}

func (r *release) checkPush(ctx context.Context) {
	if !r.state.mainBelow {
		return // reported already, and it would only fail for that
	}
	if _, err := r.read(ctx, "git", "push", "--dry-run", "origin", "HEAD:"+mainRef); err != nil {
		r.problem("gh auth setup-git, or your SSH key", "git may not push to main: %v", err)
	}
}

// major of "v2.14.0" is 2.
func major(version string) int {
	n, _ := strconv.Atoi(strings.SplitN(strings.TrimPrefix(version, "v"), ".", 2)[0])
	return n
}
