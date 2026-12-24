package platypus

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

func setEnvironment(t *testing.T, server, token, project, ca string) {
	t.Helper()
	for name, value := range map[string]string{"SERVER": server, "TOKEN": token, "PROJECT": project, "CA": ca} {
		t.Setenv("PLATYPUS_"+name, value)
	}
}

func TestNew_Environment(t *testing.T) {
	setEnvironment(t, "https://env.test", "pat_env", "prod", "")
	c, err := New()
	if err != nil || c.address != "https://env.test" || c.project.name != "prod" {
		t.Errorf("client = %+v, %v", c, err)
	}
	if c, err = New(WithProject("test")); err != nil || c.project.name != "test" {
		t.Errorf("WithProject: %+v, %v", c, err)
	}
	// Nothing for one server may go to another.
	if c, err = New(WithServer("https://other.test", "pat_other")); err != nil || c.address != "https://other.test" || c.project.name != "" {
		t.Errorf("WithServer: %+v, %v", c, err)
	}

	setEnvironment(t, "https://env.test", "", "", "")
	if _, err := New(); err == nil || !strings.Contains(err.Error(), "PLATYPUS_TOKEN") {
		t.Errorf("without a token: %v", err)
	}
	setEnvironment(t, "https://env.test", "pat_env", "", filepath.Join(t.TempDir(), "none"))
	if _, err := New(); err == nil || !strings.Contains(err.Error(), "PLATYPUS_CA") {
		t.Errorf("without the file of PLATYPUS_CA: %v", err)
	}
	setEnvironment(t, "https://env.test", "pat_env", "", os.DevNull)
	if _, err := New(); err == nil || !strings.Contains(err.Error(), "no certificate") {
		t.Errorf("with an empty PLATYPUS_CA: %v", err)
	}
	if _, err := New(WithServer("https://platypus.test", "pat_x"), WithCA(nil)); err == nil {
		t.Error("WithCA(nil) took the public authorities")
	}
	if _, err := New(WithServer("http://platypus.test", "pat_x")); err == nil {
		t.Error("accepted an address without TLS")
	}
}

func TestFileMode(t *testing.T) {
	for st, want := range map[int64]fs.FileMode{
		0o100644: 0o644, 0o040755: fs.ModeDir | 0o755, 0o120777: fs.ModeSymlink | 0o777, 0o104755: fs.ModeSetuid | 0o755,
		0o041777: fs.ModeDir | fs.ModeSticky | 0o777, 0o020666: fs.ModeDevice | fs.ModeCharDevice | 0o666,
	} {
		if got := fileMode(st); got != want {
			t.Errorf("fileMode(%o) = %v, want %v", st, got, want)
		}
	}
}

// Behind a link the file is replaced, not the link, and keeps its permissions.
func TestDownload_BehindALink(t *testing.T) {
	dir := t.TempDir()
	file, link := filepath.Join(dir, "file"), filepath.Join(dir, "link")
	if err := os.WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Skip(err)
	}
	s := &callServer{t: t, projects: []byte(`{"projects": [{"id": "p1"}]}`), answers: []callAnswer{{Status: 200, Text: "new"}}}
	c, err := New(WithServer("https://platypus.test", "pat_x"), WithAPI(api.WithTransport(s)))
	if err != nil {
		t.Fatal(err)
	}
	if err := testHost(c).Download(t.Context(), "/r", link, Replace()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	info, _ := os.Lstat(file)
	at, _ := os.Lstat(link)
	if string(data) != "new" || info.Mode() != 0o600 || at.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("file = %q %v, link = %v", data, info.Mode(), at.Mode())
	}
}
