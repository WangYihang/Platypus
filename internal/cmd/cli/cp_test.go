package cli

import (
	"archive/tar"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

func TestParsePlace(t *testing.T) {
	for _, c := range []struct {
		in      string
		windows bool
		want    place
		bad     bool
	}{
		{in: "web-1:/etc/hosts", want: place{"web-1", "/etc/hosts"}},
		{in: `web-1:C:\Temp\a`, want: place{"web-1", `C:\Temp\a`}},
		{in: "file", want: place{path: "file"}},
		{in: "./a:b", want: place{path: "./a:b"}},
		{in: "/tmp/a:b", want: place{path: "/tmp/a:b"}},
		{in: `C:\Temp\a`, want: place{path: `C:\Temp\a`}},
		{in: `C:\Temp\a`, windows: true, want: place{path: `C:\Temp\a`}},
		{in: "C:/Temp/a", windows: true, want: place{path: "C:/Temp/a"}},
		{in: "c:/Temp/a", want: place{"c", "/Temp/a"}},                         // a host may have one letter
		{in: `C:\my files"`, windows: true, want: place{path: `C:\my files\`}}, // was "C:\my files\"
		{in: `web-1:C:\my files"`, windows: true, want: place{"web-1", `C:\my files\`}},
		{in: `/tmp/a"`, want: place{path: `/tmp/a"`}},
		{in: `dir\a:b`, windows: true, want: place{path: `dir\a:b`}},
		{in: "web-1:file", bad: true},
		{in: "web-1:", bad: true},
		{in: ":/tmp", bad: true},
		{in: "", bad: true},
	} {
		got, err := parsePlace(c.in, c.windows)
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("%q (windows %v) = %+v, %v", c.in, c.windows, got, err)
		}
	}
}

func TestCpUsage(t *testing.T) {
	home(t)
	for _, args := range [][]string{
		{"a"},
		{"a", "b"},
		{"web-1:/a", "web-2:/b"},
		{"web-1:/a", "b", "c"},
		{"web-1:a", "b"},
	} {
		if r := cli(t, "", append([]string{"cp"}, args...)...); r.code != exitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
}

func TestRemoteBase(t *testing.T) {
	for in, want := range map[string]string{"/var/log/": "log", "/a": "a", "/a/.": ".", "/": "", "/a/..": ""} {
		if got, err := remoteBase(in, false); got != want || (err != nil) != (want == "") {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"/tmp/aux.txt", "/tmp/a:b", "/.."} {
		if got, err := remoteBase(in, true); err == nil {
			t.Errorf("on Windows %q = %q", in, got)
		}
	}
}

func TestSlashed(t *testing.T) {
	for os, want := range map[string]string{"windows": "C:/my files/", "linux": `C:\my files\`} {
		if got := slashed(&platypus.Host{OS: os}, `C:\my files\`); got != want {
			t.Errorf("%s: %q", os, got)
		}
	}
}

// A host may put any name into its archive.
func TestUnpackStaysInside(t *testing.T) {
	for name, entries := range map[string][]tar.Header{
		"up":                {{Name: "d/../../evil", Typeflag: tar.TypeReg}},
		"whole path":        {{Name: "d//evil", Typeflag: tar.TypeReg}},
		"link up":           {{Name: "d/l", Typeflag: tar.TypeSymlink, Linkname: ".."}, {Name: "d/l/evil", Typeflag: tar.TypeReg}},
		"link to a whole":   {{Name: "d/l", Typeflag: tar.TypeSymlink, Linkname: "/tmp"}},
		"link through link": {{Name: "d/a", Typeflag: tar.TypeSymlink, Linkname: "."}, {Name: "d/a/l", Typeflag: tar.TypeSymlink, Linkname: ".."}},
		"link back":         {{Name: "d/a", Typeflag: tar.TypeSymlink, Linkname: "."}, {Name: "d/l", Typeflag: tar.TypeSymlink, Linkname: "a/../x"}},
	} {
		outside := t.TempDir()
		dir := filepath.Join(outside, "in")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_, _ = unpack(t, dir, false, entries...)
		if found, _ := os.ReadDir(outside); len(found) != 1 {
			t.Errorf("%s: outside are %v", name, found)
		}
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, _ error) error {
			if d.Type()&fs.ModeSymlink != 0 {
				if to, _ := os.Readlink(path); to != "." {
					t.Errorf("%s: there is a link to %s", name, to)
				}
			}
			return nil
		})
	}
}

func TestUnpackReplaces(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a")
	write(t, file, "mine")
	entry := tar.Header{Name: "d/a", Typeflag: tar.TypeReg, Mode: 0o644}
	if left, err := unpack(t, dir, false, entry); err != nil || len(left) != 1 || read(t, file) != "mine" {
		t.Errorf("without force: %v, %v, %q", left, err, read(t, file))
	}
	if left, err := unpack(t, dir, true, entry); err != nil || len(left) != 0 || read(t, file) != "" {
		t.Errorf("with force: %v, %v, %q", left, err, read(t, file))
	}
}

// Windows would refuse them, or make a file with another name.
func TestUnpackWindowsNames(t *testing.T) {
	var entries []tar.Header
	bad := []string{"aux.txt", "a:b", "end.", "end ", "sub/NUL", `a\b`, "what?", "a\tb"}
	for _, name := range append(bad, "auxiliary.txt", ".git", "a b/中文.txt", "com") {
		entries = append(entries, tar.Header{Name: "d/" + name, Typeflag: tar.TypeReg})
	}
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	var left []string
	u := unpacking{root: root, windows: true, leave: func(name, _ string) { left = append(left, name) }}
	if err := u.run(archive(t, entries...)); err != nil || !slices.Equal(left, bad) {
		t.Errorf("left out %q, %v", left, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 4 {
		t.Errorf("there are %v, %v", files, err)
	}
}

func unpack(t *testing.T, dir string, force bool, entries ...tar.Header) (left []string, err error) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	u := unpacking{root: root, force: force, leave: func(name, _ string) { left = append(left, name) }}
	return left, u.run(archive(t, entries...))
}

func archive(t *testing.T, entries ...tar.Header) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, h := range entries {
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &b
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

// The agent runs on this computer, so its files are here as well.
func TestServerCpFiles(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	here, there := t.TempDir(), t.TempDir()
	remote := func(name string) string { return s.host.Name + ":" + filepath.Join(there, name) }
	local := filepath.Join(here, "run.sh")
	big := "\x00\xff" + strings.Repeat("0123456789", 300_000) // bytes, in more than one part
	write(t, local, big)
	if err := os.Chmod(local, 0o700); err != nil { //nolint:gosec // G302: a program
		t.Fatal(err)
	}

	ok(t, "cp", local, remote("x")) // under another name
	ok(t, "cp", local, remote(""))  // into a directory
	if read(t, filepath.Join(there, "x")) != big || !executable(t, filepath.Join(there, "run.sh")) {
		t.Error("the copy on the host differs")
	}
	if r := cli(t, "", "cp", local, remote("x")); r.code != exitFailed || !strings.Contains(r.errOut, "--force") {
		t.Errorf("there already: %+v", r)
	}
	write(t, local, "new")
	ok(t, "cp", "-f", local, remote("x"))
	if read(t, filepath.Join(there, "x")) != "new" {
		t.Error("--force did not replace it")
	}

	back := filepath.Join(here, "back")
	if r := cli(t, "", "cp", remote("x"), remote("run.sh"), back); r.code != exitUsage {
		t.Errorf("several files to no directory: %+v", r)
	}
	if err := os.Mkdir(back, 0o700); err != nil {
		t.Fatal(err)
	}
	ok(t, "cp", remote("x"), remote("run.sh"), back)
	if read(t, filepath.Join(back, "x")) != "new" || read(t, filepath.Join(back, "run.sh")) != big || !executable(t, filepath.Join(back, "run.sh")) {
		t.Error("the copy here differs")
	}
	if r := cli(t, "", "cp", remote("nothing"), back); r.code != exitNotFound {
		t.Errorf("no such file: %+v", r)
	}
}

func TestServerCpDirectories(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	here, there := t.TempDir(), t.TempDir()
	site := filepath.Join(here, "site")
	write(t, filepath.Join(site, "index.html"), "hi")
	write(t, filepath.Join(site, "css", "a b.css"), "css")
	if err := os.Mkdir(filepath.Join(site, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("index.html", filepath.Join(site, "link")); err != nil {
		t.Fatal(err)
	}
	host := s.host.Name + ":" + there
	if r := cli(t, "", "cp", site, host); r.code != exitUsage || !strings.Contains(r.errOut, "-r") {
		t.Errorf("without -r: %+v", r)
	}
	same := func(dir string) {
		t.Helper()
		for name, want := range map[string]string{"index.html": "hi", "css/a b.css": "css", "link": "hi"} {
			if got := read(t, filepath.Join(dir, name)); got != want {
				t.Errorf("%s in %s = %q", name, dir, got)
			}
		}
		if info, err := os.Stat(filepath.Join(dir, "empty")); err != nil || !info.IsDir() {
			t.Errorf("empty: %v", err)
		}
	}
	ok(t, "cp", "-r", site, host) // into the directory
	same(filepath.Join(there, "site"))
	ok(t, "cp", "-r", site, host+"/new") // as a new one
	same(filepath.Join(there, "new"))
	ok(t, "cp", "-r", host+"/site", here+"/copy")
	same(filepath.Join(here, "copy"))

	// What is there stays, and the rest is copied.
	write(t, filepath.Join(here, "copy", "index.html"), "mine")
	if err := os.Remove(filepath.Join(here, "copy", "css", "a b.css")); err != nil {
		t.Fatal(err)
	}
	r := cli(t, "", "cp", "-r", host+"/site/.", here+"/copy")
	if r.code != exitFailed || !strings.Contains(r.errOut, "index.html: "+existsAlready) || read(t, here+"/copy/index.html") != "mine" || read(t, here+"/copy/css/a b.css") != "css" {
		t.Errorf("again: %+v", r)
	}
	ok(t, "cp", "-r", "--force", host+"/site/.", here+"/copy")
	same(filepath.Join(here, "copy"))

	r = cli(t, "", "cp", "-r", site+"/.", host+"/site")
	if r.code != exitFailed || !strings.Contains(r.errOut, "not copied") {
		t.Errorf("up again: %+v", r)
	}
	ok(t, "cp", "-r", "-f", site+"/.", host+"/site")
}

func executable(t *testing.T, path string) bool {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return runtime.GOOS == "windows" || info.Mode()&0o100 != 0
}
