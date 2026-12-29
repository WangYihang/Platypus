package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
)

func complete(t *testing.T, words ...string) []string {
	t.Helper()
	words[len(words)-1] += "."
	return strings.Fields(cli(t, "", append([]string{completeCommand}, words...)...).out)
}

func TestCompletion(t *testing.T) {
	home(t)
	store, err := profile.Open()
	if err != nil {
		t.Fatal(err)
	}
	hosts := apiServer(t, 200, `{"hosts":[{"hostname":"web-1"},{"hostname":"$(reboot)"},{"hostname":"-x;id"},{"hostname":"--all"},{"hostname":"db"},{"hostname":"数据库"}]}`)
	if _, err := store.SignIn("work", profile.Profile{Server: hosts}, "pat_x"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ words, want []string }{
		"a command":      {[]string{"pro"}, []string{"profile", "project", "problem"}},
		"in a group":     {[]string{"alert", ""}, []string{"list", "show", "ack", "take"}},
		"a flag":         {[]string{"alert", "list", "--sev"}, []string{"--severity"}},
		"its value":      {[]string{"alert", "list", "--severity", "h"}, []string{"high"}},
		"an argument":    {[]string{"completion", "z"}, []string{"zsh"}},
		"a profile":      {[]string{"profile", "use", ""}, []string{"work"}},
		"a host":         {[]string{"host", "show", "--json", ""}, []string{"web-1", "db", "数据库"}},
		"in a flag":      {[]string{"forward", "-L", "1:a:1", "--host", "w"}, []string{"web-1"}},
		"for a plugin":   {[]string{"plugin", "install", "fail2ban", "--host", "d"}, []string{"db"}},
		"terminals too":  {[]string{"terminal", ""}, []string{"list", "attach", "end", "web-1", "db", "数据库"}},
		"flags of one":   {[]string{"terminal", "--shell", "sh", "--k"}, []string{"--keep"}},
		"after two dash": {[]string{"host", "show", "--", ""}, nil},
		"not signed in":  {[]string{"host", "show", "--profile", "other", ""}, nil},
	} {
		got := complete(t, c.words...)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		if r := cli(t, "", "completion", shell); r.code != 0 || !strings.Contains(r.out, completeCommand) {
			t.Errorf("%s: %+v", shell, r)
		}
	}
}
