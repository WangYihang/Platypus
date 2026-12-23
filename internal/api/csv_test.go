package api

import (
	"encoding/csv"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

func TestCSVWriterQuotesFormulas(t *testing.T) {
	var b strings.Builder
	w := newCSVWriter(&b)
	in := []string{"=1+1", "+1", "-1", "@x", "\tx", "\rx", "a=b", "", "plain"}
	if err := w.Write(in); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	got, err := csv.NewReader(strings.NewReader(b.String())).Read()
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"'=1+1", "'+1", "'-1", "'@x", "'\tx", "'\rx", "a=b", "", "plain"} {
		if got[i] != want {
			t.Errorf("cell %q = %q, want %q", in[i], got[i], want)
		}
	}
	if in[0] != "=1+1" {
		t.Error("the row of the caller was changed")
	}
}

// Every CSV goes through csvWriter: no other file of the package writes one.
func TestOnlyCSVWriterWritesCSV(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := f.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "csv.go" {
			continue
		}
		src, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range src.Imports {
			if im.Path.Value == `"encoding/csv"` {
				t.Errorf("%s writes CSV itself; use newCSVWriter", name)
			}
		}
	}
}
