package agent

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/pkg/options"
)

func TestParseLookOnlyArgs(t *testing.T) {
	t.Setenv(options.EnvDataDir, "")
	cases := []struct {
		args       []string
		wantAction string
		wantDir    string
		wantErr    bool
	}{
		{nil, "", "", false},
		{[]string{"on"}, "on", "", false},
		{[]string{"OFF"}, "off", "", false},
		{[]string{"on", "--data-dir", "/d"}, "on", "/d", false},
		{[]string{"off", "--data-dir=/e"}, "off", "/e", false},
		{[]string{"--data-dir", "/d", "on"}, "on", "/d", false},
		{[]string{"--data-dir"}, "", "", true},
		{[]string{"--what"}, "", "", true},
		{[]string{"on", "off"}, "", "", true},
	}
	for _, c := range cases {
		action, dir, err := parseLookOnlyArgs(c.args)
		if (err != nil) != c.wantErr {
			t.Errorf("%v: err = %v, wantErr = %v", c.args, err, c.wantErr)
			continue
		}
		if err != nil {
			continue
		}
		if action != c.wantAction || dir != c.wantDir {
			t.Errorf("%v: got (%q,%q), want (%q,%q)", c.args, action, dir, c.wantAction, c.wantDir)
		}
	}
}

func TestParseLookOnlyArgs_EnvDataDir(t *testing.T) {
	t.Setenv(options.EnvDataDir, "/from/env")
	action, dir, err := parseLookOnlyArgs([]string{"on"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if action != "on" || dir != "/from/env" {
		t.Fatalf("got (%q,%q), want (on,/from/env)", action, dir)
	}
}

func TestLookOnlyMain_OnOffRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if lookonly.Read(dir).Set {
		t.Fatal("fresh dir should read off")
	}
	if rc := lookOnlyMain([]string{"on", "--data-dir", dir}); rc != 0 {
		t.Fatalf("look-only on rc = %d", rc)
	}
	if !lookonly.Read(dir).Set {
		t.Fatal("after `look-only on`, the mark is not set")
	}
	if rc := lookOnlyMain([]string{"off", "--data-dir", dir}); rc != 0 {
		t.Fatalf("look-only off rc = %d", rc)
	}
	if lookonly.Read(dir).Set {
		t.Fatal("after `look-only off`, the mark is still set")
	}
}

func TestLookOnlyMain_RejectsBadArgs(t *testing.T) {
	if rc := lookOnlyMain([]string{"maybe"}); rc == 0 {
		t.Fatal("an unknown action should be refused with a non-zero code")
	}
}
