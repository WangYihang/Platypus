package api

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/hostreport"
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
		var task operations.BulkTaskView
		if err := json.Unmarshal(w.Body.Bytes(), &task); err != nil || w.Code != 202 || task.ID == "" {
			t.Fatalf("create: %d %s", w.Code, w.Body)
		}
		waitForReport(t, db, task.ID)
		return base + "/" + task.ID
	}
	full := create(tok, gin.H{"commands": true, "values": true})

	w := probeReqWithPath(r, "GET", full, tok, nil)
	page, head := w.Body.String(), w.Header()
	if w.Code != 200 || head.Get("Content-Type") != "text/html; charset=utf-8" || !strings.HasPrefix(page, "<!DOCTYPE html>") ||
		!strings.Contains(page, "app --fast") || !strings.Contains(page, "teal") || strings.Contains(page, "raw-secret") || strings.Contains(page, "<b>") {
		t.Errorf("html: %d %v %s", w.Code, head, page)
	}
	if csp := head.Values("Content-Security-Policy"); len(csp) != 1 || !strings.HasPrefix(csp[0], "default-src 'none'; style-src 'sha256-") || !strings.Contains(csp[0], "; sandbox;") {
		t.Errorf("policy: %q", csp)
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

	w = probeReqWithPath(r, "GET", full+"?format=pdf&lang=zh-CN", tok, nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(w.Body.String(), "%PDF-") ||
		!strings.Contains(w.Body.String(), "/Lang (zh-CN)") || !strings.HasSuffix(w.Header().Get("Content-Disposition"), `.pdf"`) {
		t.Errorf("pdf: %d %v", w.Code, w.Header())
	}
	if page := probeReqWithPath(r, "GET", full+"?lang=zh-CN", tok, nil).Body.String(); !strings.Contains(page, `<html lang="zh-CN">`) {
		t.Errorf("html in Chinese: %.300s", page)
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
		"unknown format":           {"GET", full + "?format=doc", tok, nil, 400},
		"unknown language":         {"GET", full + "?format=pdf&lang=xx", tok, nil, 400},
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

func waitForReport(t *testing.T, db *storage.DB, id string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		task, err := db.BulkTasks().Get(context.Background(), storage.AllHosts(), id)
		if err != nil || time.Now().After(end) {
			t.Fatalf("report: %+v %v", task, err)
		}
		if task.FinishedAt != 0 {
			return
		}
	}
}

// One report with every section, read by each role: the page that is shown,
// the file and the JSON have the same sections, those of the role's views.
func TestHostReportIsTheSameInEveryFormat(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	host := seedHostForSecurityTest(t, db, proj, "web")
	payload, err := os.ReadFile("../operations/testdata/host_report_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.HostReports().Create(ctx, &storage.HostReport{ID: "all", ProjectID: proj.ID, HostID: host.ID, Format: 1, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	all := "findings alerts config ssh logins autostart containers environment history processes listeners services packages"
	tokens := map[string]string{"admin": mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)}
	for _, role := range []string{"operator", "viewer"} {
		u := seedUserForAPITest(t, db, role, user.RoleViewer)
		if err := db.Projects().AddMember(ctx, proj.ID, u.ID, user.Role(role)); err != nil {
			t.Fatal(err)
		}
		tokens[role] = mintBearerForUserID(t, db, u.ID, user.RoleViewer)
	}
	inFile := func(r *operations.HostReport) string {
		var b bytes.Buffer
		if err := hostreport.WritePDF(&b, r, hostreport.English); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	heading := regexp.MustCompile(`<h2 id="([a-z]+)">`)
	for role, want := range map[string]string{"admin": all, "operator": all, "viewer": "findings alerts config"} {
		url := "/api/v1/projects/" + proj.ID + "/hosts/" + host.ID + "/reports/all"
		shown := probeReqWithPath(r, "GET", url, tokens[role], nil).Body.String()
		if file := probeReqWithPath(r, "GET", url+"?download=true", tokens[role], nil).Body.String(); file != shown {
			t.Errorf("%s: the file differs from the page", role)
		}
		var inPage, inJSON []string
		for _, m := range heading.FindAllStringSubmatch(shown, -1) {
			inPage = append(inPage, m[1])
		}
		// The page has the long lists last.
		order := strings.Fields(all)
		slices.SortFunc(inPage, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
		var data map[string]json.RawMessage
		if err := json.Unmarshal(probeReqWithPath(r, "GET", url+"?format=json", tokens[role], nil).Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		var res operations.HostReport
		if err := json.Unmarshal(probeReqWithPath(r, "GET", url+"?format=json", tokens[role], nil).Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if probeReqWithPath(r, "GET", url+"?format=pdf", tokens[role], nil).Body.String() != inFile(&res) {
			t.Errorf("%s: the PDF is not that of the JSON", role)
		}
		for name := range strings.FieldsSeq(all) {
			if data[name] != nil {
				inJSON = append(inJSON, name)
			}
		}
		if page, js := strings.Join(inPage, " "), strings.Join(inJSON, " "); page != want || js != want {
			t.Errorf("%s: want %s\n page %s\n JSON %s", role, want, page, js)
		}
	}
}
