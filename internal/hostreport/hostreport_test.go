package hostreport

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/WangYihang/Platypus/internal/operations"
)

const hostile = "</td></table><script>alert(1)</script><img src=x onerror=alert(2)>\"' javascript:alert(3) \u202egnp.exe\u2066 \u200b\x1b[31m\u2028{{.Host}} "

// fill sets every string that v holds to text, every number to 1 and
// gives every list two elements, so that a new field is tested too.
func fill(v reflect.Value, text string) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(text)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint32:
		v.SetUint(1)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), text)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := range v.Len() {
			fill(v.Index(i), text)
		}
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		key, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key, text)
		fill(val, text)
		v.SetMapIndex(key, val)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Field(i).CanSet() { // not a private one, which no template reads
				fill(v.Field(i), text)
			}
		}
	}
}

var sections = []string{
	"findings", "alerts", "config", "ssh", "logins", "autostart", "containers", "environment", "history", "processes", "listeners", "services", "packages",
}

func filled(text string) *operations.HostReport {
	r := &operations.HostReport{}
	fill(reflect.ValueOf(r).Elem(), text)
	r.Sections = nil
	for _, name := range sections {
		r.Sections = append(r.Sections, operations.ReportSection{
			Section: name, Title: name, State: operations.ReportIncluded, CollectedAtUnix: 1, Incomplete: true, Notes: []string{text},
		})
	}
	r.Sections = append(r.Sections, operations.ReportSection{Section: "x", Title: "x", State: operations.ReportNotCollected, Notes: []string{text}})
	return r
}

func render(t *testing.T, r *operations.HostReport) string {
	t.Helper()
	var buf bytes.Buffer
	if err := WriteHTML(&buf, r); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// tags counts the elements by name, with their attributes.
func tags(t *testing.T, page string) (map[string]int, []html.Attribute) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	count, attrs := map[string]int{}, []html.Attribute{}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode {
			count[n.Data]++
			attrs = append(attrs, n.Attr...)
		}
	}
	return count, attrs
}

func TestHostileTextStaysText(t *testing.T) {
	page := render(t, filled(hostile+strings.Repeat("W", 5000)))
	harmless, _ := tags(t, render(t, filled("text")))
	got, attrs := tags(t, page)
	if !reflect.DeepEqual(got, harmless) {
		t.Errorf("host text added elements:\n%v\nwant\n%v", got, harmless)
	}
	for _, name := range []string{"script", "img", "link", "iframe", "form", "base", "object", "svg"} {
		if got[name] != 0 {
			t.Errorf("the page has a %s element", name)
		}
	}
	for _, a := range attrs {
		if !slices.Contains([]string{"class", "id", "href", "lang", "charset", "name", "content", "http-equiv"}, a.Key) {
			t.Errorf("attribute %s=%q", a.Key, a.Val)
		}
		if strings.Contains(a.Val, "alert(") || a.Key == "href" && !strings.HasPrefix(a.Val, "#") {
			t.Errorf("host text in %s=%q", a.Key, a.Val)
		}
	}
	for _, hidden := range []string{"\u202e", "\u2066", "\u200b", "\x1b", "\u2028"} {
		if strings.Contains(page, hidden) {
			t.Errorf("the page has a raw %q", hidden)
		}
	}
	if !strings.Contains(page, `\u202egnp.exe\u2066 \u200b\u001b[31m\u2028{{.Host}}`) {
		t.Error("hidden characters are not shown")
	}
}

func TestPolicyAllowsOnlyTheStyle(t *testing.T) {
	page := render(t, filled("text"))
	_, rest, _ := strings.Cut(page, "<style>")
	css, _, _ := strings.Cut(rest, "</style>")
	sum := sha256.Sum256([]byte(css))
	_, attrs := tags(t, page)
	want := fmt.Sprintf("default-src 'none'; style-src 'sha256-%s'; base-uri 'none'; form-action 'none'", base64.StdEncoding.EncodeToString(sum[:]))
	if !slices.ContainsFunc(attrs, func(a html.Attribute) bool { return a.Val == want }) {
		t.Errorf("no policy %s", want)
	}
	if strings.Contains(css, "url(") || strings.Contains(css, "@import") {
		t.Error("the style loads something")
	}
}

func TestStatesAndCutLists(t *testing.T) {
	names := make([]operations.ReportEnvVar, 500)
	r := &operations.HostReport{
		GeneratedAtUnix: 1_800_000_000, Host: operations.ReportHost{Hostname: "web-1", LastSeenAtUnix: 1_799_990_000},
		Sections: []operations.ReportSection{
			{Section: "environment", Title: "Environment variables", State: operations.ReportIncluded, CollectedAtUnix: 1_800_000_000 - 5*86400, Old: true},
			{Section: "services", Title: "Services", State: operations.ReportIncluded, CollectedAtUnix: 1_800_000_000},
			{Section: "ssh", Title: "SSH", State: operations.ReportNotCollected, Notes: []string{"It was never collected."}},
			{Section: "logins", Title: "Logins", State: operations.ReportNotPermitted, Needs: "inventory:history"},
			{Section: "history", Title: "Command history", State: operations.ReportLeftOut},
			{Section: "packages", Title: "Packages", State: operations.ReportFailed, Notes: []string{"The server could not read it."}},
		},
		Environment: &operations.ReportList[operations.ReportEnvVar]{Items: names, Total: 1240, Order: "by name"},
		Services:    &operations.ReportItems{ReportList: operations.ReportList[operations.HostFact]{Order: "by name"}},
	}
	page := render(t, r)
	for _, want := range []string{
		"<strong>500 of 1,240 shown</strong>, by name.", "500 of 1,240</td>", "Included, old", "5 days before this report", "None.",
		"No data. It was never collected.", "Not permitted: needs inventory:history.", "Left out by the author.",
		"Failed. The server could not read it.", "<strong>Offline</strong>, last seen 2027-01-15 05:13", "Commands were left out.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(page, `id="ssh"`) || strings.Contains(page, `href="#ssh"`) {
		t.Error("a section without data has a place of its own")
	}
}

func TestNumber(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1000: "-1,000", -100: "-100"} {
		if got := number(n); got != want {
			t.Errorf("number(%d) = %s, want %s", n, got, want)
		}
	}
}
