package vulnerabilities

import (
	"archive/zip"
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// matches reads records as the file of a source has them, and says what is
// found of packages in a release, as "CVE package installed severity fixed pro".
func matches(t *testing.T, source, name string, records map[string]string, packages ...Package) ([]string, int) {
	t.Helper()
	s := SourceOf(source)
	data, err := s.Read(context.Background(), zipOf(t, records), func(r string) bool { return r == name })
	if err != nil {
		t.Fatal(err)
	}
	of := release{Source: s, name: name, entries: func(p string) []Entry { return data.Entries(name, p) }, known: map[string]*storage.VulnerablePackage{}}
	list, unknown := s.judged(packages)
	found := of.match(list)
	var out []string
	for _, p := range found {
		for _, v := range p.Found {
			out = append(out, fmt.Sprintf("%s %s %s %s %s %s", v.ID, p.Package, p.Installed, cmp.Or(v.Severity, "-"), cmp.Or(v.Fixed, "-"), cmp.Or(v.Pro, "-")))
		}
	}
	slices.Sort(out)
	return out, unknown
}

// zipOf is a file with the records, by their ids.
func zipOf(t *testing.T, records map[string]string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "all.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for id, body := range records {
		w, _ := z.Create(id + ".json")
		_, _ = fmt.Fprintf(w, `{"id":%q,%s}`, id, body)
	}
	if err := cmp.Or(z.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return file
}

// affected is a record of one CVE and one package.
func affected(cve, ecosystem, pkg, events, more string) string {
	return fmt.Sprintf(`"upstream":[%q],"affected":[{"package":{"ecosystem":%q,"name":%q},"ranges":[{"events":[%s]}]%s}]`, cve, ecosystem, pkg, events, more)
}

const since0 = `{"introduced":"0"}`

func fixedIn(v string) string { return since0 + `,{"fixed":"` + v + `"}` }

func TestMatch(t *testing.T) {
	cvss := `,"severity":[{"type":"CVSS_V3","score":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}]`
	for _, c := range []struct {
		name, source, release string
		records               map[string]string
		packages              []Package
		want                  []string
		unknown               int
	}{
		{
			name: "source package and backported repair", source: "debian", release: "12",
			records: map[string]string{
				"DEBIAN-CVE-1": affected("CVE-1", "Debian:12", "openssl", fixedIn("3.0.11-1~deb12u2"), "") + cvss,
				"DEBIAN-CVE-2": affected("CVE-2", "Debian:12", "openssl", fixedIn("3.0.9-1"), ""),
				"DEBIAN-CVE-3": affected("CVE-3", "Debian:12", "openssl", since0, `,"ecosystem_specific":{"urgency":"unimportant"}`),
				"DEBIAN-CVE-4": affected("CVE-4", "Debian:12", "glibc", since0, ""),
				"DEBIAN-CVE-5": affected("CVE-5", "Debian:13", "openssl", since0, ""),
				"DEBIAN-CVE-6": affected("CVE-6", "Debian:12", "openssl", since0, "") + `,"details":"Rejected reason: a duplicate"`,
				"DEBIAN-CVE-7": affected("CVE-7", "Debian:12", "openssl", since0, "") + `,"withdrawn":"2025-01-01T00:00:00Z"`,
				// The tracker says it all for a release that is supported.
				"DSA-1-1": affected("CVE-8", "Debian:12", "openssl", fixedIn("3.0.12-1"), ""),
			},
			packages: []Package{
				{Name: "libssl3", Version: "3.0.11-1~deb12u1", Source: "openssl"},
				{Name: "openssl", Version: "3.0.11-1~deb12u1", Source: "openssl"},
				{Name: "libc-bin", Version: "2.36-9+deb12u1", Source: "glibc"},
				{Name: "old-plugin", Version: "1.0-1"},
			},
			want: []string{
				"CVE-1 openssl 3.0.11-1~deb12u1 critical 3.0.11-1~deb12u2 -",
				"CVE-4 glibc 2.36-9+deb12u1 - - -",
			},
			unknown: 1,
		},
		{
			name: "advisories of a Debian release that is no longer supported", source: "debian", release: "10",
			records: map[string]string{
				"DEBIAN-CVE-1": affected("CVE-1", "Debian:12", "curl", since0, "") + cvss,
				"DLA-1-1":      affected("CVE-1", "Debian:10", "curl", fixedIn("7.64.0-4+deb10u9"), ""),
				"DLA-2-1":      affected("CVE-1", "Debian:10", "curl", fixedIn("7.64.0-4+deb10u8"), ""),
			},
			packages: []Package{{Name: "libcurl4", Version: "7.64.0-4+deb10u2", Source: "curl"}},
			want:     []string{"CVE-1 curl 7.64.0-4+deb10u2 critical 7.64.0-4+deb10u8 -"},
		},
		{
			name: "only the newest kernel image, by the source of the unsigned one", source: "debian", release: "12",
			records: map[string]string{"DEBIAN-CVE-1": affected("CVE-1", "Debian:12", "linux", fixedIn("6.1.90-1"), "")},
			packages: []Package{
				{Name: "linux-libc-dev", Version: "6.1.10-1", Source: "linux"},
				{Name: "linux-image-6.1.0-10-amd64", Version: "6.1.38-1", Source: "linux-signed-amd64", SourceVersion: "6.1.38+1"},
				{Name: "linux-image-6.1.0-20-amd64", Version: "6.1.85-1", Source: "linux-signed-amd64", SourceVersion: "6.1.85+1"},
			},
			want: []string{"CVE-1 linux 6.1.85-1 - 6.1.90-1 -"},
		},
		{
			name: "Ubuntu Pro and its priority", source: "ubuntu", release: "22.04",
			records: map[string]string{
				"UBUNTU-CVE-1": `"upstream":["CVE-1"],"severity":[{"type":"Ubuntu","score":"low"},{"type":"CVSS_V3","score":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}],"affected":[
					{"package":{"ecosystem":"Ubuntu:22.04:LTS","name":"jq"},"ranges":[{"events":[{"introduced":"0"}]}]},
					{"package":{"ecosystem":"Ubuntu:Pro:22.04:LTS","name":"jq"},"ranges":[{"events":[{"introduced":"0"},{"fixed":"1.6-2.1ubuntu3+esm1"}]}]}]`,
			},
			packages: []Package{{Name: "libjq1", Version: "1.6-2.1ubuntu3", Source: "jq"}},
			want:     []string{"CVE-1 jq 1.6-2.1ubuntu3 low - 1.6-2.1ubuntu3+esm1"},
		},
		{
			name: "older than the vulnerability", source: "alpine", release: "3.10",
			records: map[string]string{
				"ALPINE-CVE-1": affected("CVE-1", "Alpine:v3.10", "openssl", `{"introduced":"1.1.1d-r0"},{"fixed":"1.1.1g-r0"}`, ""),
				"ALPINE-CVE-2": affected("CVE-2", "Alpine:v3.10", "openssl", fixedIn("1.1.1d-r2"), ""),
			},
			packages: []Package{{Name: "libssl1.1", Version: "1.1.1c-r0", Source: "openssl"}},
			want:     []string{"CVE-2 openssl 1.1.1c-r0 - 1.1.1d-r2 -"},
		},
		{
			name: "a repair of another minor release does not count", source: "rocky", release: "9",
			records: map[string]string{
				"RLSA-1": affected("CVE-1", "Rocky Linux:9", "curl", fixedIn("0:7.76.1-31.el9_6.2"), "") + `,"summary":"Moderate: curl"`,
				"RLSA-2": affected("CVE-1", "Rocky Linux:9", "curl", fixedIn("0:7.76.1-40.el9_7.1"), "") + `,"summary":"Important: curl"`,
				"RLSA-3": affected("CVE-2", "Rocky Linux:9", "curl", fixedIn("0:7.76.1-34.el9"), ""),
			},
			packages: []Package{{Name: "libcurl", Version: "7.76.1-34.el9", Source: "curl"}},
			want:     []string{"CVE-1 curl 7.76.1-34.el9 high 0:7.76.1-40.el9_7.1 -"},
		},
		{
			name: "streams of a module", source: "almalinux", release: "8",
			records: map[string]string{
				"ALSA-1": affected("CVE-1", "AlmaLinux:8", "nodejs", fixedIn("1:20.12.2-2.module_el8+1"), ""),
				"ALSA-2": affected("CVE-1", "AlmaLinux:8", "npm", fixedIn("1:10.5.0-1.20.12.2.2.module_el8+1"), ""),
				"ALSA-3": affected("CVE-2", "AlmaLinux:8", "nodejs", fixedIn("1:18.20.2-1.module_el8+1"), ""),
			},
			packages: []Package{
				{Name: "nodejs", Version: "1:18.19.0-1.module_el8+1", Source: "nodejs"},
				{Name: "npm", Version: "1:9.8.0-1.18.19.0.1.module_el8+1", Source: "nodejs", SourceVersion: "18.19.0-1.module_el8+1"},
			},
			want: []string{"CVE-2 nodejs 1:18.19.0-1.module_el8+1 - 1:18.20.2-1.module_el8+1 -"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, unknown := matches(t, c.source, c.release, c.records, c.packages...)
			if !slices.Equal(got, c.want) || unknown != c.unknown {
				t.Errorf("got %q, unknown %d; want %q, %d", got, unknown, c.want, c.unknown)
			}
		})
	}
}

func TestReleaseOf(t *testing.T) {
	for _, c := range [][3]string{
		{"debian", "12.5", "12"}, {"Ubuntu", "22.04.3", "22.04"}, {"alpine", "3.18.4", "3.18"},
		{"rocky", "9.3", "9"}, {"debian", "trixie/sid", ""}, {"arch", "", ""},
	} {
		if s, got := ReleaseOf(c[0], c[1]); got != c[2] || (s != nil) != (c[2] != "") {
			t.Errorf("%s %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// TestReadWrongFile: a copied file can be any file.
func TestReadWrongFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x")
	for _, body := range []string{"", "<html>not found</html>", "PK\x05\x06" + string(make([]byte, 18))} {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := SourceOf("debian").Read(context.Background(), file, func(string) bool { return true }); err == nil {
			t.Errorf("no error for %q", body)
		}
	}
}
