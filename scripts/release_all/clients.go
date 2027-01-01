package main

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// The packages are made in here, from the commit of the release and nothing else.
const clientsDir = "build/release-clients"

// packages are those of this release, and which of them have to be uploaded.
type packages struct {
	python    []string // wheel and sdist, paths in the repository
	npm       string
	npmTag    string
	missing   []string // of python
	npmThere  bool
	withoutPy bool // the maintainer gave no token: PyPI waits for another run
}

func (p packages) complete() bool { return len(p.python) > 0 && len(p.missing) == 0 && p.npmThere }

// pypiFile is a file on PyPI.
type pypiFile struct {
	Filename string
	URL      string
	Digests  struct{ SHA256 string }
}

func (r *release) onPyPI(ctx context.Context) ([]pypiFile, error) {
	a, err := r.get(ctx, r.at.pypi+"/pypi/"+pkg+"/"+pythonVersion(r.bare)+"/json")
	if err != nil || a.status == http.StatusNotFound {
		return nil, err
	}
	var found struct{ URLs []pypiFile }
	if a.status != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", a.status)
	}
	return found.URLs, json.Unmarshal(a.body, &found)
}

var preRelease = regexp.MustCompile(`-(alpha|beta|rc)\.`)

// pythonVersion is 2.14.0rc1 for 2.14.0-rc.1, as Python writes it.
func pythonVersion(bare string) string {
	return preRelease.ReplaceAllStringFunc(bare, func(s string) string {
		return map[string]string{"-alpha.": "a", "-beta.": "b", "-rc.": "rc"}[s]
	})
}

type npmPackage struct {
	there  *npmVersion // this version
	owners []string
	tag    string // the one to publish with
}

type npmVersion struct {
	Dist struct{ Integrity, Tarball string }
}

func (r *release) onNPM(ctx context.Context) (npmPackage, error) {
	a, err := r.get(ctx, r.at.npm+pkg)
	if err != nil {
		return npmPackage{}, err
	}
	if a.status == http.StatusNotFound {
		return npmPackage{tag: npmTag(r.version, nil)}, nil
	}
	if a.status != http.StatusOK {
		return npmPackage{}, fmt.Errorf("HTTP %d", a.status)
	}
	var found struct {
		Versions    map[string]*npmVersion
		Maintainers []struct{ Name string }
	}
	if err := json.Unmarshal(a.body, &found); err != nil {
		return npmPackage{}, err
	}
	p := npmPackage{there: found.Versions[r.bare]}
	for _, m := range found.Maintainers {
		p.owners = append(p.owners, m.Name)
	}
	var versions []string
	for v := range found.Versions {
		versions = append(versions, "v"+v)
	}
	p.tag = npmTag(r.version, versions)
	return p, nil
}

// npmTag: `npm install` takes latest, so only the highest final version gets it.
func npmTag(version string, others []string) string {
	if semver.Prerelease(version) != "" {
		return "next"
	}
	for _, v := range others {
		if semver.Prerelease(v) == "" && semver.Compare(v, version) > 0 {
			return "release-" + semver.MajorMinor(version)[1:]
		}
	}
	return "latest"
}

// prepareClients builds the packages, compares them with what is public, and
// tries them when there is something to upload.
func (r *release) prepareClients(ctx context.Context) error {
	r.step("Packages for PyPI and npm, from commit " + r.state.commit[:12])
	if err := r.buildClients(ctx); err != nil {
		return err
	}
	if r.dry {
		r.packages.missing = r.packages.python
		return r.tryClients(ctx)
	}
	if err := errors.Join(r.comparePyPI(ctx), r.compareNPM(ctx)); err != nil {
		return err
	}
	if r.packages.complete() {
		return nil
	}
	return r.tryClients(ctx)
}

