package hostreport

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Every text that the code gives to t has Chinese, and there is no other.
func TestOwnTextsAreTranslated(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	// Names of facts and orders of lists come with the report.
	files = append(files, "../operations/ops_host_report.go", "../operations/host_report_sections.go", "../operations/inventory_compare_sections.go")
	literals := map[string]bool{}
	literal := func(n ast.Node) (string, bool) {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(lit.Value)
		return s, err == nil
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := literal(n); ok {
				literals[s] = true
			}
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			if fun, ok := call.Fun.(*ast.SelectorExpr); ok && fun.Sel.Name == "t" {
				if s, ok := literal(call.Args[0]); ok {
					if _, has := own[s]; !has {
						t.Errorf("%s: no Chinese for %q", name, s)
					}
				}
			}
			return true
		})
	}
	raw, err := os.ReadFile("../operations/testdata/host_report_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var r operations.HostReport
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	reported := []string{r.Findings.Order, r.Alerts.Order, r.Config.Order, r.SSH.Settings.Order, r.SSH.Accounts.Order, r.SSH.Keys.Order, r.Autostart.Order, r.Packages.Order}
	for _, f := range r.Host.Facts {
		reported = append(reported, f.Name)
	}
	for _, s := range reported {
		if own[s] == "" {
			t.Errorf("no Chinese for %q of a report", s)
		}
		literals[s] = true
	}
	for s := range own {
		if !literals[s] {
			t.Errorf("no code uses the text %q", s)
		}
	}
}

func TestEvidenceOfHardwareIsTranslated(t *testing.T) {
	const raid, own = "md0 (raid1): 1 missing", "md1 (raid1): 1 missing"
	r := filled("x")
	r.Findings.Items = []operations.ReportFinding{
		{CheckID: "hardware.raid_degraded", Severity: "high", Evidence: raid + "\nsda: offline"},
		{CheckID: "auth.sudoers", Severity: "high", Evidence: own},
	}
	for language, want := range map[Language][]string{
		English: {raid, "sda: offline", own},
		Chinese: {"md0（raid1）：缺少 1 块磁盘", "sda：离线", own},
	} {
		var page bytes.Buffer
		if err := WriteHTML(&page, r, language); err != nil {
			t.Fatal(err)
		}
		file := strings.ReplaceAll(strings.Join(pagesOf(t, pdf(t, r, language)), ""), "\n", "")
		for _, s := range want {
			if !strings.Contains(page.String(), s) {
				t.Errorf("%s HTML has no %q", language, s)
			}
			if !strings.Contains(file, s) {
				t.Errorf("%s PDF has no %q", language, s)
			}
		}
	}
}
