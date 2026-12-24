package hostreport

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/WangYihang/Platypus/internal/operations"
)

func pdf(t *testing.T, r *operations.HostReport, l Language) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := WritePDF(&b, r, l); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var (
	stream = regexp.MustCompile(`(?s)stream\n(.*?)\nendstream`)
	shown  = regexp.MustCompile(`(?s)\(((?:\\.|[^\\()])*)\) ?Tj`)
	quoted = regexp.MustCompile(`(?s)\\(.)`)
)

// pagesOf is the text of each page, a line for each piece that is drawn.
func pagesOf(t *testing.T, file []byte) []string {
	t.Helper()
	var pages []string
	for _, m := range stream.FindAllSubmatch(file, -1) {
		zr, err := zlib.NewReader(bytes.NewReader(m[1]))
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(zr)
		var page strings.Builder
		for _, s := range shown.FindAllSubmatch(raw, -1) {
			text := quoted.ReplaceAllFunc(s[1], func(q []byte) []byte {
				if q[1] == 'r' {
					return []byte{'\r'}
				}
				return q[1:]
			})
			units := make([]uint16, len(text)/2)
			for i := range units {
				units[i] = uint16(text[2*i])<<8 | uint16(text[2*i+1])
			}
			page.WriteString(string(utf16.Decode(units)) + "\n")
		}
		if page.Len() > 0 {
			pages = append(pages, page.String())
		}
	}
	return pages
}

func TestPDFOfALargeReport(t *testing.T) {
	pages := pagesOf(t, pdf(t, large(), Chinese))
	if len(pages) < 200 {
		t.Fatalf("%d pages", len(pages))
	}
	// Each page has its number, and one with rows of variables their head.
	names := regexp.MustCompile(`(?m)^APP_SETTING_\d+$`)
	withRows, rows := 0, 0
	for i, page := range pages {
		if i > 0 && !strings.Contains(page, fmt.Sprintf("\n%d / %d\n", i+1, len(pages))) {
			t.Errorf("page %d has no number", i+1)
		}
		if n := len(names.FindAllString(page, -1)); n > 0 {
			withRows, rows = withRows+1, rows+n
			if !strings.Contains(page, "名称\n") {
				t.Errorf("page %d has rows without their head", i+1)
			}
		}
	}
	if withRows < 10 || rows != 500 {
		t.Errorf("%d variables on %d pages", rows, withRows)
	}
	all := strings.Join(pages, "")
	for _, want := range []string{"王小明", "每日报表", "バックアップ", `\u1f680`, "root 可以用密码登录"} {
		if !strings.Contains(strings.ReplaceAll(all, "\n", ""), want) {
			t.Errorf("the PDF lacks %q", want)
		}
	}
}

