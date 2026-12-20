package agent

import (
	"strings"

	"golang.org/x/mod/semver"
)

// Anti-rollback for self-upgrade. A signed manifest stays valid
// forever, so without this check anyone able to answer the agent's
// manifest request (a compromised or malicious server, or whatever
// sits in front of it) could replay an older signed release and walk
// the agent back to a version with known bugs. The agent therefore
// only installs a manifest whose version is strictly newer than the
// build it is running.
//
// The server has no downgrade operation, so there is no override.
// Downgrading an agent means reinstalling it from an install command.

// canonicalSemver returns v as a "vMAJOR.MINOR.PATCH[-pre][+build]"
// string semver understands, accepting the unprefixed "1.6.0" form
// dev releases use. Returns "" when v is not a valid version.
func canonicalSemver(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return ""
	}
	return v
}

// isDevBuild reports whether v is an unreleased build (pre-release
// identifiers containing "dev", e.g. v0.0.0-dev+abc123). Dev builds
// may reinstall the same version so `task release:dev` can push a
// rebuilt tree to dev agents; release builds never can.
func isDevBuild(v string) bool {
	pre := semver.Prerelease(v)
	return strings.Contains(pre, "dev")
}

// checkUpgradeVersion refuses a manifest version that is not strictly
// newer than the running one. Pre-releases order the semver way:
// v2.0.0-rc.1 < v2.0.0-rc.2 < v2.0.0. Build metadata (+sha) is
// ignored. An unparseable version on either side is refused: the
// agent cannot prove the upgrade is not a rollback.
func checkUpgradeVersion(running, candidate string) *upgradeError {
	cur := canonicalSemver(running)
	if cur == "" {
		return upgradeErrf("version_invalid",
			"running agent version %q is not a semantic version; cannot rule out a rollback", running)
	}
	next := canonicalSemver(candidate)
	if next == "" {
		return upgradeErrf("version_invalid",
			"manifest version %q is not a semantic version", candidate)
	}
	switch c := semver.Compare(next, cur); {
	case c > 0:
		return nil
	case c == 0 && isDevBuild(cur):
		return nil
	default:
		return upgradeErrf("version_not_newer",
			"manifest version %s is not newer than the running %s; downgrades and reinstalls are refused (reinstall the agent to go back)",
			candidate, running)
	}
}
