// Package vulnerabilities finds the installed packages of a host that have a
// known vulnerability (#603, docs/design/known-vulnerabilities.md). It reads
// what the distributions publish in the OSV format and compares versions as
// their package managers do. Nothing here asks a host or connects.
package vulnerabilities

import (
	"regexp"
	"slices"
	"strings"
)

// Source is one distribution and the file with its vulnerabilities.
type Source struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`

	// ecosystem finds the release in the ecosystem of a record.
	ecosystem *regexp.Regexp
	// version finds the release in the version of a host.
	version *regexp.Regexp
	// ids start the records that count.
	ids []string
	// The records name what is installed (binary), what it was built from
	// (source), or some this and some that.
	binary, source bool
	// rpm: Red Hat's family, see Entry.Fixed.
	rpm     bool
	compare func(a, b string) int
	valid   *regexp.Regexp
}

const osvBucket = "https://osv-vulnerabilities.storage.googleapis.com/"

var (
	major      = regexp.MustCompile(`^([0-9]+)`)
	majorMinor = regexp.MustCompile(`^([0-9]+\.[0-9]+)`)
	anyVersion = regexp.MustCompile(`^[0-9A-Za-z.+~^:_-]+$`)
)

// Sources are the distributions there is data for. The files that OSV has for
// single releases, such as Debian:12, are from 2024 and never change.
var Sources = []*Source{
	{
		ID: "debian", Name: "Debian", URL: osvBucket + "Debian/all.zip",
		ecosystem: regexp.MustCompile(`^Debian:([0-9]+)$`), version: major,
		ids: []string{debianCVE, "DSA-", "DLA-"}, source: true, compare: compareDeb, valid: anyVersion,
	},
	{
		// OSV has the same records in 975 MB.
		ID: "ubuntu", Name: "Ubuntu", URL: "https://security-metadata.canonical.com/osv/osv-all.tar.xz",
		ecosystem: regexp.MustCompile(`^Ubuntu:(?:Pro:)?([0-9]+\.[0-9]+)(?::LTS)?$`), version: majorMinor,
		ids: []string{"UBUNTU-CVE-"}, source: true, compare: compareDeb, valid: anyVersion,
	},
	{
		ID: "alpine", Name: "Alpine Linux", URL: osvBucket + "Alpine/all.zip",
		ecosystem: regexp.MustCompile(`^Alpine:v([0-9]+\.[0-9]+)$`), version: majorMinor,
		ids: []string{"ALPINE-CVE-"}, source: true, compare: compareAPK, valid: apkVersion,
	},
	{
		ID: "rocky", Name: "Rocky Linux", URL: osvBucket + "Rocky%20Linux/all.zip",
		ecosystem: regexp.MustCompile(`^Rocky Linux:([0-9]+)$`), version: major,
		ids: []string{"RLSA-"}, source: true, binary: true, rpm: true, compare: compareRPM, valid: anyVersion,
	},
	{
		ID: "almalinux", Name: "AlmaLinux", URL: osvBucket + "AlmaLinux/all.zip",
		ecosystem: regexp.MustCompile(`^AlmaLinux:([0-9]+)$`), version: major,
		ids: []string{"ALSA-"}, binary: true, rpm: true, compare: compareRPM, valid: anyVersion,
	},
	{
		ID: "redhat", Name: "Red Hat Enterprise Linux", URL: osvBucket + "Red%20Hat/all.zip",
		// Not those with extended support (enterprise_linux_eus).
		ecosystem: regexp.MustCompile(`^Red Hat:enterprise_linux:([0-9]+)(?:[.:]|$)`), version: major,
		ids: []string{"RHSA-"}, source: true, binary: true, rpm: true, compare: compareRPM, valid: anyVersion,
	},
}

// SourceOf returns the source called id, nil when there is none.
func SourceOf(id string) *Source {
	i := slices.IndexFunc(Sources, func(s *Source) bool { return s.ID == id })
	if i < 0 {
		return nil
	}
	return Sources[i]
}

// ReleaseOf returns the source for a host by its platform and version, such as
// debian and 12.5, and the release as the source has it. nil: there is no data.
func ReleaseOf(platform, version string) (*Source, string) {
	s := SourceOf(strings.ToLower(platform))
	if s == nil {
		return nil, ""
	}
	m := s.version.FindStringSubmatch(version)
	if m == nil {
		return nil, ""
	}
	return s, m[1]
}
