package access

import (
	"net/http"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// While the database takes no writes, a sign-in says so, and so does the
// server to everybody who is signed in.
func TestServerThatCannotSave(t *testing.T) {
	s := newAccessServer(t)
	hash, err := user.HashPassword("right-password")
	must(t, err)
	must(t, s.db.Users().UpdatePasswordHash(t.Context(), s.root.ID, hash))
	root := s.sessionOf(t, s.root.ID)
	type info struct {
		CannotSave *struct {
			Problem   string  `json:"problem"`
			FreeBytes *uint64 `json:"free_bytes"`
		} `json:"cannot_save"`
	}
	var before, now info
	if s.get(t, "/api/v1/info", root, &before); before.CannotSave != nil {
		t.Fatalf("at first: %+v", before.CannotSave)
	}
	allow := storagetest.BlockWrites(t, s.db)
	defer allow() // the server writes its activity log before it ends
	w := s.do(http.MethodPost, "/api/v1/auth/login", "", `{"username":"`+s.root.Username+`","password":"right-password"}`)
	if w.Code != http.StatusInsufficientStorage || !strings.Contains(w.Body.String(), `"cannot_save"`) {
		t.Errorf("sign-in: %d %s", w.Code, w.Body)
	}
	if s.get(t, "/api/v1/info", root, &now); now.CannotSave == nil || now.CannotSave.Problem != "read_only" {
		t.Errorf("info: %+v", now.CannotSave)
	}
}