// What needs attention is on the first pages, and a secret that many
// processes have is one problem.
func TestUsualReportIsShort(t *testing.T) {
	r := &operations.HostReport{Host: operations.ReportHost{Hostname: "web"}}
	for _, name := range sections[:len(sections)-1] {
		r.Sections = append(r.Sections, operations.ReportSection{Section: name, Title: name, State: operations.ReportNotCollected})
	}
	for _, name := range []string{"packages", "autostart", "environment", "config", "listeners"} {
		r.Sections = append(r.Sections, operations.ReportSection{Section: name, Title: "Section " + name, State: operations.ReportIncluded})
	}
	var leaks []operations.ReportLeak
	for i := range 60 {
		leaks = append(leaks, operations.ReportLeak{Risk: "medium", Category: "env", Title: "Generic secret assignment", Location: fmt.Sprintf("pid=%d comm=node env=API_TOKEN", i), Remediation: "Rotate it."})
	}
	var entries []operations.ReportEntry
	for i := range 110 {
		entries = append(entries, operations.ReportEntry{Kind: "systemd", Name: fmt.Sprintf("job-%d.service", i), Path: fmt.Sprintf("/usr/lib/systemd/system/job-%d.service", i), User: "root", Trigger: "boot", Enabled: true})
	}
	var vars []operations.ReportEnvVar
	for i := range 250 {
		vars = append(vars, operations.ReportEnvVar{Name: fmt.Sprintf("APP_SETTING_%d", i), Processes: 3})
	}
	var packages []operations.HostFact
	for i := range 800 {
		packages = append(packages, operations.HostFact{Name: fmt.Sprintf("libexample%d-dev", i), Value: "1.24.0-2ubuntu7"})
	}
	config, autostart, environment := reported("", 0, leaks...), reported("", 0, entries...), reported("", 0, vars...)
	r.Config, r.Autostart, r.Environment = &config, &autostart, &environment
	r.Listeners = &operations.ReportItems{}
	r.Packages = &operations.ReportItems{ReportList: reported("", 0, packages...)}

	pages := pagesOf(t, pdf(t, r, English))
	appendix := slices.IndexFunc(pages, func(p string) bool { return strings.HasPrefix(p, "Appendix A  Section packages\n") })
	if appendix < 0 || appendix > 9 || len(pages) > 25 {
		t.Fatalf("%d pages, the appendix after %d", len(pages), appendix)
	}
	first, rest := strings.Join(pages[:appendix], ""), strings.Join(pages[appendix:], "")
	if strings.Count(first, "Rotate it.") != 1 || strings.Count(first, "env=API_TOKEN") != 60 {
		t.Error("the secret is not one problem with 60 places")
	}
	if !strings.Contains(first, "\n3.2  Section listeners\n") || strings.Contains(first, "libexample") || strings.Count(rest, "libexample") != 800 {
		t.Error("a list is in the wrong part")
	}
}

// Each reference has the page on which its target is, and leads somewhere.
func TestReferences(t *testing.T) {
	r := large()
	r.Findings.Items[0].CheckID = "package_audit.security_updates_pending"
	r.Sections[1].Incomplete = true
	r.Sections = append(r.Sections, operations.ReportSection{Section: "ssh", Title: "SSH", State: operations.ReportIncluded})
	r.SSH = &operations.ReportSSH{}
	file := pdf(t, r, Chinese)
	pages := pagesOf(t, file)
	reference := regexp.MustCompile(`(?:第 ([0-9.]+) 节|(附录 [A-Z]))，第 (\d+) 页`)
	seen := map[string]bool{}
	for i, page := range pages {
		for _, m := range reference.FindAllStringSubmatch(strings.ReplaceAll(page, "\n", ""), -1) {
			target := m[1] + m[2]
			seen[target] = true
			// After the cover and the contents, its heading is the first text with its number.
			at := 3 + slices.IndexFunc(pages[2:], func(p string) bool { return strings.Contains("\n"+p, "\n"+target+"  ") })
			if m[3] != fmt.Sprint(at) {
				t.Errorf("page %d: %s, but it is on page %d", i+1, m[0], at)
			}
		}
	}
	for _, want := range []string{"2.1.1", "3.2", "4.1", "附录 E"} {
		if !seen[want] {
			t.Errorf("nothing refers to %s", want)
		}
	}
	// A link without a target would lead to page 0, which has the object 1.
	if !bytes.Contains(file, []byte("/Dest [")) || bytes.Contains(file, []byte("/Dest [1 0 R")) {
		t.Error("a link leads nowhere")
	}
	// The contents have the page of each chapter.
	for _, m := range regexp.MustCompile(`(?m)^((?:附录 [A-Z]|\d)  .+)$`).FindAllString(pages[1], -1) {
		at := 3 + slices.IndexFunc(pages[2:], func(p string) bool { return strings.Contains("\n"+p, "\n"+m+"\n") })
		if at < 3 || !strings.Contains(pages[1], fmt.Sprintf("\n%d\n", at)) {
			t.Errorf("%s is on page %d, which the contents do not say", m, at)
		}
	}
}

