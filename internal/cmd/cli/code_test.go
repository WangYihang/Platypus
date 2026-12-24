package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCodeFor(t *testing.T) {
	const server = "https://platypus.example.com"
	for _, c := range []struct{ line, server, code string }{
		{"platypus.example.com/ABC", server, "ABC"},
		{"platypus.example.com/t1.ABC", server, "t1.ABC"},
		{"PLATYPUS.example.com:443/ABC", server, "ABC"},
		{"platypus.example.com/ABC", server + ":443", "ABC"},
		{"platypus.example.com:8443/ABC", server + ":8443", "ABC"},
		{"xn--bcher-kva.example/ABC", "https://Bücher.example", "ABC"},
		{"[2001:db8::1]:8443/ABC", "https://[2001:DB8:0::1]:8443", "ABC"},
		{"[2001:db8::1]/ABC", "https://[2001:db8::1]", "ABC"},
		{"127.0.0.1:7331/ABC", "http://127.0.0.1:7331", "ABC"},
		{"platypus.example.com/ABC", server + "/base", "ABC"},

		{"ABC", server, ""},
		{"/ABC", server, ""},
		{"platypus.example.com/ABC", "https://platypus.example.org", ""},
		{"platypus.example.com/ABC", "https://platypus.example.com.evil.example", ""},
		{"platypus.example.com/ABC", server + ":8443", ""},
		{"evil.example/platypus.example.com/ABC", server, ""},
		{"platypus.example.com/x/ABC", server, ""},
	} {
		code, err := codeFor(c.line, c.server)
		if code != c.code || (err == nil) != (c.code != "") {
			t.Errorf("%s for %s: %q, %v", c.line, c.server, code, err)
		}
	}
}

// A Cyrillic "a" looks like the Latin one.
func TestCodeForShowsTheDifference(t *testing.T) {
	for server, want := range map[string]string{
		"https://pl\u0430typus.example.com:8443": "talking to xn--pltypus-3fg.example.com:8443,",
		"https://[2001:db8::1]:8443":             "talking to [2001:db8::1]:8443,",
	} {
		if _, err := codeFor("platypus.example.com/ABC", server); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", server, err)
		}
	}
}

// A server that looks like the user's own must not see the code of that one.
func TestACodeForAnotherServerIsNotSent(t *testing.T) {
	home(t)
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer s.Close()
	for _, args := range [][]string{{"login", s.URL}, {"forward", "-D", "0", "--server", s.URL}} {
		r := cli(t, "platypus.example.com/t1.SECRET\n", args...)
		if r.code != exitUsage || !strings.Contains(r.errOut, "for platypus.example.com, but you are talking to "+hostOf(s.URL)) || strings.Contains(r.errOut, "SECRET") {
			t.Errorf("%s: %+v", args[0], r)
		}
		if !strings.Contains(r.errOut, "Code from the web UI of "+s.URL) {
			t.Errorf("%s does not name the server: %s", args[0], r.errOut)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests", n)
	}
}
