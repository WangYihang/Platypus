package alerts

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
	"github.com/WangYihang/Platypus/internal/weeklyreport"
)

// What Gmail and Outlook support, or do without: https://www.caniemail.com
var (
	mailTags = strings.Fields("html head meta title style body table tbody tr td div span b a img br")
	mailCSS  = strings.Fields(`background-color border border-color border-left border-radius border-top color display font-family font-size font-weight
		height line-height margin max-width mso-padding-alt padding padding-bottom padding-right padding-top text-align text-decoration
		vertical-align width word-break`)
	declared = regexp.MustCompile(`(?:^|;)\s*([a-z-]+)\s*:`)
)

// A mail is escaped, tells nobody that it was opened, and has only what mail programs know.
func TestEmailHTML(t *testing.T) {
	const evil = `<script>x</script>"><img src="https://evil.example/x.png">`
	base := message{language: translate.English, project: &storage.Project{Name: evil}, channel: evil, late: evil, web: "https://p.example/projects/p", now: time.Unix(1_800_000_000, 0)}
	news, names, report, test := base, base, base, base
	news.listed = []storage.NoticedAlert{{Event: storage.AlertEventOpened, Alert: &storage.Alert{HostID: "h", Hostname: evil, Title: evil, Severity: "high"}}}
	news.total = map[string]int{storage.AlertEventOpened: 9}
	names.summary = exampleSummary(base.now)
	names.summary.DisksNearlyFull.First[0].Name = evil
	report.summary, report.report = names.summary, []byte("%PDF-")
	report.digest = weeklyreport.Digest{
		Figures: []weeklyreport.Figure{{Value: 2, Label: evil, Notes: []string{evil}, Severity: "critical"}, {Value: 5, Label: "x"}},
		Tasks:   []weeklyreport.Task{{What: evil, Host: evil}},
	}
	test.test = true
	for name, m := range map[string]message{"news": news, "names": names, "report": report, "test": test} {
		page, err := m.emailHTML()
		if err != nil {
			t.Fatal(err)
		}
		if len(page) > 60_000 { // Gmail cuts at 102 kB
			t.Errorf("%s: %d bytes", name, len(page))
		}
		doc, err := html.Parse(strings.NewReader(page))
		if err != nil {
			t.Fatal(err)
		}
		pictures := 0
		for n := range doc.Descendants() {
			if n.Type != html.ElementNode {
				continue
			}
			if !slices.Contains(mailTags, n.Data) {
				t.Errorf("%s: <%s>", name, n.Data)
			}
			for _, a := range n.Attr {
				switch a.Key {
				case "src":
					pictures++
					if a.Val != "cid:wave" && a.Val != "cid:mark" {
						t.Errorf("%s: fetches %s", name, a.Val)
					}
				case "href":
					if !strings.HasPrefix(a.Val, m.web) {
						t.Errorf("%s: leads to %s", name, a.Val)
					}
				case "style":
					for _, property := range declared.FindAllStringSubmatch(a.Val, -1) {
						if !slices.Contains(mailCSS, property[1]) {
							t.Errorf("%s: %s in %s", name, property[1], a.Val)
						}
					}
				}
			}
		}
		if pictures != 2 {
			t.Errorf("%s: %d pictures", name, pictures)
		}
	}
}
