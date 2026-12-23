package vulnerabilities

import (
	"cmp"
	"regexp"
	"strings"
)

// Package is one that is installed on a host.
type Package struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Source is what it was built from, empty when not known. SourceVersion is
	// its version when that is another; of rpm it lacks the epoch.
	Source        string `json:"source,omitempty"`
	SourceVersion string `json:"source_version,omitempty"`
}

// Match is a vulnerability of an installed package.
type Match struct {
	// ID is that of the vulnerability, such as CVE-2023-38545.
	ID string
	// Package is what the installed ones were built from, or, when that is not
	// known, the installed one.
	Package, Installed string
	Severity           string
	// Fixed is the next version that repairs it, empty when there is none yet.
	// Pro is the one that needs Ubuntu Pro.
	Fixed, Pro string
}

// judged is a version of a package to look up by the name that the records use.
type judged struct{ lookup, item, version string }

// Match returns the vulnerabilities of packages, each once for what they were
// built from. entries returns those of a name in the host's release. unknown is
// how many packages could not be judged, as the host did not say what they
// were built from.
func (s *Source) Match(packages []Package, entries func(name string) []Entry) (out []Match, unknown int) {
	list, unknown := s.judged(packages)
	seen := map[[2]string]bool{}
	for _, p := range list {
		for _, e := range entries(p.lookup) {
			fixed, affected := s.repair(p, &e)
			if key := [2]string{p.item, e.ID}; affected && !seen[key] {
				seen[key] = true
				out = append(out, Match{ID: e.ID, Package: p.item, Installed: p.version, Severity: e.Severity, Fixed: fixed, Pro: e.Pro})
			}
		}
	}
	return out, unknown
}

// judged returns each name once, in its oldest version, but of the kernel the
// newest: the old ones stay installed to go back to.
func (s *Source) judged(packages []Package) (out []judged, unknown int) {
	at := map[string]int{}
	add := func(p judged, newest bool) {
		if !s.valid.MatchString(p.version) {
			return
		}
		i, there := at[p.lookup]
		if !there {
			at[p.lookup] = len(out)
			out = append(out, p)
			return
		}
		c := s.compare(p.version, out[i].version)
		if c < 0 && !newest || c > 0 && newest {
			out[i] = p
		}
	}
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
		if own := source.item == "" || p.SourceVersion != ""; s.binary && !(inModule && own) {
			add(judged{p.Name, cmp.Or(source.item, p.Name), p.Version}, image)
		}
		switch {
		case source.item == "":
			if s.source || inModule {
				unknown++
			}
		case s.source && !(s.rpm && p.SourceVersion != "") && !(s.binary && source.item == p.Name):
			add(source, image)
		}
	}
	return out, unknown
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
