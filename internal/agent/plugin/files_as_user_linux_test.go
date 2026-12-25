package plugin

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/agent/runas"
)

func testNobody(t *testing.T) *runas.User {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	u, err := runas.Lookup(t.Context(), "nobody")
	if err != nil {
		t.Skip(err)
	}
	return u
}

// Every host function is refused to a user of the host, or runs with the
// user's rights, or is one of those that start programs or use nothing.
func TestHostFunctionsAsUser(t *testing.T) {
	ctx := runas.With(t.Context(), testNobody(t))
	var files []string
	for _, hf := range (&pluginCtx{}).buildHostFunctions() {
		if slices.Contains(userHostFuncs, hf.Name) {
			continue
		}
		ran, asUserOfHost := false, false
		func() {
			defer func() { _ = recover() }() // a refusal is written to the plugin, and there is none
			asUser(hf.Name, func(*pluginCtx, context.Context, *extism.CurrentPlugin, []uint64) {
				ran, asUserOfHost = true, runas.InDo()
			})(nil, ctx, nil, nil)
		}()
		isFile := slices.Contains(userFileFuncs, hf.Name)
		if isFile {
			files = append(files, hf.Name)
		}
		if ran != isFile || asUserOfHost != isFile {
			t.Errorf("%s: ran %v, with the rights of the user %v", hf.Name, ran, asUserOfHost)
		}
	}
	if len(files) != len(userFileFuncs) {
		t.Errorf("only %v exist", files)
	}
}

// What a file function starts beside itself would have the rights of the agent.
func TestFileFunctionsStartNoGoroutine(t *testing.T) {
	files, err := filepath.Glob("host_fs*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	starts := regexp.MustCompile(`(?m)\bgo (func\b|\w[\w.]*\()|\.Go\(|\bexec\.Command`)
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if m := starts.Find(src); m != nil && !strings.HasSuffix(name, "_test.go") {
			t.Errorf("%s: %s", name, m)
		}
	}
}

// A snapshot of a directory is for whom it was made.
func TestSnapshotIsOfOneUser(t *testing.T) {
	store, dir := newBrowseStore(browseSnapshots.limits), t.TempDir()
	pctx := snapCtx(store, "p", dir)
	first := snapReq(dir, "", 0, 10)
	first.user = "li"
	page, err := pctx.snapshotPage(first)
	if err != nil {
		t.Fatal(err)
	}
	for user, same := range map[string]bool{"li": true, "": false, "wu": false} {
		again := snapReq(dir, page.Snapshot, 0, 10)
		again.user = user
		if got, err := pctx.snapshotPage(again); err != nil || (got.Snapshot == page.Snapshot) != same {
			t.Errorf("as %q: %v, %v", user, got.Snapshot, err)
		}
	}
}

// An upload goes on only as the user that it began as. The agent itself may
// end any.
func TestUploadIsOfOneUser(t *testing.T) {
	u := testNobody(t)
	h := newUploadHost(t)
	up := &upload{ID: "u1", User: u.Name(), Path: h.path("f"), Target: h.path("f"), PartFile: h.path(".platypus-upload-x.part"), Size: 1, PartSize: 1}
	if err := h.reg.saveUpload(up); err != nil {
		t.Fatal(err)
	}
	h.refused(h.open("u1", openReq("u1", h.path("f"), 1)), "denied")
	h.refused(h.part("u1", 0, []byte("x")), "denied")
	h.refused(h.finish("u1", []byte("x"), false), "denied")
	h.ok(h.abort("u1"))
	up.User = ""
	if err := h.reg.saveUpload(up); err != nil {
		t.Fatal(err)
	}
	if _, err := h.reg.abortUpload(runas.With(t.Context(), u), "u1"); err == nil {
		t.Error("a user of the host ended an upload of the agent")
	}
}
