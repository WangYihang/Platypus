package metrics

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func gather(t *testing.T, reg *prometheus.Registry) map[string]*dto.MetricFamily {
	t.Helper()
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	out := make(map[string]*dto.MetricFamily, len(mfs))
	for _, mf := range mfs {
		out[mf.GetName()] = mf
	}
	return out
}

func labelValues(mf *dto.MetricFamily, name string) map[string]bool {
	out := map[string]bool{}
	if mf == nil {
		return out
	}
	for _, m := range mf.GetMetric() {
		for _, lp := range m.GetLabel() {
			if lp.GetName() == name {
				out[lp.GetValue()] = true
			}
		}
	}
	return out
}

func TestRegisterExposesFamilies(t *testing.T) {
	db, err := storage.Open(t.TempDir() + "/platypus.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	reg := Register(Deps{Version: "1.2.3", DB: db, DBPath: t.TempDir() + "/none.db", ConnectedAgents: func() int { return 3 }})
	// Vectors only expose children that exist.
	ObserveHTTP("/x", http.MethodGet, 200, time.Millisecond)
	ObserveAgentRPC("exec", nil, RPCOK, time.Millisecond)
	ObserveAgentRPC("", &v2pb.PluginCallRequest{PluginId: "p", Method: "m"}, RPCOK, time.Millisecond)
	ObserveDBQuery("ping", time.Now())

	if gather(t, reg)["platypus_last_backup_timestamp_seconds"] != nil {
		t.Error("a last backup before the first one")
	}
	if err := db.SetState(t.Context(), storage.StateLastBackup, storage.LastBackup{At: time.Unix(5, 0)}); err != nil {
		t.Fatal(err)
	}
	fams := gather(t, reg)
	for _, name := range []string{
		"platypus_last_backup_timestamp_seconds", "platypus_build_info", "platypus_agents_connected", "platypus_db_schema_version",
		"platypus_resumable_jobs", "platypus_http_requests_total", "platypus_http_request_duration_seconds",
		"platypus_http_requests_in_flight", "platypus_agent_link_connects_total",
		"platypus_agent_link_disconnects_total", "platypus_agent_link_displaced_total",
		"platypus_agent_rpc_calls_total", "platypus_agent_rpc_duration_seconds",
		"platypus_plugin_calls_total", "platypus_plugin_call_duration_seconds",
		"platypus_resumable_segments_total", "platypus_resumable_jobs_failed_total",
		"platypus_db_query_duration_seconds", "platypus_db_writers_waiting", "go_sql_open_connections",
		"go_goroutines", "process_cpu_seconds_total",
		"platypus_inventory_gc_deleted_total", "platypus_inventory_gc_duration_seconds",
	} {
		if fams[name] == nil {
			t.Errorf("family %s missing", name)
		}
	}
	if g := fams["platypus_agents_connected"].GetMetric()[0].GetGauge().GetValue(); g != 3 {
		t.Errorf("agents_connected = %v; want 3", g)
	}
	if got := labelValues(fams["platypus_resumable_jobs"], "state"); len(got) != len(resumableStates) {
		t.Errorf("resumable_jobs states = %v; want every state at zero", got)
	}
	// No such file: the size family is simply absent.
	if fams["platypus_db_file_size_bytes"] != nil {
		t.Error("db_file_size_bytes reported for a missing file")
	}
}

// Varied request paths must collapse onto the route template.
func TestHTTPMetricUsesRouteTemplate(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(GinMiddleware())
	r.GET("/tmpl-test/hosts/:id/files/*path", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	for i := range 50 {
		for _, p := range []string{
			fmt.Sprintf("/tmpl-test/hosts/h%d/files/etc/x%d", i, i),
			fmt.Sprintf("/tmpl-test/nowhere/%d", i),
		} {
			r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, p, nil))
		}
	}
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("BREW", "/tmpl-test/hosts/1/files/a", nil))

	reg := prometheus.NewRegistry()
	reg.MustRegister(httpRequests)
	fams := gather(t, reg)
	routes := labelValues(fams["platypus_http_requests_total"], "route")
	for route := range routes {
		if strings.Contains(route, "/h") && !strings.Contains(route, ":id") {
			t.Errorf("raw path leaked into route label: %q", route)
		}
	}
	if !routes["/tmpl-test/hosts/:id/files/*path"] || !routes[RouteUnmatched] {
		t.Errorf("routes = %v; want the template and %q", routes, RouteUnmatched)
	}
	if methods := labelValues(fams["platypus_http_requests_total"], "method"); methods["BREW"] {
		t.Errorf("unknown method used as a label: %v", methods)
	}
	count := 0
	for _, m := range fams["platypus_http_requests_total"].GetMetric() {
		for _, lp := range m.GetLabel() {
			if lp.GetName() == "route" && strings.HasPrefix(lp.GetValue(), "/tmpl-test") {
				count++
			}
		}
	}
	if count != 1 {
		t.Errorf("%d series for the template route; want 1", count)
	}
}

