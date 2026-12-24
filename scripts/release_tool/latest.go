package main

import "golang.org/x/mod/semver"

// isLatest says whether version is what install.sh would install once it is
// published beside tags: it is final, and no final one is higher.
func isLatest(version string, tags []string) bool {
	for _, tag := range tags {
		if semver.Prerelease(tag) == "" && semver.Compare(tag, version) > 0 {
			return false
		}
	}
	return semver.Prerelease(version) == ""
}
