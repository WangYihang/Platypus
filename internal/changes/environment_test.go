package changes

import (
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/inventory"
)

func TestScript(t *testing.T) {
	for args, want := range map[string]string{
		"/usr/bin/python3.11 -u app.py --token abc":        "/srv/app.py",
		"/usr/bin/python3 -W ignore /opt/x/run.py":         "/opt/x/run.py",
		"/usr/bin/python3 -m http.server 80":               "http.server",
		"/usr/bin/python3 -Ic password='x'":                "",
		"/usr/bin/python3":                                 "",
		"/usr/bin/node --require ./trace.js dist/main.js":  "/srv/dist/main.js",
		"/usr/bin/node -e secret":                          "",
		"/usr/bin/perl -ne secret":                         "",
		"/bin/bash -lc secret":                             "",
		"/bin/bash":                                        "",
		"/bin/sh -e /etc/init.d/x start":                   "/etc/init.d/x",
		"/usr/bin/java -Dkey=secret -cp a.jar com.x.Main":  "com.x.Main",
		"/usr/bin/java -Xshare -jar /opt/app.jar":          "/opt/app.jar",
		"/usr/bin/deno run -A https://user:secret@x/y.ts":  "",
		"/usr/sbin/nginx -g secret":                        "",
		"/bin/busybox crond -f":                            "crond",
		`C:\\Windows\\powershell.exe -File C:\\a\\run.ps1`: `C:\\a\\run.ps1`,
	} {
		argv := strings.Fields(args)
		if got := script(argv[0], &inventory.EnvProcess{Cmdline: argv, Cwd: "/srv"}); got != want {
			t.Errorf("%s: %q, want %q", args, got, want)
		}
	}
	// The name an applet was called by.
	if got := script("/bin/busybox", &inventory.EnvProcess{Cmdline: []string{"/sbin/syslogd", "-n"}}); got != "syslogd" {
		t.Errorf("applet = %q", got)
	}
}

func TestEnvironmentItems(t *testing.T) {
	proc := func(pid int, exe, cwd string, env map[string]string) inventory.EnvProcess {
		return inventory.EnvProcess{PID: pid, User: "www", Executable: exe, Cmdline: []string{exe}, Cwd: cwd, Environment: env}
	}
	unread := proc(5, "/bin/db", "/", nil)
	unread.EnvironmentError = "permission denied"
	c := environmentItems(Key("k"), &inventory.Snapshot{
		Processes: []inventory.EnvProcess{
			{PID: 2, Name: "kthreadd"},
			proc(3, "/bin/web", "/srv", map[string]string{"A": "1", "B": "1", "INVOCATION_ID": "x", "PWD": "/"}),
			proc(4, "/bin/web (deleted)", "/srv", map[string]string{"A": "1", "B": "2"}),
			unread,
			proc(7, "/bin/chrome", "/", map[string]string{"al-token": "x", "eatures": "y"}),
			proc(6, "/bin/vim", "/home/www", map[string]string{"TERM": "xterm"}),
		},
		Files: []inventory.EnvFile{{Path: "/etc/environment", Variables: map[string]string{"TOKEN": "s3cret"}}},
	})
	var got []string
	for _, it := range c.Items {
		s := it.Title
		for _, f := range it.Fields {
			if !f.Info {
				s += " " + f.Name + "=" + f.Value
			}
		}
		got = append(got, s)
	}
	want := []string{
		"Program /bin/web working_directory=/srv", "Program /bin/db working_directory=/", "Program /bin/chrome working_directory=/", "Program /bin/vim", "File /etc/environment",
		"Variable TOKEN of file /etc/environment value=s3cret", "Variable A of program /bin/web value=1",
		"Variable B of program /bin/web", // the two processes do not agree
	}
	if !slices.Equal(got, want) {
		t.Errorf("items = %q\nwant %q", got, want)
	}
	if c.Unread.All || !slices.Equal(c.Unread.Sources, []string{"program|/bin/db||www", "program|/bin/chrome||www"}) {
		t.Errorf("unread = %+v", c.Unread)
	}
}

func TestEnvironmentLimit(t *testing.T) {
	vars := map[string]string{}
	for i := range maxItems {
		vars["V"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strings.Repeat("0", i/26%10)+Key("k").Digest(string(rune(i)))] = ""
	}
	c := environmentItems(Key("k"), &inventory.Snapshot{Files: []inventory.EnvFile{{Path: "/a", Variables: vars}}})
	if len(vars) != maxItems || len(c.Items) != maxItems || !c.Full {
		t.Errorf("%d of %d items, full: %v", len(c.Items), len(vars), c.Full)
	}
}

// A process may write anything over its arguments, and a title is not masked.
func TestTitleOfAProgramWithoutExecutable(t *testing.T) {
	for arg, want := range map[string]string{"/opt/agent": "Program /opt/agent", "worker: token=abc": "Program worker"} {
		got := environmentItems(Key("k"), &inventory.Snapshot{Processes: []inventory.EnvProcess{{Name: "worker", User: "alice", Cmdline: []string{arg}}}})
		if len(got.Items) != 1 || got.Items[0].Title != want || got.Items[0].Place != strings.TrimPrefix(want, "Program ") {
			t.Errorf("%q: %+v", arg, got.Items)
		}
	}
}
