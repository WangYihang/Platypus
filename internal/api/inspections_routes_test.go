package api

import (
	"encoding/csv"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/inspections"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestInspectionRoutes(t *testing.T) {
	e := setupHostAuthzEnv(t)
	r := gin.New()
	changed := 0
	RegisterV1InspectionRoutes(r, e.fixture.DB, e.fixture.RBAC, func(string) { changed++ })
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	if _, err := e.fixture.DB.ExecContext(t.Context(), `UPDATE hosts SET approval_status = 'approved'`); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/projects/" + e.fixture.ProjectID
	status, body := e.call(t, "admin", "POST", base+"/inspections", `{"name":"Baseline","checks":[{"check":"sudo"},{"check":"allowed_ports","ports":["22"]}]}`)
	var v operations.InspectionView
	if err := json.Unmarshal([]byte(body), &v); err != nil || status != 201 {
		t.Fatalf("create: %d %s", status, body)
	}
	one := base + "/inspections/" + v.ID
	status, body = e.call(t, "operator", "POST", one+"/run", "")
	var run operations.InspectionRunView
	if err := json.Unmarshal([]byte(body), &run); err != nil || status != 202 {
		t.Fatalf("run: %d %s", status, body)
	}
	e.check(t, []routeCase{{role: "operator", method: "POST", path: one + "/run", status: 409}})
	if err := inspections.NewRunner(e.fixture.DB, slog.New(slog.DiscardHandler)).Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	result := base + "/inspection_runs/" + run.ID
	var cases []routeCase
	for _, path := range []string{base + "/inspections", one + "/runs", result, result + "/results", result + "/results/export"} {
		cases = append(cases,
			routeCase{role: "viewer", method: "GET", path: path, status: 200},
			routeCase{role: "non-member", method: "GET", path: path, status: 403},
			routeCase{method: "GET", path: path, status: 401},
		)
	}
	e.check(t, append(cases,
		routeCase{role: "viewer", method: "GET", path: result + "/results?result=passed,failed", status: 200, want: `{"results":[],"hidden_checks":0}`},
		routeCase{role: "viewer", method: "GET", path: result + "/results?result=ok", status: 400},
		routeCase{role: "viewer", method: "GET", path: result + "/results/export?check=ok", status: 400},
		routeCase{role: "viewer", method: "GET", path: base + "/inspection_runs/x", status: 404},
		routeCase{role: "viewer", method: "POST", path: one + "/run", status: 403},
		routeCase{role: "operator", method: "POST", path: base + "/inspections", body: `{}`, status: 403},
		routeCase{role: "admin", method: "POST", path: base + "/inspections", body: `[]`, status: 400},
		routeCase{role: "operator", method: "PATCH", path: one, body: `{"name":"x"}`, status: 403},
		routeCase{role: "admin", method: "PATCH", path: one, body: `[]`, status: 400},
		routeCase{role: "admin", method: "PATCH", path: one, body: `{"name":"x"}`, status: 200},
	))

	_, body = e.call(t, "viewer", "GET", result+"/results/export", "")
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(rows) != 1+2*runHosts(t, e.fixture.DB, run.ID) || rows[1][2] != "sudo" || rows[1][3] != storage.InspectionUnknown || rows[1][6] != "Never collected." {
		t.Errorf("export: %v\n%s", err, body)
	}
	e.check(t, []routeCase{
		{role: "operator", method: "DELETE", path: one, status: 403},
		{role: "admin", method: "DELETE", path: one, status: 200, want: `{"deleted":true}`},
		{role: "admin", method: "DELETE", path: one, status: 404},
		{role: "viewer", method: "GET", path: result, status: 404},
	})
	if changed != 4 {
		t.Errorf("%d changes announced, want one each for the new one, its run, its name and its end", changed)
	}
}

func runHosts(t *testing.T, db *storage.DB, id string) int {
	t.Helper()
	run, err := db.Inspections().Run(t.Context(), id)
	if err != nil || run.Hosts == 0 {
		t.Fatalf("run: %+v, %v", run, err)
	}
	return run.Hosts
}

// A formula in what a host reports stays text in a spreadsheet, and a row
// says how many findings there are when not all are kept.
func TestInspectionCSVRows(t *testing.T) {
	rows := inspectionCSVRows(&operations.InspectionResultView{
		Hostname: "=cmd()", FindingsTotal: 9, Findings: []storage.InspectionFinding{{ID: "a", Title: "x"}, {ID: "b", Title: "y"}},
	})
	if len(rows) != 2 || rows[1][8] != "9" || rows[1][11] != "y" {
		t.Errorf("rows: %v", rows)
	}
	var b strings.Builder
	w := newCSVWriter(&b)
	if err := w.Write(rows[0]); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	if !strings.HasPrefix(b.String(), ",'=cmd(),") {
		t.Errorf("host name: %s", b.String())
	}
}
