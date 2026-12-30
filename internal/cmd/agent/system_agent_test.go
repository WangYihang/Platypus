package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/sshserve"
	"github.com/WangYihang/Platypus/pkg/options"
)

func TestLookOnlyDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	own := agent.ResolveIdentityDir("")
	root := systemAgent{who: "of root", dir: "/root/.platypus/agent", how: "as root"}
	of := func(all ...systemAgent) func() []systemAgent { return func() []systemAgent { return all } }
	for name, c := range map[string]struct {
		dataDir string
		all     func() []systemAgent
		want    string
		err     string
	}{
		"no agent":        {all: of(), want: own},
		"named":           {dataDir: "/d", all: of(root), want: "/d"},
		"of the system":   {all: of(root), want: root.dir},
		"without a right": {all: of(systemAgent{who: "of root", how: "as root"}), err: "Run the same command as root"},
		"two":             {all: of(root, systemAgent{dir: "/other"}), err: "--data-dir"},
	} {
		got, err := lookOnlyDir(c.dataDir, c.all)
		if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestChooseAgent(t *testing.T) {
	key, other := testJoinKey(t), testJoinKey(t)
	same, foreign, empty, expired := enrolledDir(t, key.ServerKey), enrolledDir(t, other.ServerKey), t.TempDir(), enrolledUntil(t, key.ServerKey, -time.Minute)
	join := &options.Options{JoinKey: key.Text(), Join: true}
	token := &options.Options{Token: "plt_a.b", ServerKey: key.ServerKey, RemoteHost: "new.test", RemotePort: 443}
	at := func(dirs ...string) (all []systemAgent) {
		for _, dir := range dirs {
			all = append(all, systemAgent{who: "of root", dir: dir, how: "as root"})
		}
		return all
	}
	for name, c := range map[string]struct {
		opts   *options.Options
		all    []systemAgent
		own    bool // this user's default directory has an identity
		copied bool // it is that of the other agent
		want   string
		err    string
	}{
		"none":                           {opts: join},
		"of the same server":             {opts: join, all: at(same), want: same},
		"of the same server, a token":    {opts: token, all: at(same), want: same},
		"of another server":              {opts: join, all: at(foreign), err: "of another server"},
		"of another server, a token":     {opts: token, all: at(foreign), err: "of another server"},
		"one of each":                    {opts: join, all: at(foreign, same), want: same},
		"not joined yet":                 {opts: join, all: at(empty), want: empty},
		"expired":                        {opts: join, all: at(expired), want: expired},
		"this user has one of their own": {opts: join, all: at(same), own: true},
		"the same host in their own":     {opts: join, all: at(same), copied: true, want: same},
		"the user may not, a key":        {opts: join, all: at(""), err: "Run the same command as root"},
		"the user may not, a token":      {opts: token, all: at(""), err: "Run a new install command as root"},
		"a broken key":                   {opts: &options.Options{JoinKey: "pjoin_x"}, all: at(same), err: "join key"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			own := filepath.Join(home, ".platypus", "agent")
			if c.own {
				enrollTestIdentity(t, own, time.Now().Add(time.Hour))
			}
			if c.copied { // as the installation of the service leaves it
				if err := os.CopyFS(own, os.DirFS(same)); err != nil {
					t.Fatal(err)
				}
			}
			a, err := chooseAgent(c.opts, c.all)
			got := ""
			if a != nil {
				got = a.dir
			}
			if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Errorf("chose %q, %v; want %q, %q", got, err, c.want, c.err)
			}
		})
	}
}

func TestDataDirOf(t *testing.T) {
	for name, c := range map[string]struct {
		args, env []string
		want      string
	}{
		"option":      {args: []string{"a", "--data-dir", "/d"}, env: []string{"PLATYPUS_DATA_DIR=/e"}, want: "/d"},
		"with =":      {args: []string{"a", "--data-dir=/d"}, want: "/d"},
		"environment": {args: []string{"a"}, env: []string{"HOME=/h", "PLATYPUS_DATA_DIR=/e"}, want: "/e"},
		"home":        {args: []string{"a"}, env: []string{"HOME=/h"}, want: filepath.Join("/h", ".platypus", "agent")},
		"no home":     {args: []string{"a"}, want: ".platypus-agent"},
		"for SSH":     {args: []string{"a", sshserve.Command}, env: []string{"HOME=/h"}, want: ""},
	} {
		if got := dataDirOf(c.args, c.env); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestSplitProcArgs(t *testing.T) {
	raw := []byte("\x02\x00\x00\x00/bin/platypus-agent\x00\x00\x00\x00platypus-agent\x00--data-dir=/d\x00HOME=/h\x00A=b\x00\x00")
	args, env, ok := splitProcArgs(raw)
	if !ok || !slices.Equal(args, []string{"platypus-agent", "--data-dir=/d"}) || env[0] != "HOME=/h" {
		t.Errorf("%q, %q, %v", args, env, ok)
	}
	for _, bad := range []string{"", "\x05\x00\x00\x00x\x00y\x00"} {
		if _, _, ok := splitProcArgs([]byte(bad)); ok {
			t.Errorf("%q was taken", bad)
		}
	}
}
