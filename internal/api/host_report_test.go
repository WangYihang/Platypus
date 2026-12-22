package api

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// An admin makes a report with everything; what an admin and a viewer then
// get of it, as a page, a file and data.
func TestHostReportOverREST(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "looker", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(context.Background(), proj.ID, viewer.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "we\u202eb/../\"<b>1")
	tok, viewerTok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin), mintBearerForUserID(t, db, viewer.ID, user.RoleViewer)
	if err := db.EnvSnapshots().Save(context.Background(), &storage.EnvSnapshot{
		HostID: host.ID, ProjectID: proj.ID, CollectedAtUnix: 1, UpdatedAtUnix: 1,
		Payload: []byte(`{"processes":[{"pid":7,"name":"app","cmdline":["app","--fast"],"environment":{"TOKEN":"raw-secret","COLOR":"teal"}}],"files":[]}`),
	}); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/projects/" + proj.ID + "/hosts/" + host.ID + "/reports"
	create := func(tok string, body any) string {
		t.Helper()
		w := probeReqWithPath(r, "POST", base, tok, body)
		var row operations.HostReportRow
		if err := json.Unmarshal(w.Body.Bytes(), &row); err != nil || w.Code != 201 || row.ID == "" {
			t.Fatalf("create: %d %s", w.Code, w.Body)
		}
		return base + "/" + row.ID
	}
	full := create(tok, gin.H{"commands": true, "values": true})

	w := probeReqWithPath(r, "GET", full, tok, nil)
	page, head := w.Body.String(), w.Header()
	if w.Code != 200 || head.Get("Content-Type") != "text/html; charset=utf-8" || !strings.HasPrefix(page, "<!DOCTYPE html>") ||
		!strings.Contains(page, "app --fast") || !strings.Contains(page, "teal") || strings.Contains(page, "raw-secret") || strings.Contains(page, "<b>") {
		t.Errorf("html: %d %v %s", w.Code, head, page)
	}
	if name := head.Get("Content-Disposition"); !regexp.MustCompile(`^attachment; filename="report-we_b_.._+b_1-\d{8}T\d{6}Z\.html"$`).MatchString(name) {
		t.Errorf("file name: %s", name)
	}
	w = probeReqWithPath(r, "GET", full+"?format=json", tok, nil)
	var res operations.HostReport
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), `.json"`) || len(res.Environment.Items) != 2 ||
		*res.Environment.Items[1].Value != "[redacted]" || res.Processes.Items[0].Command != "app --fast" {
		t.Errorf("json: %d %s", w.Code, w.Body)
	}

	for _, query := range []string{"", "?download=true", "?format=json"} {
		w := probeReqWithPath(r, "GET", full+query, viewerTok, nil)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "Environment variables") || !strings.Contains(body, "inventory:secrets") {
			t.Errorf("viewer %q: %d %s", query, w.Code, body)
		}
		for _, hidden := range []string{"COLOR", "teal", "TOKEN", "--fast"} {
			if strings.Contains(body, hidden) {
				t.Errorf("viewer %q: sees %s", query, hidden)
			}
		}
	}

	// Without a body everything is in it but commands and values, and the
	// viewer sees what the views show.
	plain := create(tok, nil)
	if body := probeReqWithPath(r, "GET", plain+"?format=json", viewerTok, nil).Body.String(); !strings.Contains(body, "COLOR") || strings.Contains(body, "teal") || strings.Contains(body, "--fast") {
		t.Errorf("plain report for the viewer: %s", body)
	}

	for name, tc := range map[string]struct {
		method, path, tok string
		body              any
		want              int
	}{
		"unknown format":           {"GET", full + "?format=pdf", tok, nil, 400},
		"unknown section":          {"POST", base, tok, gin.H{"sections": []string{"nope"}}, 400},
		"no JSON":                  {"POST", base, tok, "x", 400},
		"values without the right": {"POST", base, viewerTok, gin.H{"values": true}, 403},
		"someone else's":           {"DELETE", full, viewerTok, nil, 403},
		"no such report":           {"GET", base + "/x", tok, nil, 404},
		"the admin deletes":        {"DELETE", plain, tok, nil, 204},
	} {
		if w := probeReqWithPath(r, tc.method, tc.path, tc.tok, tc.body); w.Code != tc.want || w.Header().Get("Content-Disposition") != "" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	var list operations.HostReportsPage
	if err := json.Unmarshal(probeReqWithPath(r, "GET", base, viewerTok, nil).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Reports) != 1 || list.Total != 1 || list.Reports[0].CanDelete || !list.Reports[0].Values {
		t.Errorf("list: %+v", list)
	}
}
