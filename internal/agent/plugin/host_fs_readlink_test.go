package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// readlinkFixture builds:
//
//	allowed/
//	  target.txt
//	  dir/
//	  in      -> allowed/target.txt   (link and target inside)
//	  out     -> other/secret.txt     (link inside, target outside)
//	  rel     -> ../somewhere         (relative, dangling)
//	  dirlink -> other                (parent-dir escape)
//	other/
//	  secret.txt
//	  back    -> allowed/target.txt   (link outside, target inside)
//	  l2      -> x
type readlinkFixture struct {
	allowed, other string
	pctx           *pluginCtx
}

func newReadlinkFixture(t *testing.T) readlinkFixture {
	t.Helper()
	// EvalSymlinks so expected paths compare equal where the temp dir
	// itself sits behind a symlink (macOS /var -> /private/var).
	allowed, _ := filepath.EvalSymlinks(t.TempDir())
	other, _ := filepath.EvalSymlinks(t.TempDir())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(allowed, "target.txt"), []byte("hi"), 0o600))
	must(os.Mkdir(filepath.Join(allowed, "dir"), 0o755))
	must(os.WriteFile(filepath.Join(other, "secret.txt"), []byte("nope"), 0o600))
	if err := os.Symlink(filepath.Join(allowed, "target.txt"), filepath.Join(allowed, "in")); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}
	must(os.Symlink(filepath.Join(other, "secret.txt"), filepath.Join(allowed, "out")))
	must(os.Symlink("../somewhere", filepath.Join(allowed, "rel")))
	must(os.Symlink(other, filepath.Join(allowed, "dirlink")))
	must(os.Symlink(filepath.Join(allowed, "target.txt"), filepath.Join(other, "back")))
	must(os.Symlink("x", filepath.Join(other, "l2")))
	return readlinkFixture{
		allowed: allowed,
		other:   other,
		pctx: &pluginCtx{
			granted: map[pluginbundle.CapabilityID]bool{pluginbundle.CapFSRead: true},
			manifest: &pluginbundle.Manifest{Capabilities: pluginbundle.ManifestCapabilities{
				FSRead: &pluginbundle.CapFSReadSpec{Paths: []string{allowed}},
			}},
		},
	}
}

// readlinkTarget decodes a successful envelope, failing the test on an
// error envelope.
func readlinkTarget(t *testing.T, env envelope) string {
	t.Helper()
	if !env.Ok {
		t.Fatalf("readlink failed: %s", env.Error)
	}
	var r fsReadlinkResult
	if err := json.Unmarshal(env.Data, &r); err != nil {
		t.Fatalf("decode %s: %v", env.Data, err)
	}
	return r.Target
}

func readlinkError(t *testing.T, env envelope, want string) {
	t.Helper()
	if env.Ok {
		t.Fatalf("readlink succeeded with %s, want error containing %q", env.Data, want)
	}
	if !strings.Contains(env.Error, want) {
		t.Fatalf("error = %q, want substring %q", env.Error, want)
	}
}

func TestFSReadlink_Allowed(t *testing.T) {
	f := newReadlinkFixture(t)
	if got, want := readlinkTarget(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "in"))), filepath.Join(f.allowed, "target.txt"); got != want {
		t.Fatalf("target = %q, want %q", got, want)
	}
	// Relative and dangling targets come back verbatim.
	if got := readlinkTarget(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "rel"))); got != "../somewhere" {
		t.Fatalf("relative target = %q", got)
	}
	// A path that cleans to an allowed link is fine.
	if got := readlinkTarget(t, f.pctx.fsReadlink(f.allowed+"/dir/../in")); got != filepath.Join(f.allowed, "target.txt") {
		t.Fatalf("cleaned path target = %q", got)
	}
}

// The link is the object being read: one inside the allowlist pointing
// outside it returns its target as a string, and that target is not
// followed (it would be denied to every other fs.read call).
func TestFSReadlink_TargetOutsideAllowlistNotFollowed(t *testing.T) {
	f := newReadlinkFixture(t)
	link := filepath.Join(f.allowed, "out")
	if got, want := readlinkTarget(t, f.pctx.fsReadlink(link)), filepath.Join(f.other, "secret.txt"); got != want {
		t.Fatalf("target = %q, want %q", got, want)
	}
	if _, err := f.pctx.checkFSReadPath(link); err == nil {
		t.Fatal("fs.read of the same link is allowed; the fixture no longer tests anything")
	}
}

