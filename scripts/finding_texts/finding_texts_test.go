// Package finding_texts checks that the Chinese texts of security findings and
// of the sentences of the server (desktop/frontend/src/i18n/locales/zh-CN/
// findings.json) still say what the rules of the server and the plugins, and
// the calls of sentence.Of, say in English.
package finding_texts

import (
	"encoding/json"
	"flag"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	root    = "../../"
	chinese = "desktop/frontend/src/i18n/locales/zh-CN/findings.json"
	// english is what the Chinese was written from. Only this test reads it.
	english = "scripts/finding_texts/english.json"
)

var update = flag.Bool("update", false, "write "+english+" from the sources")

// texts has the texts by group ("finding", "check", "note", "sentence",
// "warning"), id and field.
// An "*" in an id stands for a part that differs.
type texts map[string]map[string]map[string]string

func (t texts) add(group, id string, fields map[string]string) {
	if t[group] == nil {
		t[group] = map[string]map[string]string{}
	}
	if old := t[group][id]; old != nil && !maps.Equal(old, fields) {
		panic("two texts for " + group + " " + id)
	}
	t[group][id] = fields
}

// flat has the texts by "group id: field".
func (t texts) flat() map[string]string {
	out := map[string]string{}
	for group, ids := range t {
		for id, fields := range ids {
			for field, text := range fields {
				out[group+" "+id+": "+field] = text
			}
		}
	}
	return out
}

func TestChineseFollowsEnglish(t *testing.T) {
	sources := texts{}
	goTexts(t, sources)
	rustTexts(t, sources)
	warningTexts(t, sources)
	if *update {
		write(t, sources)
	}
	now, was, zh := sources.flat(), read(t, english).flat(), read(t, chinese).flat()
	wrong := false
	for _, key := range slices.Sorted(maps.Keys(now)) {
		if old, ok := was[key]; ok && old != now[key] {
			wrong = true
			t.Errorf("%s changed in English\n  from %q\n  to   %q", key, old, now[key])
		} else if !ok {
			wrong = true
			t.Errorf("%s is new in English: %q", key, now[key])
		}
		if strings.TrimSpace(zh[key]) == "" {
			wrong = true
			t.Errorf("%s has no Chinese", key)
		} else if strings.HasPrefix(key, "sentence ") && !slices.Equal(values(zh[key]), values(now[key])) {
			wrong = true
			t.Errorf("%s has other values in Chinese: %q, not %q", key, zh[key], now[key])
		}
	}
	for _, key := range slices.Sorted(maps.Keys(was)) {
		if _, ok := now[key]; !ok {
			wrong = true
			t.Errorf("%s is gone in English", key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(zh)) {
		if _, ok := now[key]; !ok {
			wrong = true
			t.Errorf("%s is in Chinese only", key)
		}
	}
	if wrong {
		t.Logf("Write the Chinese in %s first, then run: go test ./scripts/finding_texts -update", chinese)
	}
}

// values are the {{values}} of a text.
func values(text string) []string {
	return slices.Compact(slices.Sorted(slices.Values(value.FindAllString(text, -1))))
}

var value = regexp.MustCompile(`{{\w+}}`)

func read(t *testing.T, file string) texts {
	raw, err := os.ReadFile(root + file)
	if err != nil {
		t.Fatal(err)
	}
	out := texts{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return out
}

func write(t *testing.T, all texts) {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "    ")
	if err := e.Encode(all); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+english, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}
