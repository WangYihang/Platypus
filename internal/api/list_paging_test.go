package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// restPage fetches one page of a REST list (#518) and decodes the
// items under key plus next_cursor.
func restPage(t *testing.T, r http.Handler, tok, path, key string, q url.Values) (int, []string, string, http.Header) {
	t.Helper()
	req := httptest.NewRequest("GET", path+"?"+q.Encode(), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		return w.Code, nil, "", w.Header()
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var items []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body[key], &items); err != nil {
		t.Fatalf("%s: %v (%s)", key, err, w.Body.String())
	}
	var next string
	if raw, ok := body["next_cursor"]; ok {
		_ = json.Unmarshal(raw, &next)
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	return w.Code, ids, next, w.Header()
}

// checkRESTPaging asserts the shared REST list contract: 50 by
// default, at most 200, bad limit/cursor are 400, and a cursor walk
// returns every one of n rows exactly once.
func checkRESTPaging(t *testing.T, r http.Handler, tok, path, key string, n int) {
	t.Helper()
	page := func(limit, cursor string) (int, []string, string) {
		q := url.Values{}
		if limit != "" {
			q.Set("limit", limit)
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		code, ids, next, _ := restPage(t, r, tok, path, key, q)
		return code, ids, next
	}
	if code, ids, next := page("", ""); code != 200 || len(ids) != storage.DefaultPageLimit || next == "" {
		t.Fatalf("default page: code=%d len=%d next=%q", code, len(ids), next)
	}
	if code, ids, _ := page("100000", ""); code != 200 || len(ids) != storage.MaxPageLimit {
		t.Fatalf("capped page: code=%d len=%d", code, len(ids))
	}
	for _, bad := range [][2]string{{"-1", ""}, {"ten", ""}, {"", "not-a-cursor"}} {
		if code, _, _ := page(bad[0], bad[1]); code != http.StatusBadRequest {
			t.Errorf("limit=%q cursor=%q: status %d; want 400", bad[0], bad[1], code)
		}
	}
	seen := map[string]bool{}
	cursor := ""
	for pages := 0; ; pages++ {
		code, ids, next := page("37", cursor)
		if code != 200 || pages > n {
			t.Fatalf("walk: code=%d pages=%d", code, pages)
		}
		for _, id := range ids {
			if seen[id] {
				t.Fatalf("walk returned %s twice", id)
			}
			seen[id] = true
		}
		if cursor = next; cursor == "" {
			break
		}
	}
	if len(seen) != n {
		t.Fatalf("walk saw %d rows; want %d", len(seen), n)
	}
}

const restPagingRows = storage.MaxPageLimit + 15

func TestREST_HostListPaging(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	for i := range restPagingRows {
		if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: proj.ID,
			MachineID: fmt.Sprintf("m%d", i), Fingerprint: fmt.Sprintf("fp%d", i),
			Hostname: fmt.Sprintf("h-%04d", i), SeenAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	path := "/api/v1/projects/" + proj.ID + "/hosts"
	checkRESTPaging(t, r, tok, path, "hosts", restPagingRows)

	// Each page has its own ETag, and an unchanged page is a 304.
	_, _, next, h1 := restPage(t, r, tok, path, "hosts", url.Values{"limit": {"10"}})
	_, _, _, h2 := restPage(t, r, tok, path, "hosts", url.Values{"limit": {"10"}, "cursor": {next}})
	if h1.Get("ETag") == "" || h1.Get("ETag") == h2.Get("ETag") {
		t.Fatalf("page ETags %q and %q", h1.Get("ETag"), h2.Get("ETag"))
	}
	req := httptest.NewRequest("GET", path+"?limit=10&cursor="+url.QueryEscape(next), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("If-None-Match", h2.Get("ETag"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotModified {
		t.Fatalf("repeat poll of page 2: %d; want 304", w.Code)
	}

	// total counts every match, not the page.
	req = httptest.NewRequest("GET", path+"?limit=5", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var body struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Total != restPagingRows {
		t.Fatalf("total = %d (%v); want %d", body.Total, err, restPagingRows)
	}

	// Archived hosts page the same way.
	for i := range restPagingRows {
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: proj.ID,
			MachineID: fmt.Sprintf("old%d", i), Fingerprint: fmt.Sprintf("oldfp%d", i), SeenAt: time.Now().UTC()})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Hosts().Archive(ctx, h.ID, admin.ID, "gone", time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	checkRESTPaging(t, r, tok, path+"/archived", "hosts", restPagingRows)
}

func TestREST_TransferListPaging(t *testing.T) {
	f := newTransferRouteFixture(t, "h-p")
	for i := range restPagingRows {
		seedTransfer(t, f.DB, fmt.Sprintf("ft-%04d", i), f.ProjectID, f.HostID, f.UserID, storage.TransferStatusDone)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1TransferRoutes(r, TransferRoutesDeps{DB: f.DB, RBAC: f.RBAC, Cancels: f.Cancels})
	checkRESTPaging(t, r, f.Token, "/api/v1/projects/"+f.ProjectID+"/transfers", "items", restPagingRows)
	checkRESTPaging(t, r, f.Token, "/api/v1/projects/"+f.ProjectID+"/hosts/"+f.HostID+"/transfers", "items", restPagingRows)
}
