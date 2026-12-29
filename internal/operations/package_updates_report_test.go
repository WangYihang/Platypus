package operations

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// Captured from dnf 4 and dnf 5.
func TestParseUpdateReportOfDnf(t *testing.T) {
	for name, want := range map[string]struct {
		updated int
		one     PackageChange
	}{
		"check-rocky9.txt":   {29, PackageChange{Name: "openssl.x86_64", From: "1:3.5.9-1.el9_9", To: "1:3.5.10-1.el9_9"}},
		"check-fedora41.txt": {2, PackageChange{Name: "xz-libs.x86_64", From: "1:5.8.1-2.fc41", To: "1:5.8.1-4.fc41"}},
	} {
		raw, err := os.ReadFile(filepath.Join("testdata/package_updates", name))
		if err != nil {
			t.Fatal(err)
		}
		r := parseUpdateReport(string(raw))
		if r.state != updateRunEnded || r.Updated != want.updated || r.Added+r.Removed != 0 || !slices.Contains(r.Changes, want.one) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestParseUpdateReport(t *testing.T) {
	for name, c := range map[string]struct {
		out  string
		want PackageUpdates
	}{
		"apt check": {
			"state ended\ncode 0\nmanager apt\nnote lists_failed\nheld tar\n" +
				"plan Inst libc6 [2.36-9] (2.36-9+deb12u15 Debian-Security:12/oldstable-security [amd64]) []\n" +
				"plan Inst linux-image-6.1.0-9 (6.1.99-1 Debian:12.15/oldstable [amd64])\nplan Remv old-one [1.0]\nlog\nplan Inst not this\n",
			PackageUpdates{
				Manager: "apt", Updated: 1, Added: 1, Removed: 1, Held: []string{"tar"}, ListsFailed: true, Log: "plan Inst not this",
				Changes: []PackageChange{{"libc6", "2.36-9", "2.36-9+deb12u15"}, {"linux-image-6.1.0-9", "", "6.1.99-1"}, {"old-one", "1.0", ""}},
			},
		},
		"dnf names that wrap": {
			"manager dnf\nplan Installing:\nplan  kernel-core  x86_64  6.2-1  updates  17 M\nplan Upgrading:\nplan  a-very-long-name-of-a-package\n" +
				"plan               noarch  2-1  updates  1 k\nplan      replacing  other.noarch 1-1\nplan Removing dependent packages:\nplan  gone  i686  1-1  @updates  1 k\n" +
				"plan Skipping packages with broken dependencies:\nplan  broken  x86_64  3-1  updates  1 k\n" +
				"was a-very-long-name-of-a-package.noarch 1-1\nwas kernel-core.x86_64 6.1-1\n",
			PackageUpdates{Manager: "dnf", Updated: 1, Added: 1, Removed: 2, Changes: []PackageChange{
				{"a-very-long-name-of-a-package.noarch", "1-1", "2-1"}, {"gone.i686", "1-1", ""}, {"kernel-core.x86_64", "", "6.2-1"}, {"other.noarch", "1-1", ""},
			}},
		},
		"dnf 5 replaces": {
			"manager dnf\nplan Upgrading:\nplan  xz x86_64 2-1 updates 1 k\nplan    replacing xz x86_64 1-1 updates 1 k\nplan    replacing old-xz noarch 1-1 updates 1 k\n" +
				"was old-xz.noarch 1-1\nwas xz.x86_64 1-1\n",
			PackageUpdates{Manager: "dnf", Updated: 1, Removed: 1, Changes: []PackageChange{{"old-xz.noarch", "1-1", ""}, {"xz.x86_64", "1-1", "2-1"}}},
		},
		"install": {
			"manager dnf\n- bash.x86_64 1\n+ bash.x86_64 2\n+ kernel-core.x86_64 6.2-1\n- gone.noarch 1\nkept /etc/b\nkept /etc/a\nkept /etc/b\n",
			PackageUpdates{Manager: "dnf", Updated: 1, Added: 1, Removed: 1, KeptFiles: []string{"/etc/a", "/etc/b"}, Changes: []PackageChange{
				{"bash.x86_64", "1", "2"}, {"gone.noarch", "1", ""}, {"kernel-core.x86_64", "", "6.2-1"},
			}},
		},
	} {
		if got := parseUpdateReport(c.out).PackageUpdates; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, c.want)
		}
	}
}
