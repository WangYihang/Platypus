package access

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/checks"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/server"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// unlimitedRoutes pass their body on to the host as it comes.
var unlimitedRoutes = map[string]bool{
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/write":  true,
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/upload": true,
}

// largeRoutes take a plugin.
var largeRoutes = map[string]bool{
	"POST /api/v1/projects/:pid/agents/:agent_id/plugins":   true,
	"POST /api/v1/projects/:pid/agents/bulk/install_plugin": true,
}

// partRoutes take one part of an upload.
var partRoutes = map[string]bool{
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id": true,
	"PUT /api/v1/setup/restore/part":                            true,
}

// heldFile takes a file for many hosts.
const heldFile = "POST /api/v1/projects/:pid/files/held"

var anyRouteParam = regexp.MustCompile(`[:*][^/]+`)

// routeServer is the server's engine on an empty database, with its
// routes.
func routeServer(t *testing.T) (*storage.DB, http.Handler, map[string]bool) {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "platypus.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cfg := &config.Options{DataDir: t.TempDir(), MCPEnabled: true}
	ctx := t.Context()
	objects, err := objstore.NewLocal(filepath.Join(cfg.DataDir, "objects"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { activity.SetRecorder(nil) })
	engine, _, _ := server.NewEngine(ctx, cfg, db, pki.New(db), settings.New(db, cfg),
		linkkey.New(db), objects, server.NewCluster(cfg, db), backup.NewIncoming(cfg), &checks.List{})
	routes := map[string]bool{}
	for _, r := range engine.Routes() {
		routes[r.Method+" "+r.Path] = true
	}
	return db, engine, routes
}

// Every route of the server refuses a body over 1 MiB before it reads any
// of it, except those named here.
func TestEveryRouteLimitsItsBody(t *testing.T) {
	_, engine, routes := routeServer(t)
	refused := func(route string, size int64) bool {
		method, path, _ := strings.Cut(route, " ")
		body := &countingBody{}
		req := httptest.NewRequest(method, anyRouteParam.ReplaceAllString(path, "x"), body)
		req.ContentLength = size
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w.Code == http.StatusRequestEntityTooLarge && body.read == 0
	}
	for route := range routes {
		if unlimitedRoutes[route] {
			continue
		}
		size := int64(1<<20 + 1)
		if largeRoutes[route] {
			if refused(route, 86<<20) {
				t.Errorf("%s refuses a plugin of 64 MiB", route)
			}
			size = 96<<20 + 1
		}
		if partRoutes[route] {
			if refused(route, 8<<20) {
				t.Errorf("%s refuses a whole part", route)
			}
			size = 8<<20 + 1
		}
		if route == heldFile {
			if refused(route, 64<<20) {
				t.Errorf("%s refuses a file of 64 MiB", route)
			}
			size = 64<<20 + 1
		}
		if !refused(route, size) {
			t.Errorf("%s takes a body of %d bytes; limit it, or name it in bodyRules (internal/api) and here", route, size)
		}
	}
	for _, public := range []string{"login", "bootstrap", "refresh", "cli-codes/exchange", "link", "link/account", "link/password"} {
		if !refused("POST /api/v1/auth/"+public, 16<<10+1) {
			t.Errorf("auth/%s takes more than 16 KiB", public)
		}
	}
	if !refused("POST /api/v1/setup/restore", 16<<10+1) {
		t.Error("the start of a restore takes more than 16 KiB")
	}
	for _, named := range []map[string]bool{unlimitedRoutes, largeRoutes, partRoutes} {
		for route := range named {
			if !routes[route] {
				t.Errorf("%s is named, but not a route", route)
			}
		}
	}
}

type countingBody struct{ read int64 }

func (b *countingBody) Read(p []byte) (int, error) {
	n := copy(p, bytes.Repeat([]byte("a"), len(p)))
	b.read += int64(n)
	return n, nil
}

// An oversized login is refused without holding it in memory.
func TestOversizedLoginTakesLittleMemory(t *testing.T) {
	_, engine, _ := routeServer(t)
	body := io.LimitReader(io.MultiReader(strings.NewReader(`{"username":"`), &countingBody{}), 256<<20)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body) // no declared length
	w := httptest.NewRecorder()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	engine.ServeHTTP(w, req)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; w.Code != http.StatusRequestEntityTooLarge || used > 4<<20 {
		t.Errorf("answered %d %s, allocated %d KiB", w.Code, w.Body, used>>10)
	}
}