func TestPluginLabelsBounded(t *testing.T) {
	l := newPluginLabeler(func(_ context.Context, id string) bool { return id == "com.example.ok" })

	if p, m := l.labels("com.example.ok", "scan"); p != "com.example.ok" || m != "scan" {
		t.Errorf("known plugin = %s/%s", p, m)
	}
	if p, m := l.labels("attacker-chosen-123", "scan"); p != labelOther || m != labelOther {
		t.Errorf("unknown plugin = %s/%s; want other/other", p, m)
	}
	if p, _ := l.labels("bad id with spaces", "x"); p != labelOther {
		t.Errorf("malformed id = %s; want other", p)
	}
	for i := range maxMethodsPerPlugin + 10 {
		l.labels("com.example.ok", fmt.Sprintf("m%d", i))
	}
	if _, m := l.labels("com.example.ok", "one-too-many"); m != labelOther {
		t.Errorf("method past the cap = %s; want other", m)
	}
	if _, m := l.labels("com.example.ok", "scan"); m != "scan" {
		t.Errorf("admitted method lost its label: %s", m)
	}

	none := newPluginLabeler(nil)
	if p, _ := none.labels("com.example.ok", "scan"); p != labelOther {
		t.Errorf("no catalogue: plugin = %s; want other", p)
	}
}

func TestBoundEnrolled(t *testing.T) {
	var rows []storage.LabelCount
	for i := range maxLabelValues + 5 {
		rows = append(rows, storage.LabelCount{Labels: []string{"Linux", fmt.Sprintf("1.0.%d", i)}, Count: int64(100 - i)})
	}
	rows = append(rows, storage.LabelCount{Labels: []string{"weird os!\n", "v"}, Count: 1})
	got := boundEnrolled(rows)

	versions := map[string]bool{}
	var total int64
	for k, n := range got {
		versions[k[1]] = true
		total += n
		if k[0] != "linux" && k[0] != labelOther {
			t.Errorf("os label %q not normalised", k[0])
		}
	}
	if len(versions) > maxLabelValues+1 {
		t.Errorf("%d version labels; want at most %d", len(versions), maxLabelValues+1)
	}
	var want int64
	for _, r := range rows {
		want += r.Count
	}
	if total != want {
		t.Errorf("folded total %d; want %d", total, want)
	}
}

func TestFixedLabelSets(t *testing.T) {
	AgentConnect("not-a-status")
	AgentDisconnect("peer_closed")
	ResumableSegment("ok", false)
	reg := prometheus.NewRegistry()
	reg.MustRegister(agentConnects, agentDisconnects, resumableSegments)
	fams := gather(t, reg)
	results := labelValues(fams["platypus_agent_link_connects_total"], "result")
	if results["not-a-status"] || !results[labelOther] {
		t.Errorf("connect results = %v", results)
	}
	if got := labelValues(fams["platypus_resumable_segments_total"], "outcome"); len(got) != len(segmentOutcomes)+1 {
		t.Errorf("segment outcomes = %v; want the fixed set pre-created", got)
	}
}