func (r *release) buildClients(ctx context.Context) error {
	src := clientsDir + "/src"
	version := "VERSION=" + r.version
	for _, c := range []command{
		{args: []string{"rm", "-rf", clientsDir}},
		{args: []string{"mkdir", "-p", src}},
		{args: []string{"git", "archive", "--format=tar", "-o", clientsDir + "/src.tar", r.state.commit}},
		{args: []string{"tar", "-xf", clientsDir + "/src.tar", "-C", src}},
		{args: []string{"rm", clientsDir + "/src.tar"}},
		{args: []string{"scripts/task", "build", version, "--", "python", "sdk-ts"}, dir: src, screen: true},
	} {
		c.effect = works
		if _, err := r.do(ctx, c); err != nil {
			return err
		}
	}
	// By name, so that a package with another version stops it here.
	py := "platypus_client-" + pythonVersion(r.bare)
	r.packages = packages{
		python: []string{src + "/build/python/" + py + "-py3-none-any.whl", src + "/build/python/" + py + ".tar.gz"},
		npm:    src + "/build/sdk-ts/" + pkg + "-" + r.bare + ".tgz",
		npmTag: r.packages.npmTag,
	}
	if r.dry {
		return nil
	}
	for _, f := range append([]string{r.packages.npm}, r.packages.python...) {
		if _, err := os.Stat(filepath.Join(r.root, f)); err != nil {
			return fmt.Errorf("the build did not make %s", f)
		}
	}
	return nil
}

