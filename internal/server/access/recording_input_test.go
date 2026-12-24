package access

import (
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// What was typed in a recording reaches nobody without recordings:read-input:
// by no route and no MCP tool, not even with all other permissions.
func TestTypedInputNeedsItsPermission(t *testing.T) {
	const typed, shown = "typed-and-never-shown", "shown-on-the-screen"
	dir := t.TempDir()
	s := newAccessServerOn(t, storagetest.OpenDB(t), dir, &config.Options{})
	must(t, s.db.TerminalRecordings().Create(t.Context(), &storage.TerminalRecording{
		ID: "typed", ProjectID: s.here.id, HostID: s.here.host.ID, FilePath: "typed.cast",
		Status: storage.RecordingStatusCompleted, StartedAt: time.Now().UTC(),
	}))
	store, err := objstore.NewLocal(filepath.Join(dir, "objects"))
	must(t, err)
	must(t, objstore.PutBytes(t.Context(), store, "recordings/typed.cast", []byte(`{"version":2,"width":80,"height":24}
[0.1, "o", "`+shown+`"]
[0.2, "i", "`+typed+`"]
`), objstore.PutOptions{}))
	objects := maps.Clone(s.here.objects)
	objects["recordings/:id"] = "typed"

	const cast = "GET /api/v1/projects/:pid/recordings/:id/cast"
	if code, body := s.call(t, cast+"_with_input", s.here.id, objects, s.session(t, "reader", "viewer", s.here.id, "admin")); code != http.StatusOK || !strings.Contains(body, typed) {
		t.Fatalf("an admin gets %d %s", code, body)
	}

	rest := slices.DeleteFunc(s.permissions(t), func(p string) bool { return p == "recordings:read-input" })
	s.role(t, "all-but-input", rest...)
	tools := s.tools(t)
	for name, token := range map[string]string{
		"viewer":        s.session(t, "watcher", "viewer", s.here.id, "viewer"),
		"operator":      s.session(t, "worker", "viewer", s.here.id, "operator"),
		"all but input": s.session(t, "nearly", "all-but-input", s.here.id, "all-but-input"),
		"token":         s.token(t, s.root.ID, rest...),
	} {
		if code, body := s.call(t, cast, s.here.id, objects, token); code != http.StatusOK || !strings.Contains(body, shown) {
			t.Errorf("%s: the screen is %d %s", name, code, body)
		}
		for tool, tl := range tools {
			if text := s.callTool(t, tl, s.here.id, s.here.host.ID, objects, token); strings.Contains(text, typed) {
				t.Errorf("%s: %s has the input", name, tool)
			}
		}
		for route := range parseRules(t, routeRules) {
			if !strings.HasPrefix(route, "GET ") {
				continue
			}
			if _, body := s.call(t, route, s.here.id, objects, token); strings.Contains(body, typed) {
				t.Errorf("%s: %s has the input", name, route)
			}
		}
	}
}

// A role from before the permission does not get it, and keeps the pages for
// those who hold all of admin.
func TestRoleWithoutInputKeepsTheServerPages(t *testing.T) {
	s := newAccessServer(t)
	rest := slices.DeleteFunc(s.permissions(t), func(p string) bool { return p == "recordings:read-input" })
	s.role(t, "boss", rest...)
	if w := s.do(http.MethodGet, "/api/v1/activities", s.session(t, "boss", "boss", s.here.id, "boss"), ""); w.Code != http.StatusOK {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
