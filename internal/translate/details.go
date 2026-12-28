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

// detailForms and changeForms are tried in this order, so a form is before
// those that take more. The titles of changes, as "File %s", are apart: they
// would take other texts.
var detailForms, changeForms = func() (details, changes []detailForm) {
	var forms struct{ Backups, Services, Hardware, Collectors, Files, SSH, Refusals, Around, Changes [][2]string }
	if err := json.Unmarshal(detailsJSON, &forms); err != nil {
		panic(fmt.Sprintf("translate: %v", err))
	}
	verb := regexp.MustCompile(`%[svwdt_]`)
	read := func(rows [][2]string) (out []detailForm) {
		for _, f := range rows {
			pattern := verb.ReplaceAllStringFunc(regexp.QuoteMeta(f[0]), func(v string) string { return detailValues[v] })
			out = append(out, detailForm{f[0], regexp.MustCompile("^" + pattern + "$"), verb.FindAllString(strings.ReplaceAll(f[0], "%_", ""), -1), f[1]})
		}
		return out
	}
	return read(slices.Concat(forms.Backups, forms.Services, forms.Hardware, forms.Collectors, forms.Files, forms.SSH, forms.Refusals, forms.Around)), read(forms.Changes)
}()

// ChangeTitle is what changed on a host in l, as internal/changes names it.
// known is false when it has no form.
func (l Language) ChangeTitle(sent string) (text string, known bool) {
	if l != Chinese {
		return sent, true
	}
	return byForm(changeForms, sent)
}

// Detail is the detail of a problem in l. known is false when a part of it has
// no form, such as text of a program: that part stays as it was sent.
func (l Language) Detail(sent string) (text string, known bool) {
	if l != Chinese {
		return sent, true
	}
	lines := strings.Split(sent, "; ")
	known = true
	for i, line := range lines {
		text, ok := chineseDetail(line)
		lines[i], known = text, known && ok
	}
	// Some forms have a "; " of their own.
	if whole, ok := chineseDetail(sent); ok && !known {
		return whole, true
	}
	return strings.Join(lines, "；"), known
}

// chineseDetail is sent itself when it has no form.
func chineseDetail(sent string) (text string, known bool) { return byForm(detailForms, sent) }

func byForm(forms []detailForm, sent string) (text string, known bool) {
	for _, form := range forms {
		if text, ok := form.chineseOf(sent, forms); ok {
			return text, true
		}
	}
	return sent, false
}

func (f *detailForm) chineseOf(sent string, forms []detailForm) (string, bool) {
	found := f.english.FindStringSubmatch(sent)
	if found == nil {
		return "", false
	}
	values := make([]any, len(f.verbs))
	for i, verb := range f.verbs {
		value := found[i+1]
		if verb == "%v" || verb == "%w" {
			text, known := byForm(forms, value)
			if !known && verb == "%v" {
				return "", false
			}
			value = text
		}
		values[i] = value
	}
	return Both("", f.chinese).In(Chinese, values...), true
}