func TestFSReadlink_DeniedOutsideAllowlist(t *testing.T) {
	f := newReadlinkFixture(t)
	// Link outside, target inside: judged by the link, so denied.
	readlinkError(t, f.pctx.fsReadlink(filepath.Join(f.other, "back")), "path_not_in_allowlist")
	// ".." climbing out of the allowed dir.
	readlinkError(t, f.pctx.fsReadlink(f.allowed+"/../"+filepath.Base(f.other)+"/back"), "path_not_in_allowlist")
	readlinkError(t, f.pctx.fsReadlink(f.allowed+"/dir/../../"+filepath.Base(f.other)+"/l2"), "path_not_in_allowlist")
	// Relative paths are refused outright.
	readlinkError(t, f.pctx.fsReadlink("in"), "path_not_absolute")
}

// A parent directory that is a symlink out of the allowlist is resolved
// before the check, so allowed/dirlink/l2 is really other/l2: denied.
// Missing paths below it are denied too rather than reporting whether
// they exist outside the allowlist.
func TestFSReadlink_ParentSymlinkEscape(t *testing.T) {
	f := newReadlinkFixture(t)
	readlinkError(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "dirlink", "l2")), "path_not_in_allowlist")
	readlinkError(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "dirlink", "back")), "path_not_in_allowlist")
	readlinkError(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "dirlink", "missing", "x")), "path_not_in_allowlist")
	// The escaping symlink itself is inside the allowlist and readable.
	if got := readlinkTarget(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "dirlink"))); got != f.other {
		t.Fatalf("dirlink target = %q, want %q", got, f.other)
	}
}

func TestFSReadlink_NotASymlink(t *testing.T) {
	f := newReadlinkFixture(t)
	readlinkError(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "target.txt")), "not_a_symlink")
	readlinkError(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "dir")), "not_a_symlink")
	readlinkError(t, f.pctx.fsReadlink(f.allowed), "not_a_symlink")
}

func TestFSReadlink_MissingPath(t *testing.T) {
	f := newReadlinkFixture(t)
	readlinkError(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "nope")), "no such file or directory")
	readlinkError(t, f.pctx.fsReadlink(filepath.Join(f.allowed, "a", "b", "c")), "no such file or directory")
}

func TestFSReadlink_CapabilityNotGranted(t *testing.T) {
	f := newReadlinkFixture(t)
	link := filepath.Join(f.allowed, "in")

	notGranted := &pluginCtx{granted: map[pluginbundle.CapabilityID]bool{}, manifest: f.pctx.manifest}
	readlinkError(t, notGranted.fsReadlink(link), "capability_denied: fs.read")

	// Granted but the manifest declares no fs.read paths.
	noSpec := &pluginCtx{granted: f.pctx.granted, manifest: &pluginbundle.Manifest{}}
	readlinkError(t, noSpec.fsReadlink(link), "capability_denied")
}

// Glob allowlist entries match the unresolved link path.
func TestFSReadlink_GlobAllowlist(t *testing.T) {
	f := newReadlinkFixture(t)
	pctx := &pluginCtx{granted: f.pctx.granted, manifest: &pluginbundle.Manifest{Capabilities: pluginbundle.ManifestCapabilities{
		FSRead: &pluginbundle.CapFSReadSpec{Paths: []string{f.allowed + "/o*"}},
	}}}
	if got := readlinkTarget(t, pctx.fsReadlink(filepath.Join(f.allowed, "out"))); got != filepath.Join(f.other, "secret.txt") {
		t.Fatalf("target = %q", got)
	}
	readlinkError(t, pctx.fsReadlink(filepath.Join(f.allowed, "in")), "path_not_in_allowlist")
}

// /proc magic links are what sys-config-audit reads; check the real
// thing where it exists.
func TestFSReadlink_ProcSelf(t *testing.T) {
	if _, err := os.Lstat("/proc/self/cwd"); err != nil {
		t.Skip("no /proc")
	}
	pctx := &pluginCtx{
		granted:  map[pluginbundle.CapabilityID]bool{pluginbundle.CapFSRead: true},
		manifest: &pluginbundle.Manifest{Capabilities: pluginbundle.ManifestCapabilities{FSRead: &pluginbundle.CapFSReadSpec{Paths: []string{"/proc"}}}},
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got := readlinkTarget(t, pctx.fsReadlink("/proc/self/cwd")); got != wd {
		t.Fatalf("/proc/self/cwd = %q, want %q", got, wd)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got := readlinkTarget(t, pctx.fsReadlink("/proc/self/exe")); got != exe {
		t.Fatalf("/proc/self/exe = %q, want %q", got, exe)
	}
	if got := readlinkTarget(t, pctx.fsReadlink("/proc/self/ns/mnt")); !strings.HasPrefix(got, "mnt:[") {
		t.Fatalf("/proc/self/ns/mnt = %q", got)
	}
}

func TestFSReadlink_Advertised(t *testing.T) {
	for _, n := range HostFunctionNames() {
		if n == "host_fs_readlink" {
			return
		}
	}
	t.Fatal("host_fs_readlink is not registered")
}
