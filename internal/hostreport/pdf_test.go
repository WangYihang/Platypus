package hostreport

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"regexp"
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
		if !strings.Contains(page, fmt.Sprintf("\n%d / %d\n", i+1, len(pages))) {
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
	// The contents say on which page a section starts.
	m := regexp.MustCompile(`(?s)\n软件包\n(.*)`).FindStringSubmatch(pages[0])
	if m == nil {
		t.Fatalf("no packages in the contents: %s", pages[0])
	}
	start := 0
	for i, page := range pages[1:] {
		if strings.Contains(page, "\n软件包\n") {
			start = i + 2
		}
	}
	if start == 0 || !strings.Contains(pages[0], fmt.Sprintf("\n%d\n", start)) {
		t.Errorf("packages start on page %d, which the contents do not say: %s", start, pages[0])
	}
	all := strings.Join(pages, "")
	for _, want := range []string{"王小明", "每日报表", "バックアップ", `\u1f680`, "root 可以用密码登录"} {
		if !strings.Contains(strings.ReplaceAll(all, "\n", ""), want) {
			t.Errorf("the PDF lacks %q", want)
		}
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
	p, err := newPaper(&document{Language: Chinese})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ text, want string }{
		{"one two three", "one two |three"},
		{"/usr/share/doc", "/usr/|share/|doc"},
		{"WWWWWWWWW", "WWWW|WWWW|W"},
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
