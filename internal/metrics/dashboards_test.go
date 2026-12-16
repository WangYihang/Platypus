package metrics

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/storage"
)

// The Grafana dashboards under deploy/grafana are shared by the Compose
// observability profile and the Helm chart. These tests keep them
// loadable and in step with the metrics this package exports.

const grafanaDir = "../../deploy/grafana"

type dashboard struct {
	UID        string  `json:"uid"`
	Title      string  `json:"title"`
	Panels     []panel `json:"panels"`
	Templating struct {
		List []struct {
			Name    string `json:"name"`
			Type    string `json:"type"`
			Query   any    `json:"query"`
			Current struct {
				Value any `json:"value"`
			} `json:"current"`
		} `json:"list"`
	} `json:"templating"`
}

type panel struct {
	ID         int             `json:"id"`
	Type       string          `json:"type"`
	Title      string          `json:"title"`
	Datasource *datasourceRef  `json:"datasource"`
	GridPos    *map[string]int `json:"gridPos"`
	Targets    []struct {
		Datasource *datasourceRef `json:"datasource"`
		Expr       string         `json:"expr"`
	} `json:"targets"`
	Panels []panel `json:"panels"`
}

type datasourceRef struct {
	Type string `json:"type"`
	UID  string `json:"uid"`
}

func loadDashboards(t *testing.T) map[string]dashboard {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(grafanaDir, "dashboards", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no dashboards under %s/dashboards (%v)", grafanaDir, err)
	}
	out := map[string]dashboard{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var d dashboard
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatalf("%s: invalid JSON: %v", f, err)
		}
		out[filepath.Base(f)] = d
	}
	return out
}

// provisionedUIDs reads the datasource UIDs the shared provisioning
// file defines, by datasource type.
func provisionedUIDs(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(grafanaDir, "provisioning", "datasources", "platypus.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Datasources []struct {
			UID  string `yaml:"uid"`
			Type string `yaml:"type"`
		} `yaml:"datasources"`
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		t.Fatalf("datasources: %v", err)
	}
	out := map[string]string{}
	for _, d := range f.Datasources {
		out[d.Type] = d.UID
	}
	return out
}

func flatten(ps []panel) []panel {
	var out []panel
	for _, p := range ps {
		out = append(out, p)
		out = append(out, flatten(p.Panels)...)
	}
	return out
}

// Every panel and query names its datasource through a ds_* variable
// whose default is a UID from the shared provisioning file, so the
// dashboards work as provisioned and can be pointed at other
// datasources (Helm) by UID.
func TestDashboardsStructure(t *testing.T) {
	uids := provisionedUIDs(t)
	seenUID := map[string]string{}
	for name, d := range loadDashboards(t) {
		if d.UID == "" || d.Title == "" || len(d.Panels) == 0 {
			t.Errorf("%s: uid, title and panels are required", name)
		}
		if prev, dup := seenUID[d.UID]; dup {
			t.Errorf("%s: uid %q also used by %s", name, d.UID, prev)
		}
		seenUID[d.UID] = name
		vars := checkDatasourceVars(t, name, d, uids)
		ids := map[int]bool{}
		for _, p := range flatten(d.Panels) {
			if ids[p.ID] {
				t.Errorf("%s: duplicate panel id %d", name, p.ID)
			}
			ids[p.ID] = true
			if p.GridPos == nil {
				t.Errorf("%s: panel %q has no gridPos", name, p.Title)
			}
			if p.Type == "row" {
				continue
			}
			checkRef(t, name, p.Title, p.Datasource, vars)
			if len(p.Targets) == 0 {
				t.Errorf("%s: panel %q has no queries", name, p.Title)
			}
			for _, tg := range p.Targets {
				checkRef(t, name, p.Title, tg.Datasource, vars)
				if strings.TrimSpace(tg.Expr) == "" {
					t.Errorf("%s: panel %q has an empty query", name, p.Title)
				}
			}
		}
	}
}

// checkDatasourceVars returns the dashboard's datasource variables by
// name, each mapped to its datasource type.
func checkDatasourceVars(t *testing.T, name string, d dashboard, uids map[string]string) map[string]string {
	t.Helper()
	vars := map[string]string{}
	for _, v := range d.Templating.List {
		if v.Type != "datasource" {
			continue
		}
		typ, _ := v.Query.(string)
		vars[v.Name] = typ
		if want := uids[typ]; want == "" || v.Current.Value != want {
			t.Errorf("%s: variable %s defaults to %v; want the provisioned %s uid %q", name, v.Name, v.Current.Value, typ, want)
		}
	}
	return vars
}

func checkRef(t *testing.T, dash, title string, ref *datasourceRef, vars map[string]string) {
	t.Helper()
	if ref == nil {
		t.Errorf("%s: panel %q: no datasource", dash, title)
		return
	}
	v := strings.TrimSuffix(strings.TrimPrefix(ref.UID, "${"), "}")
	if typ, ok := vars[v]; !ok || typ != ref.Type {
		t.Errorf("%s: panel %q: datasource %+v is not one of the dashboard's ds_* variables", dash, title, *ref)
	}
}

var metricName = regexp.MustCompile(`\b((?:platypus|go|process)_[a-z0-9_]+)\b`)

// exportedFamilies lists every metric family this package can export:
// the platypus_* descriptors plus what a registry gathers (Go runtime,
// process and database/sql collectors).
func exportedFamilies(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{namespace + "_agents_connected": true}
	ch := make(chan *prometheus.Desc, 512)
	go func() {
		for _, c := range append(staticCollectors(), buildInfo("x"), &storeCollector{}, &fileSizeCollector{}) {
			c.Describe(ch)
		}
		close(ch)
	}()
	fq := regexp.MustCompile(`fqName: "([^"]+)"`)
	for d := range ch {
		if m := fq.FindStringSubmatch(d.String()); m != nil {
			out[m[1]] = true
		}
	}
	db, err := storage.Open(t.TempDir() + "/platypus.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for name := range gather(t, Register(Deps{Version: "x", DB: db})) {
		out[name] = true
	}
	return out
}

// Every metric a dashboard queries exists (histograms by their
// _bucket/_sum/_count series).
func TestDashboardsUseExportedMetrics(t *testing.T) {
	known := exportedFamilies(t)
	for name, d := range loadDashboards(t) {
		for _, p := range flatten(d.Panels) {
			for _, tg := range p.Targets {
				if tg.Datasource == nil || tg.Datasource.Type != "prometheus" {
					continue
				}
				for _, m := range metricName.FindAllString(tg.Expr, -1) {
					if strings.HasPrefix(m, "process_") && runtime.GOOS != "linux" {
						continue
					}
					base := m
					for _, s := range []string{"_bucket", "_sum", "_count"} {
						base = strings.TrimSuffix(base, s)
					}
					if !known[m] && !known[base] {
						t.Errorf("%s: panel %q queries %s, which the server does not export", name, p.Title, m)
					}
				}
			}
		}
	}
}
