package translate

import (
	_ "embed" // the forms
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The details of problems, which internal/hostfacts writes in English and
// stores without codes, and why the server refused something. Their forms are those of lib/detailText.ts of the web
// UI: English and Chinese, with the values in the same order.
// scripts/finding_texts copies them.
//
//go:embed details.zh-CN.json
var detailsJSON []byte

// What a value of a form may be. %v is a form itself, and %w one or any text;
// %_ is technical text that the Chinese leaves out.
var detailValues = map[string]string{"%_": `.+?`, "%s": `(.+?)`, "%v": `(.+?)`, "%w": `(.+?)`, "%d": `(\d+)`, "%t": `(\d{4}-\d\d-\d\d \d\d:\d\d UTC)`}

type detailForm struct {
	source  string
	english *regexp.Regexp
	verbs   []string
	chinese string
}

// detailForms are tried in this order, so a form is before those that take more.
var detailForms = func() []detailForm {
	var forms struct{ Backups, Services, Hardware, Collectors, Refusals, Around [][2]string }
	if err := json.Unmarshal(detailsJSON, &forms); err != nil {
		panic(fmt.Sprintf("translate: %v", err))
	}
	verb := regexp.MustCompile(`%[svwdt_]`)
	var out []detailForm
	for _, f := range slices.Concat(forms.Backups, forms.Services, forms.Hardware, forms.Collectors, forms.Refusals, forms.Around) {
		pattern := verb.ReplaceAllStringFunc(regexp.QuoteMeta(f[0]), func(v string) string { return detailValues[v] })
		out = append(out, detailForm{f[0], regexp.MustCompile("^" + pattern + "$"), verb.FindAllString(strings.ReplaceAll(f[0], "%_", ""), -1), f[1]})
	}
	return out
}()

// Detail is the detail of a problem in l. known is false when a part of it has
// no form, such as text of a program: that part stays as it was sent.
func (l Language) Detail(sent string) (text string, known bool) {
	if l != Chinese {
		return sent, true
	}
	if text, known = chineseDetail(sent); known {
		return text, true
	}
	lines := strings.Split(sent, "; ")
	known = true
	for i, line := range lines {
		text, ok := chineseDetail(line)
		lines[i], known = text, known && ok
	}
	return strings.Join(lines, "；"), known
}

// chineseDetail is sent itself when it has no form.
func chineseDetail(sent string) (text string, known bool) {
	for _, form := range detailForms {
		if text, ok := form.chineseOf(sent); ok {
			return text, true
		}
	}
	return sent, false
}

func (f *detailForm) chineseOf(sent string) (string, bool) {
	found := f.english.FindStringSubmatch(sent)
	if found == nil {
		return "", false
	}
	values := make([]any, len(f.verbs))
	for i, verb := range f.verbs {
		value := found[i+1]
		if verb == "%v" || verb == "%w" {
			text, known := chineseDetail(value)
			if !known && verb == "%v" {
				return "", false
			}
			value = text
		}
		values[i] = value
	}
	return Both("", f.chinese).In(Chinese, values...), true
}
