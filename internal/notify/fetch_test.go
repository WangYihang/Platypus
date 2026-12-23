package notify

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/ipranges"
)

func noProxy(*http.Request) (*url.URL, error) { return nil, nil }

// The trusted host is reached wherever it is; another one, named or
// redirected to, only at a permitted address.
func TestFetchClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "build")
	}))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	byName := "http://localhost" + port // the same server under another name

	get := func(c *http.Client, u string) error {
		resp, err := c.Get(u)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	loopback := Allowed{Ranges: ipranges.Parse("127.0.0.0/8", "::1/128")}
	none := Allowed{}
	const index = "http://127.0.0.1:1/index.json"
	for _, tc := range []struct {
		name, trusted string
		allowed       Allowed
		url           string
		ok            bool
	}{
		{"mirror's own host", index, none, srv.URL + "/a.wasm", true},
		{"internal name", index, none, byName, false},
		{"internal address", "https://plugins.example.com/index.json", none, srv.URL, false},
		{"internal address behind a redirect", index, none, srv.URL + "/?to=" + url.QueryEscape(byName), false},
		{"redirect on the mirror", index, none, srv.URL + "/?to=" + url.QueryEscape(srv.URL+"/b"), true},
		{"allowed by the operator", "https://plugins.example.com/index.json", loopback, byName, true},
		{"file", index, none, "file:///etc/hostname", false},
		{"redirect to a file", index, none, srv.URL + "/?to=" + url.QueryEscape("file:///etc/hostname"), false},
	} {
		err := get(newFetchClient(tc.trusted, tc.allowed, 10*time.Second, noProxy), tc.url)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v, want ok=%v", tc.name, err, tc.ok)
		}
		if err != nil && strings.HasPrefix(tc.name, "internal") && !strings.Contains(err.Error(), AllowFlag+" 127.0.0.1") && !strings.Contains(err.Error(), AllowFlag+" ::1") {
			t.Errorf("%s: %v does not say how to allow it", tc.name, err)
		}
	}
}

// Behind a proxy the target is checked before the proxy is asked.
func TestFetchClient_Proxy(t *testing.T) {
	asked := ""
	proxy := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { asked = r.URL.Host }))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	c := newFetchClient("http://mirror.internal/index.json", Allowed{}, 10*time.Second, func(*http.Request) (*url.URL, error) { return pu, nil })
	for u, want := range map[string]string{
		"http://10.1.2.3/a":        "",
		"http://mirror.internal/a": "mirror.internal",
		"http://93.184.215.14/a":   "93.184.215.14",
	} {
		asked = ""
		resp, err := c.Get(u)
		if err == nil {
			_ = resp.Body.Close()
		}
		if asked != want {
			t.Errorf("%s: the proxy was asked for %q, want %q (%v)", u, asked, want, err)
		}
	}
}