// A host cannot make the server draw thousands of pages: each section is cut,
// the cover says so, and what comes after it is there.
func TestPDFOfEndlessLines(t *testing.T) {
	r := large()
	for i := range r.Findings.Items {
		r.Findings.Items[i].Evidence = strings.Repeat("a\n", 2000)
	}
	file := pdf(t, r, Chinese)
	pages := pagesOf(t, file)
	if len(pages) > 700 { // without the limit: more than 17,000
		t.Errorf("%d pages", len(pages))
	}
	if bytes.Contains(file, []byte("/Dest [1 0 R")) {
		t.Error("a link leads nowhere")
	}
	cut := slices.IndexFunc(pages, func(p string) bool { return strings.Contains(p, "内容在此截断") }) + 1
	if want := fmt.Sprintf("2.1  安全问题  在第 %d 页截断", cut); cut == 0 || !strings.Contains(strings.ReplaceAll(pages[1], "\n", ""), want) || !strings.Contains(pages[0], "有 1 节在 PDF 中被截断") {
		t.Errorf("the contents do not say %q, or the cover nothing: %s", want, pages[1])
	}
	if all := strings.Join(pages, ""); !strings.Contains(all, "libexample4999-dev") {
		t.Error("the last section is not whole")
	}
	if strings.Contains(strings.Join(pagesOf(t, pdf(t, large(), Chinese)), ""), "内容在此截断") {
		t.Error("a large report is cut")
	}
}

func TestWebsiteOfTheQRCode(t *testing.T) {
	config, err := os.ReadFile("../../website/site.config.ts")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), `"`+website+`"`) {
		t.Errorf("website/site.config.ts does not have %s", website)
	}
}

func TestPDFOfHostileText(t *testing.T) {
	file := pdf(t, filled(hostile+strings.Repeat("W", 5000)+"https://evil.example/"), English)
	for _, action := range []string{"/URI", "/JavaScript", "/JS", "/Launch", "/OpenAction", "/GoToR"} {
		if bytes.Contains(file, []byte(action)) {
			t.Errorf("the PDF has %s", action)
		}
	}
	text := strings.Join(pagesOf(t, file), "")
	for _, hidden := range []string{"\u202e", "\u2066", "\u200b", "\x1b", "\u2028"} {
		if strings.Contains(text, hidden) {
			t.Errorf("the PDF has a raw %q", hidden)
		}
	}
	if !strings.Contains(text, `\u202egnp.exe`) {
		t.Error("hidden characters are not shown")
	}
}

// Without maxRun this takes hours.
func TestPDFOfAllCharactersInARow(t *testing.T) {
	var all strings.Builder
	for r := rune(0x4e00); r < 0x9fa5; r++ {
		all.WriteRune(r)
	}
	r := &operations.HostReport{Host: operations.ReportHost{Hostname: "web", Note: all.String()}}
	text := strings.Join(pagesOf(t, pdf(t, r, English)), "")
	if !strings.Contains(text, "一") || !strings.Contains(text, `\u4ec8`) {
		t.Error("the text is cut")
	}
}

func TestPDFIsTheSameEachTime(t *testing.T) {
	r := filled("text")
	if !bytes.Equal(pdf(t, r, Chinese), pdf(t, r, Chinese)) {
		t.Error("two files of a report differ")
	}
}

func TestWrap(t *testing.T) {
	p, err := newPaper(&book{Language: Chinese})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ text, want string }{
		{"one two three", "one two|three"},
		{"/usr/share/doc", "/usr/|share/|doc"},
		{"WWWWWWWWW", "WWW|WWW|WWW"},
		{"商城前端，服务器", "商城前|端，服务|器"}, // no line starts with the comma
	} {
		var got []string
		for _, gs := range p.wrap(styled(tc.text, plain), 10, 40, false) {
			s := ""
			for _, g := range gs {
				s += string(g.r)
			}
			got = append(got, s)
		}
		if lines := strings.Join(got, "|"); lines != tc.want {
			t.Errorf("%s: %s, want %s", tc.text, lines, tc.want)
		}
	}
}
