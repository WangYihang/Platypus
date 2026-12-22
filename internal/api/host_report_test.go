package api

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHostReportFormats(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	host := seedHostForSecurityTest(t, db, proj, "we\u202eb/../\"<b>1")
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	if err := db.EnvSnapshots().Save(context.Background(), &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: proj.ID, CollectedAtUnix: 1, UpdatedAtUnix: 1,
		Payload: []byte(`{"processes":[{"pid":7,"name":"app","cmdline":["app","--fast"],"environment":{"TOKEN":"raw-secret"}}],"files":[]}`),
	}); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/projects/" + proj.ID + "/hosts/" + host.ID + "/report"

	w := probeReqWithPath(r, "GET", base+"?commands=true", tok, nil)
	page, head := w.Body.String(), w.Header()
	if w.Code != 200 || head.Get("Content-Type") != "text/html; charset=utf-8" || !strings.HasPrefix(page, "<!DOCTYPE html>") ||
		!strings.Contains(page, "app --fast") || strings.Contains(page, "raw-secret") || strings.Contains(page, "<b>") {
		t.Errorf("html: %d %v %s", w.Code, head, page)
	}
	if name := head.Get("Content-Disposition"); !regexp.MustCompile(`^attachment; filename="report-we_b_.._+b_1-\d{8}T\d{6}Z\.html"$`).MatchString(name) {
		t.Errorf("file name: %s", name)
	}

	w = probeReqWithPath(r, "GET", base+"?format=json&section=environment&section=processes", tok, nil)
	var res operations.HostReport
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), `.json"`) || res.Environment.Items[0].Name != "TOKEN" ||
		res.Processes.Items[0].Count != 1 || strings.Contains(w.Body.String(), "--fast") || res.Commands || res.Alerts != nil {
		t.Errorf("json: %d %s", w.Code, w.Body)
	}

	for _, query := range []string{"?format=pdf", "?section=nope"} {
		if w := probeReqWithPath(r, "GET", base+query, tok, nil); w.Code != 400 || w.Header().Get("Content-Disposition") != "" {
			t.Errorf("%s: %d %s", query, w.Code, w.Body)
		}
	}
}
