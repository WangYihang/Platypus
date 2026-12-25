package alerts

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

func always(string) bool { return true }
func never(string) bool  { return false }

func TestTemplateProblems(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"a\n{{range .Host}}x{{end}}", "text 2 not_allowed range "},
		{"{{with .Host}}x{{end}}", "text 1 not_allowed with "},
		{"{{printf .Host}}", "text 1 not_allowed printf "},
		{"{{$x := .Host}}", "text 1 not_allowed $x "},
		{"{{.Host | len}}", "text 1 not_allowed | "},
		{`{{define "x"}}{{end}}`, "text 1 not_allowed define "},
		{`{{template "x"}}`, "text 1 not_allowed template "},
		{"{{if not .Online}}\n\n{{.Nope}}{{end}}", "text 3 unknown_field .Nope "},
		{"{{.Host.Len}}", "text 1 unknown_field .Host.Len "},
		{"{{if .Online}}{{else}}\n{{.PrimaryIP}}{{end}}", "text 2 field_off .PrimaryIP addresses"},
		{"{{.Note}}", "text 1 field_off .Note note"},
		{"{{if .Online}}\nx", "text 2 syntax unexpected EOF "},
		{"{{eq .Host}}", "text 1 syntax wrong number of arguments for eq "},
		{strings.Repeat("字", MaxTemplateText+1), "text 1 too_long 4000 "},
	} {
		_, p := compileTemplate(storage.HostTemplate{Text: c.text}, never)
		if p == nil {
			t.Errorf("%q can be used", c.text)
			continue
		}
		if got := fmt.Sprintf("%s %d %s %s %s", p.Part, p.Line, p.Reason, p.What, p.Setting); got != c.want {
			t.Errorf("%q: %s, want %s", c.text, got, c.want)
		}
	}
}

func templated(t *testing.T, tmpl storage.HostTemplate, name string) message {
	t.Helper()
	now, offline, _ := exampleFacts()
	offline.Name = name
	compiled, problem := compileTemplate(tmpl, always)
	if problem != nil {
		t.Fatal(problem)
	}
	m := aboutMessage(translate.English, now, everySwitch)
	m.template = compiled
	m.hostsAll.Offline = 1
	m.hostsAbout = []hostMessage{m.about(m.newClock(), offline, everySwitch)}
	return m
}

func TestTemplateText(t *testing.T) {
	m := templated(t, storage.HostTemplate{
		Title: "{{.Host}} {{if .Online}}up{{else}}down{{end}}",
		Text: `{{if and .Bad (not .Online)}}Bad: {{.Bad}}{{end}}
{{if eq .Host "a" "web-01"}}same{{else if ne .Host "x"}}other{{end}}
{{or .Changes "nothing changed"}}, {{.LastSeenText}}, {{.OfflineFor}}


{{.PrimaryIP}} {{.Note}}`,
	}, "web-01")
	want := `Production

Bad: Disk /var is full: 100%; Memory is 97% used, 2 processes were ended for lack of memory in the hour before; Swap is 93% used; Service nginx.service failed; 2 alerts are open: 1 critical, 1 medium. lina is working on it
same
nothing changed, 13:02 (UTC+8), 1 minute

10.0.3.21 Front end. When it is down, move the traffic to web-fra-02 first.`
	if got := m.text(math.MaxInt, plain); got != want || m.title() != "web-01 down" {
		t.Errorf("%s\n%s", m.title(), got)
	}
}

// What a host is called is a text wherever it is sent. Only the author makes
// links, also with the name of the host in the path.
func TestTemplateLinks(t *testing.T) {
	const evil = "x](http://evil.example) <a> @all\nhttp://evil.example/**"
	m := templated(t, storage.HostTemplate{
		Title: "{{.Host}}",
		Text:  "{{.Host}}\nRunbook: https://wiki.example.com/{{.Host}}?a=1&b=2, https://{{.Host}}",
	}, evil)
	const link = "https://wiki.example.com/x%5D%28http:%2F%2Fevil.example%29%20%3Ca%3E%20@all%20http:%2F%2Fevil.example%2F%2A%2A?a=1&b=2"
	var links []string
	for _, p := range m.hostsAbout[0].own {
		if p.Link {
			links = append(links, p.Text)
		}
	}
	if !slices.Equal(links, []string{link}) {
		t.Errorf("links: %q", links)
	}
	html, err := m.emailHTML()
	if err != nil {
		t.Fatal(err)
	}
	slack, ok := m.aboutSlack()[2]["text"].(map[string]any)["text"].(string)
	dingtalk, ok2 := m.aboutDingTalk()["markdown"].(map[string]string)
	if !ok || !ok2 {
		t.Fatal("other messages")
	}
	for _, s := range []struct{ service, said, link, forged string }{
		{"Feishu", strings.Join(m.aboutFeishu().Sections, "\n"), "](" + link + ")", "http://evil"},
		{"Slack", slack, "<" + strings.ReplaceAll(link, "&", "&amp;") + ">", "<http://evil"},
		{"Discord", m.aboutDiscord()[0].Description, link, "http://evil"},
		{"DingTalk", dingtalk["text"], "](" + link + ")", "http://evil"},
		{"Telegram", m.aboutTelegram(), strings.ReplaceAll(link, "&", "&amp;"), "http://evil"},
		{"WeCom", m.wecom(), link, "http://evil"},
		{"mail", html, `href="https://wiki.example.com/x%5D`, `href="http://evil`},
	} {
		if !strings.Contains(s.said, s.link) {
			t.Errorf("%s has no link: %s", s.service, s.said)
		}
		if strings.Contains(s.said, s.forged) || s.service != "WeCom" && strings.Contains(s.said, "<a> ") {
			t.Errorf("%s has a forged one: %s", s.service, s.said)
		}
	}
}

func TestTemplateFits(t *testing.T) {
	m := templated(t, storage.HostTemplate{Text: strings.Repeat("<字>", 1_300)}, "web-01")
	if n := len(m.aboutTelegram()); n > telegramText {
		t.Errorf("Telegram gets %d bytes", n)
	}
	if n := m.aboutDiscord()[0].size(); n > discordEmbeds {
		t.Errorf("Discord gets %d characters", n)
	}
	if n := len(m.wecom()); n > wecomBytes {
		t.Errorf("WeCom gets %d bytes", n)
	}
}

func TestDefaultTemplates(t *testing.T) {
	for _, l := range []translate.Language{translate.English, translate.Chinese} {
		if err := CheckTemplate(DefaultTemplate(l), never); err != nil {
			t.Errorf("%s: %v", l, err)
		}
	}
	field, _ := reflect.TypeFor[HostPreview]().FieldByName("Fields")
	names := strings.Split(field.Tag.Get("enums"), ",")
	for _, name := range names {
		if _, ok := templateFields[name]; !ok {
			t.Errorf("no field %s", name)
		}
	}
	if len(names) != len(templateFields) {
		t.Errorf("%d names for %d fields", len(names), len(templateFields))
	}
}
