package vulnerabilities

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Package is one that is installed on a host, as its stored list has it.
type Package struct {
	Name    string `json:"name"`
	Version string `json:"value"`
	// Source is what it was built from, empty when not known. SourceVersion is
	// its version when that is another; of rpm it lacks the epoch.
	Source        string `json:"source,omitempty"`
	SourceVersion string `json:"source_version,omitempty"`
}

// judged is a version of a package to look up by the name that the records use.
type judged struct{ lookup, item, version string }

// release finds the vulnerabilities of packages in one release.
type release struct {
	*Source
	name string
	// entries returns those of a name.
	entries func(name string) []Entry
	// known are the results so far: most hosts have the same versions.
	known map[string]*storage.VulnerablePackage
}

// match returns the packages of list, which judged returned, that have
// vulnerabilities, each once for what they were built from.
func (r *release) match(list []judged) (out []*storage.VulnerablePackage) {
	at := map[string]int{}
	var groups [][]judged
	for _, p := range list {
		i, there := at[p.item]
		if !there {
			i = len(groups)
			at[p.item], groups = i, append(groups, nil)
		}
		groups[i] = append(groups[i], p)
	}
	for _, g := range groups {
		key := fmt.Sprint(g)
		found, there := r.known[key]
		if !there {
			found = r.of(g)
			r.known[key] = found
		}
		if found != nil {
			out = append(out, found)
		}
	}
	return out
}

// of returns what the versions of one item have, nil when that is nothing.
func (r *release) of(list []judged) *storage.VulnerablePackage {
	out := &storage.VulnerablePackage{Package: list[0].item}
	seen := map[string]bool{}
	for _, p := range list {
		for _, e := range r.entries(p.lookup) {
			fixed, affected := r.repair(p, &e)
			if !affected || seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			out.Installed = cmp.Or(out.Installed, p.version)
			out.Found = append(out.Found, storage.PackageVulnerability{ID: e.ID, Severity: e.Severity, Fixed: fixed, Pro: e.Pro, Since: e.Since})
		}
	}
	if out.Found == nil {
		return nil
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %s %+v", r.ID, r.name, *out))
	out.ID = hex.EncodeToString(sum[:16])
	return out
}

// judgedList has each name once, in its oldest version, but of the kernel the
// newest: the old ones stay installed to go back to.
type judgedList struct {
	source *Source
	list   []judged
	at     map[string]int
}

func (l *judgedList) add(p judged, newest bool) {
	if !l.source.valid.MatchString(p.version) {
		return
	}
	i, there := l.at[p.lookup]
	if !there {
		l.at[p.lookup] = len(l.list)
		l.list = append(l.list, p)
		return
	}
	if c := l.source.compare(p.version, l.list[i].version); c < 0 && !newest || c > 0 && newest {
		l.list[i] = p
	}
}

// judged returns what of the packages is compared, and how many could not be, as
// the host did not say what they were built from.
func (s *Source) judged(packages []Package) (list []judged, unknown int) {
	l := judgedList{source: s, at: map[string]int{}}
	for i := range packages {
		p := &packages[i]
		image := kernelImage.MatchString(p.Name)
		if !image && kernelPart.MatchString(p.Name) {
			continue
		}
		source := p.source(image)
		inModule := strings.Contains(p.Version, module)
		// A version of its own, as npm has one in the module of Node.js, does not
		// say which stream it is of.
		if own := source.item == "" || p.SourceVersion != ""; s.binary && (!inModule || !own) {
			l.add(judged{p.Name, cmp.Or(source.item, p.Name), p.Version}, image)
		}
		if source.item == "" && (s.source || inModule) {
			unknown++
		}
		if s.bySource(p, source.item) {
			l.add(source, image)
		}
	}
	return l.list, unknown
}

// bySource says whether the records may name what p was built from, other than by
// its own name.
func (s *Source) bySource(p *Package, source string) bool {
	return source != "" && s.source && (!s.rpm || p.SourceVersion == "") && (!s.binary || source != p.Name)
}

var (
	// kernelImage is the package that has the kernel itself.
	kernelImage = regexp.MustCompile(`^(linux-image-(unsigned-)?[0-9].*|kernel-core|kernel)$`)
	// kernelPart is built from the kernel but does not run as one: headers, tools
	// and modules.
	kernelPart = regexp.MustCompile(`^(linux-(libc-dev|headers|modules|image|tools|cloud-tools|buildinfo|kbuild|compiler|config|support|perf|doc|source|generic|virtual|lib)|kernel-|bpftool$|perf$|python3-perf$|libcpupower|rtla$|rv$)`)
	// linuxSigned is what the signed kernels are built from, linux for the data.
	linuxSigned = regexp.MustCompile(`^linux-signed(-amd64|-arm64|-i386|-armhf)?`)
)

// source is what p was built from, without an item when that is not known.
func (p *Package) source(image bool) judged {
	name, version := p.Source, cmp.Or(p.SourceVersion, p.Version)
	if image && linuxSigned.MatchString(name) {
		// The signed kernel has a version of its own as a source package.
		name, version = linuxSigned.ReplaceAllString(name, "linux"), p.Version
	}
	return judged{name, name, version}
}

var (
	// module is in the version of a package from a module, of which several
	// streams get repairs side by side.
	module = ".module"
	// stream is the start of a version that names it, such as 8.2 of PHP, or 18
	// of what byMajor has.
	stream  = regexp.MustCompile(`^(?:[0-9]+:)?([0-9]+)(?:\.[0-9]+)?`)
	byMajor = regexp.MustCompile(`^(nodejs|postgresql|redis)`)
	// minorRelease is the part of a version that says for which it was built.
	minorRelease = regexp.MustCompile(`\.el[0-9]+(_[0-9]+)?`)
)

// repair returns the next version that repairs e, empty when there is none yet,
// and whether version has the vulnerability.
func (s *Source) repair(p judged, e *Entry) (fixed string, affected bool) {
	version := p.version
	switch {
	case e.From != "" && (!s.valid.MatchString(e.From) || s.compare(version, e.From) < 0):
		return "", false
	case e.Pro != "" && s.compare(version, e.Pro) >= 0:
		return "", false
	case e.Fixed == "":
		return "", true
	}
	for f := range strings.FieldsSeq(e.Fixed) {
		switch {
		case !s.valid.MatchString(f) || s.rpm && !sameStream(p.lookup, version, f):
		case s.compare(version, f) < 0:
			// They are in order, so this is the next.
			return f, true
		case !s.rpm || minorRelease.FindString(f) == minorRelease.FindString(version):
			return "", false
		}
		// A repair of 9.8 is older than a package of 9.9 that lacks it.
	}
	return "", false
}

// sameStream says whether two versions are of one stream of a module, or neither
// is of a module. As a host does not say which it uses, the start of the
// version has to do.
func sameStream(name, a, b string) bool {
	inModule := strings.Contains(a, module)
	if inModule != strings.Contains(b, module) {
		return false
	}
	of := func(version string) string {
		m := stream.FindStringSubmatch(version)
		switch {
		case m == nil:
			return ""
		case byMajor.MatchString(name):
			return m[1]
		}
		return m[0]
	}
	return !inModule || of(a) == of(b)
}