// tryClients runs their tests, and installs the packages once as a user does.
func (r *release) tryClients(ctx context.Context) error {
	r.step("Tests and a trial of the packages")
	p := r.packages
	try, src := clientsDir+"/try", clientsDir+"/src"
	commands := []command{{args: []string{"scripts/task", "check", "--", "python", "sdk-ts"}, dir: src, screen: true}}
	if len(p.missing) > 0 {
		uv := clientsDir + "/uv"
		commands = append(commands,
			command{args: []string{r.python(), "-m", "venv", try}},
			command{args: []string{try + "/bin/pip", "install", "--quiet", "--disable-pip-version-check", p.python[0]}},
			command{args: []string{try + "/bin/python", "-c", "import platypus_client"}},
			command{args: []string{r.python(), "-m", "venv", uv}},
			command{args: []string{uv + "/bin/pip", "install", "--quiet", "--disable-pip-version-check", "--require-hashes", "-r", src + "/sdk/python/requirements-publish.txt"}},
			command{args: []string{uv + "/bin/uv", "--version"}})
	}
	if !p.npmThere {
		npm := clientsDir + "/try-npm"
		commands = append(commands,
			command{args: []string{"mkdir", "-p", npm}},
			command{args: []string{"npm", "install", "--no-audit", "--no-fund", "--prefix", npm, "./" + p.npm}},
			command{args: []string{"node", "--input-type=module", "-e", `await import("` + pkg + `")`}, dir: npm})
	}
	for _, c := range commands {
		c.effect = works
		if _, err := r.do(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

// comparePyPI looks which files PyPI has of this version. One with another
// content stops the release: nobody can replace it.
func (r *release) comparePyPI(ctx context.Context) error {
	p := &r.packages
	there, err := r.onPyPI(ctx)
	if err != nil {
		return fmt.Errorf("PyPI does not answer: %w", err)
	}
	p.missing = nil
	ours := map[string]bool{}
	for _, file := range p.python {
		ours[path.Base(file)] = true
		public := find(there, path.Base(file))
		if public == nil {
			p.missing = append(p.missing, file)
			continue
		}
		if err := r.sameAs(ctx, file, public.URL, func(data []byte) bool {
			sum := sha256.Sum256(data)
			return hex.EncodeToString(sum[:]) == public.Digests.SHA256
		}); err != nil {
			return fmt.Errorf("PyPI: %w", err)
		}
	}
	for _, f := range there {
		if !ours[f.Filename] {
			return fmt.Errorf("PyPI: %s: %w", f.Filename, errOther)
		}
	}
	return nil
}

func (r *release) compareNPM(ctx context.Context) error {
	p := &r.packages
	npm, err := r.onNPM(ctx)
	if err != nil {
		return fmt.Errorf("npm does not answer: %w", err)
	}
	p.npmTag, p.npmThere = npm.tag, npm.there != nil
	if npm.there == nil {
		return nil
	}
	if err := r.sameAs(ctx, p.npm, npm.there.Dist.Tarball, func(data []byte) bool {
		sum := sha512.Sum512(data)
		return "sha512-"+base64.StdEncoding.EncodeToString(sum[:]) == npm.there.Dist.Integrity
	}); err != nil {
		return fmt.Errorf("npm: %w", err)
	}
	return nil
}

func find(files []pypiFile, name string) *pypiFile {
	for i := range files {
		if files[i].Filename == name {
			return &files[i]
		}
	}
	return nil
}

var errOther = errors.New("this version is there with other content, and a version can never be replaced. Look at who uploaded it; the way out is the next version")

// sameAs is nil when the public file is ours. Another Python or Node packs the
// same files into other bytes, so what differs is unpacked and compared.
func (r *release) sameAs(ctx context.Context, file, public string, same func([]byte) bool) error {
	data, err := os.ReadFile(filepath.Join(r.root, file))
	if err != nil {
		return err
	}
	if same(data) {
		return nil
	}
	if u, err := url.Parse(public); err != nil || u.Scheme != "https" && !strings.HasPrefix(public, "http://127.0.0.1:") {
		return fmt.Errorf("%q is no address to compare %s with", public, path.Base(file))
	}
	a, err := r.get(ctx, public)
	if err != nil {
		return err
	}
	if a.status != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", public, a.status)
	}
	difference, err := compareArchives(data, a.body)
	if err != nil {
		return fmt.Errorf("%s: %w", path.Base(file), err)
	}
	if difference != "" {
		return fmt.Errorf("%s: %w (%s)", path.Base(file), errOther, difference)
	}
	return nil
}

func (r *release) publishPyPI(ctx context.Context) (result, error) {
	link := "https://pypi.org/project/" + pkg + "/" + pythonVersion(r.bare) + "/"
	if r.packages.withoutPy {
		return result{state: leftOut, note: "no token was given"}, nil
	}
	if !r.dry {
		if err := r.comparePyPI(ctx); err != nil {
			return result{}, err
		}
	}
	if len(r.packages.missing) == 0 {
		return result{state: already, link: link}, nil
	}
	// Nothing of its settings on this machine decides where the token goes.
	args := []string{clientsDir + "/uv/bin/uv", "publish", "--no-config", "--publish-url", r.at.pypiUpload,
		"--trusted-publishing", "never", "--keyring-provider", "disabled"}
	_, err := r.do(ctx, command{effect: publishes, screen: true, token: r.token, args: append(args, r.packages.missing...)})
	return r.uploaded(ctx, link, err, r.comparePyPI, func() bool { return len(r.packages.missing) == 0 },
		"uv could not upload to PyPI; what PyPI said is above. With a wrong or an old token: make a new one, then")
}

func (r *release) publishNPM(ctx context.Context) (result, error) {
	link := "https://www.npmjs.com/package/" + pkg + "/v/" + r.bare
	if !r.dry {
		if err := r.compareNPM(ctx); err != nil {
			return result{}, err
		}
	}
	if r.packages.npmThere {
		return result{state: already, link: link}, nil
	}
	// A login from before the release, hours ago, may have ended.
	if _, err := r.npmUser(ctx); err != nil && !r.dry {
		r.say("The login to npm has ended. npm asks for a new one:")
		if _, err := r.do(ctx, command{effect: works, screen: true, args: []string{"npm", "login", "--registry=" + r.at.npm}}); err != nil {
			return result{}, fmt.Errorf("no login to npm: %w", err)
		}
	}
	r.say("npm may ask for a one-time code, or show an address to confirm it in the browser.")
	_, err := r.do(ctx, command{effect: publishes, screen: true, args: []string{"npm", "publish", "./" + r.packages.npm,
		"--registry=" + r.at.npm, "--access=public", "--tag=" + r.packages.npmTag}})
	return r.uploaded(ctx, link, err, r.compareNPM, func() bool { return r.packages.npmThere },
		"npm could not publish; what it said is above. Repair it, then")
}

// uploaded looks whether it is public now. That counts, and not what the program
// said: the answer to an upload can be lost.
func (r *release) uploaded(ctx context.Context, link string, failure error, compare func(context.Context) error, isThere func() bool, advice string) (result, error) {
	if r.dry {
		return result{state: done, link: link}, nil
	}
	// The registries show a new version late, so a failure waits too.
	tries := 12
	if failure != nil {
		r.say("Looking for a minute whether it arrived all the same.")
		tries = 7
	}
	for try := range tries {
		if try > 0 {
			r.pause(ctx, 10*time.Second)
		}
		if err := compare(ctx); err == nil && isThere() {
			return result{state: done, link: link}, nil
		} else if errors.Is(err, errOther) {
			return result{}, err
		}
	}
	if failure != nil {
		return result{}, fmt.Errorf("%s: scripts/task release:clients VERSION=%s\n%w", advice, r.version, failure)
	}
	return result{state: done, link: link, note: "uploaded, and not to be seen yet: look again in some minutes"}, nil
}
