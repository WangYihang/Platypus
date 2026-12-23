package plugin_test

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// tarEntries reads an archive to its end: what each entry holds, or where a
// link leads.
func tarEntries(t *testing.T, archive []byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	tr := tar.NewReader(bytes.NewReader(archive))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("after %d entries: %v", len(out), err)
		}
		if _, dup := out[hdr.Name]; dup {
			t.Fatalf("%s is in the archive twice", hdr.Name)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("%s: %v", hdr.Name, err)
		}
		out[hdr.Name] = string(body)
		if hdr.Typeflag == tar.TypeSymlink {
			out[hdr.Name] = "-> " + hdr.Linkname
		}
	}
}

func tarOf(paths ...string) *v2pb.FileArchiveRequest {
	return &v2pb.FileArchiveRequest{Paths: paths, Format: v2pb.ArchiveFormat_ARCHIVE_FORMAT_TAR}
}

// A folder is downloaded with all its files however many pages its listing
// has, also by the embedded plugin: an agent with the fix makes up for a
// plugin without it.
func TestArchive_FolderOfManyPages(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	if testing.Short() {
		t.Skip("creates 100k files")
	}
	for _, tc := range []struct {
		name    string
		files   int
		install func(*testing.T) *plugin.Registry
	}{{"embedded", 50_000, installSysFilesRead}, {"source", 100_000, sourceSysFilesRead}} {
		t.Run(tc.name, func(t *testing.T) {
			reg := tc.install(t)
			t.Parallel()
			root := t.TempDir()
			want := make([]string, tc.files)
			for i := range want {
				want[i] = fmt.Sprintf("f%06d", i)
				if err := os.WriteFile(filepath.Join(root, want[i]), []byte(want[i]), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if scan := scanTree(t, reg, root); scan.GetFileCount() != int64(tc.files) || scan.GetError() != "" {
				t.Errorf("the scan counts %d files, error %q", scan.GetFileCount(), scan.GetError())
			}
			got := tarEntries(t, drainArchive(t, reg, tarOf(root)))
			if len(got) != tc.files+1 {
				t.Errorf("%d entries, want the folder and %d files", len(got), tc.files)
			}
			for _, name := range want {
				if got[filepath.Base(root)+"/"+name] != name {
					t.Fatalf("%s is missing or not what it was", name)
				}
			}
		})
	}
}

// What cannot be read is left out, and said in three places: the scan, the end
// of the stream and a file in the archive.
func TestArchive_SaysWhatIsMissing(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs files that cannot be read")
	}
	reg := sourceSysFilesRead(t)
	root := t.TempDir()
	base := filepath.Base(root)
	mustWrite(t, filepath.Join(root, "good"), []byte("good"))
	mustWrite(t, filepath.Join(root, "secret"), []byte("secret"))
	mustWrite(t, filepath.Join(root, "closed", "inside"), []byte("inside"))
	for _, name := range []string{"secret", "closed"} {
		if err := os.Chmod(filepath.Join(root, name), 0); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "closed"), 0o700) }) //nolint:gosec // G302: a directory

	if scan := scanTree(t, reg, root); !strings.HasPrefix(scan.GetError(), "incomplete: ") || scan.GetFileCount() != 2 {
		t.Errorf("scan: %d files, error %q", scan.GetFileCount(), scan.GetError())
	}
	archive, incomplete := drainArchiveAll(t, reg, tarOf(root))
	if !strings.HasPrefix(incomplete, "incomplete: ") || !strings.HasSuffix(incomplete, ", and 1 more") {
		t.Errorf("incomplete = %q", incomplete)
	}
	got := tarEntries(t, archive)
	report := got["PLATYPUS-INCOMPLETE.txt"]
	if got[base+"/good"] != "good" || !strings.Contains(report, root+"/secret: ") || !strings.Contains(report, root+"/closed: ") {
		t.Errorf("archive = %q", got)
	}
	if _, there := got[base+"/secret"]; there {
		t.Error("a file that could not be read is in the archive")
	}
}

// A link to a file is archived as the file, another as the link, and long names
// stay whole.
func TestArchive_LinksAndLongNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only fixture")
	}
	reg := sourceSysFilesRead(t)
	root := t.TempDir()
	base := filepath.Base(root)
	want := map[string]string{base + "/": ""}
	for _, last := range []string{"1", "2"} {
		name := strings.Repeat("é", 90) + last
		mustWrite(t, filepath.Join(root, name), []byte(last))
		want[base+"/"+name] = last
	}
	if err := os.Symlink(strings.Repeat("é", 90)+"1", filepath.Join(root, "file")); err != nil {
		t.Fatal(err)
	}
	want[base+"/file"] = "1"
	far := "/nowhere/" + strings.Repeat("x", 120)
	for name, target := range map[string]string{"dir": "/", "gone": far} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		want[base+"/"+name] = "-> " + target
	}
	if got := tarEntries(t, drainArchive(t, reg, tarOf(root))); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A file that is shorter than stat said, as those of sysfs always are, is
// filled up: what follows in the archive must stay readable.
func TestArchive_ShorterThanItsSize(t *testing.T) {
	const short = "/sys/devices/system/cpu/online"
	content, err := os.ReadFile(short)
	if err != nil {
		t.Skip(err)
	}
	reg := sourceSysFilesRead(t)
	after := filepath.Join(t.TempDir(), "after")
	mustWrite(t, after, []byte("after"))
	archive, incomplete := drainArchiveAll(t, reg, tarOf(short, after))
	got := tarEntries(t, archive)
	if !strings.HasPrefix(got["online"], string(content)+"\x00") || got["after"] != "after" || !strings.Contains(incomplete, "became shorter") {
		t.Errorf("incomplete = %q, archive = %.200q", incomplete, got)
	}
}
