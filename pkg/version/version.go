// Package version is the single source of truth for the build version
// of every Platypus binary (server, agent, CLI).
//
// Release builds inject the git tag at link time:
//
//	-ldflags "-X github.com/WangYihang/Platypus/pkg/version.Version=v2.0.0-rc.1
//	          -X github.com/WangYihang/Platypus/pkg/version.Commit=<sha>
//	          -X github.com/WangYihang/Platypus/pkg/version.Date=<RFC 3339>"
//
// (goreleaser and `task build` do this). A build without those flags,
// such as `go run` or `go build`, reports a dev version derived from
// the VCS stamp Go embeds: v0.0.0-dev+<short sha>. The --version flag,
// the platypus_build_info metric, agent sysinfo and the release
// fetcher all read Version from here.
package version

import (
	"encoding/json"
	"os"
	"runtime/debug"
	"strings"

	"golang.org/x/mod/semver"
)

// DevVersion is the version reported by builds that were not given
// one at link time. Its "-dev" pre-release suffix marks it as unreleased.
const DevVersion = "v0.0.0-dev"

var (
	// Version is the release tag (vMAJOR.MINOR.PATCH[-pre]) set via
	// -ldflags, or DevVersion+"+<short sha>" for unreleased builds.
	Version = DevVersion
	// Commit is the git commit hash of the build.
	Commit = ""
	// Date is the build date (RFC 3339).
	Date = ""
	// Repo is the canonical "<org>/<repo>" path on GitHub. The frontend
	// links to /releases/tag/<Version>, and the server fetches agent
	// binaries from that repository's releases. Override with
	// -ldflags -X github.com/WangYihang/Platypus/pkg/version.Repo=<path>
	// when forking.
	Repo = "WangYihang/Platypus"
)

func init() {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		fill("", "", false)
		return
	}
	var rev, at string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.time":
			at = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	fill(rev, at, dirty)
}

// fill completes the variables -ldflags left unset from the VCS stamp.
func fill(rev, at string, dirty bool) {
	if Commit == "" {
		Commit = rev
	}
	if Commit == "" {
		Commit = "unknown"
	}
	if Date == "" {
		Date = at
	}
	if Date == "" {
		Date = "1970-01-01T00:00:00Z"
	}
	if Version == DevVersion {
		Version = devVersion(rev, dirty)
	}
}

// devVersion renders v0.0.0-dev+<short sha>[.dirty], or the bare
// DevVersion when the build carries no VCS stamp.
func devVersion(rev string, dirty bool) string {
	if rev == "" {
		return DevVersion
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	v := DevVersion + "+" + rev
	if dirty {
		v += ".dirty"
	}
	return v
}

// IsDev reports whether v is an unreleased (dev) build version, for
// which there is no GitHub Release to fetch artifacts from.
func IsDev(v string) bool {
	return v == "" || strings.HasPrefix(v, DevVersion)
}

// Canonical returns v as the "vMAJOR.MINOR.PATCH[-pre][+build]" that
// package semver understands; the "v" may be missing (0.0.0-dev, as local
// agent releases are named). It is "" when v is not a version.
func Canonical(v string) string {
	v = strings.TrimSpace(v)
	if v != "" && !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return ""
	}
	return v
}

// Compare orders versions by semantic versioning: 1.9.0 < 1.10.0, and
// 2.0.0-rc.1 < 2.0.0-rc.2 < 2.0.0; build metadata does not count. What is
// not a version sorts before every one, and two such as strings. It is
// the one order for the server, the agents and the plugins.
func Compare(a, b string) int {
	va, vb := Canonical(a), Canonical(b)
	if va == "" && vb == "" {
		return strings.Compare(a, b)
	}
	return semver.Compare(va, vb)
}

// OlderRelease reports whether v is a release from before current. Dev
// builds and what is not a version have no place in that order: false.
func OlderRelease(v, current string) bool {
	if Canonical(v) == "" || strings.Contains(semver.Prerelease(Canonical(v)), "dev") {
		return false
	}
	return Compare(v, current) < 0
}

// IsPrerelease reports whether v carries a pre-release suffix
// (v2.0.0-rc.1). Build metadata after "+" is ignored.
func IsPrerelease(v string) bool {
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	return strings.Contains(v, "-")
}

// GetVersion returns the version information as a JSON object.
func GetVersion() (string, error) {
	info := map[string]string{
		"version": Version,
		"commit":  Commit,
		"date":    Date,
	}
	jsonData, err := json.Marshal(info)
	if err != nil {
		return "", err
	}
	return string(jsonData), nil
}

// PrintVersion prints the version information and exits.
func PrintVersion() {
	versionString, _ := GetVersion()
	_, _ = os.Stderr.WriteString(versionString)
	os.Exit(0)
}
