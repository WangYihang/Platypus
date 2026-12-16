package main

import (
	"reflect"
	"strconv"
	"testing"
)

func TestParseGolangci(t *testing.T) {
	data := []byte(`{"Issues":[
	  {"FromLinter":"gocognit","Text":"cognitive complexity 57 of func ` + "`(*Server).Run`" + ` is high (> 15)",
	   "Pos":{"Filename":"cmd/x/main.go","Line":35,"Column":1}},
	  {"FromLinter":"gocyclo","Text":"cyclomatic complexity 16 of func ` + "`validKVKey`" + ` is high (> 15)",
	   "Pos":{"Filename":"internal/kv.go","Line":9,"Column":1}}
	],"Report":{}}`)
	got, err := parseGolangci(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{
		{Lang: "go", Metric: "cognitive", File: "cmd/x/main.go", Func: "(*Server).Run", Score: 57, Line: 35, Col: 1},
		{Lang: "go", Metric: "cyclomatic", File: "internal/kv.go", Func: "validKVKey", Score: 16, Line: 9, Col: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestParseGolangciRejectsOtherIssues(t *testing.T) {
	data := []byte(`{"Issues":[{"FromLinter":"typecheck","Text":"undefined: foo","Pos":{"Filename":"a.go"}}]}`)
	if _, err := parseGolangci(data); err == nil {
		t.Fatal("a typecheck failure must not pass as a clean run")
	}
	if _, err := parseGolangci(nil); err == nil {
		t.Fatal("empty output must be an error")
	}
}

func oxDiag(msg string, line, offset, length int) string {
	return `{"message":"` + msg + `","code":"eslint(complexity)","filename":"src/a.tsx",
	  "labels":[{"span":{"offset":` + strconv.Itoa(offset) + `,"length":` + strconv.Itoa(length) + `,"line":` + strconv.Itoa(line) + `,"column":3}}]}`
}

func TestParseOxlint(t *testing.T) {
	data := []byte(`{"diagnostics":[` +
		oxDiag("function `Page` has a complexity of 3. Maximum allowed is 0.", 1, 0, 1000) + "," +
		oxDiag("function has a complexity of 20. Maximum allowed is 0.", 5, 100, 50) + "," +
		oxDiag("method `m` has a complexity of 17. Maximum allowed is 0.", 9, 200, 300) + "," +
		oxDiag("async function has a complexity of 18. Maximum allowed is 0.", 10, 250, 20) + "," +
		oxDiag("function has a complexity of 19. Maximum allowed is 0.", 50, 2000, 20) +
		`]}`)
	got, err := parseOxlint(data, "desktop/frontend")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got {
		if f.File != "desktop/frontend/src/a.tsx" || f.Lang != "ts" || f.Metric != "cyclomatic" {
			t.Fatalf("bad finding %+v", f)
		}
		names = append(names, f.Func)
	}
	// Anonymous functions take the innermost named function around them.
	want := []string{"Page", "Page.<anonymous>", "m", "m.<anonymous>", "<anonymous>"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("got %q, want %q", names, want)
	}
	if got[1].Score != 20 || got[1].Line != 5 {
		t.Fatalf("got %+v", got[1])
	}
}

func TestParseOxlintRejectsOtherRules(t *testing.T) {
	data := []byte(`{"diagnostics":[{"message":"x","code":"eslint(no-debugger)","filename":"src/a.ts","labels":[]}]}`)
	if _, err := parseOxlint(data, "d"); err == nil {
		t.Fatal("want error")
	}
}

func TestParseClippy(t *testing.T) {
	// One JSON object per line, as cargo writes them.
	cognitive := func(text string, hs, he int) string {
		return `{"reason":"compiler-message","message":{"message":"the function has a cognitive complexity of (32/15)",` +
			`"code":{"code":"clippy::cognitive_complexity"},"spans":[{"file_name":"src/derive.rs","line_start":645,` +
			`"column_start":8,"is_primary":true,"text":[{"text":"` + text + `","highlight_start":` + strconv.Itoa(hs) +
			`,"highlight_end":` + strconv.Itoa(he) + `}]}]}}`
	}
	data := []byte(`{"reason":"compiler-artifact","target":{"name":"x"}}
{"reason":"compiler-message","message":{"message":"unused variable","code":{"code":"unused_variables"},"spans":[]}}
{"reason":"compiler-message","message":{"message":"1 warning emitted","code":null,"spans":[]}}
` + cognitive("pub fn gather(h: &mut dyn Host) -> Report {", 8, 14) + "\n" +
		cognitive("    let f = move |x| {", 13, 21) + "\n" +
		`{"reason":"build-finished","success":true}` + "\n")
	got, err := parseClippy(data, "examples/plugins/system/sys-config-audit")
	if err != nil {
		t.Fatal(err)
	}
	want := []Finding{
		{Lang: "rust", Metric: "cognitive", File: "examples/plugins/system/sys-config-audit/src/derive.rs",
			Func: "gather", Score: 32, Line: 645, Col: 8},
		{Lang: "rust", Metric: "cognitive", File: "examples/plugins/system/sys-config-audit/src/derive.rs",
			Func: "<closure>", Score: 32, Line: 645, Col: 8},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}
