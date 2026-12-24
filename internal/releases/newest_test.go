package releases

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewest(t *testing.T) {
	var list string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases" || r.UserAgent() != "platypus-server" {
			t.Errorf("%s from %q", r.URL, r.UserAgent())
		}
		_, _ = w.Write([]byte(list))
	}))
	defer srv.Close()
	defer func(old string) { APIURL = old }(APIURL)
	APIURL = srv.URL

	// By date the fix of an old version comes first.
	const all = `[{"tag_name":"v1.5.1"},{"tag_name":"v2.2.0","draft":true},{"tag_name":"v2.1.0-rc.10"},{"tag_name":"v2.1.0-rc.9"},{"tag_name":"nightly"},{"tag_name":"v2.0.1"},{"tag_name":"v2.0.0"}]`
	for _, c := range []struct{ list, running, want string }{
		{all, "v2.0.0", "v2.0.1"},
		{all, "v2.0.1", ""},
		{all, "v2.0.0-rc.3", "v2.1.0-rc.10"},
		{all, "v2.1.0-rc.10", ""},
		{`[{"tag_name":"v2.1.0"}]`, "v2.1.0-rc.10", "v2.1.0"},
		{`[]`, "v2.0.0", ""},
	} {
		list = c.list
		if got, err := Newest(t.Context(), srv.Client(), "o/r", c.running); err != nil || got != c.want {
			t.Errorf("%s hears of %q, %v; want %q", c.running, got, err, c.want)
		}
	}
	list = "<html>"
	if _, err := Newest(t.Context(), srv.Client(), "o/r", "v2.0.0"); err == nil {
		t.Error("a page that is no list is accepted")
	}
}
