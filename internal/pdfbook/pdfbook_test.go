package pdfbook

import (
	"os"
	"strings"
	"testing"
)

func TestWebsiteOfTheQRCode(t *testing.T) {
	config, err := os.ReadFile("../../website/site.config.ts")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), `"`+website+`"`) {
		t.Errorf("website/site.config.ts does not have %s", website)
	}
}

func TestWrap(t *testing.T) {
	p, err := newPaper(&Book{})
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
		for _, gs := range p.wrap(Text(tc.text), 10, 40, false) {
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
