package access

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// hostile is text that means something to SQL, a path, HTML, a header or a
// search pattern.
var hostile = map[string]string{
	"text":   `x' OR '1'='1" %_!` + "/../../etc/passwd<script>alert(1)</script>\r\nX-Evil: 1",
	"number": "-99999999999999999999999",
	"long":   strings.Repeat("A", 20000),
}

// queryNames are parameters that end up in a query, a path or a page size.
var queryNames = []string{"q", "query", "user", "name", "path", "sort", "kind", "host", "host_id", "key", "tag", "state", "status", "source", "from", "since", "limit", "offset"}

var hostileBodies = []string{"", "null", "[]", `"x"`, "{", `{"a":` + strings.Repeat("[", 10000), `{"name":1,"agent_ids":"x"}`, `{"name":null,"agent_ids":null,"host_ids":[null]}`}

var routeParam = regexp.MustCompile(`[:*][a-z_]+`)

// Whatever is in the address or the body of a request, no route fails with
// an internal error, and every answer keeps the headers that protect a
// browser and shows no text of the request as a page.
func TestRoutesWithHostileInput(t *testing.T) {
	s := newAccessServer(t)
	token := s.sessionOf(t, s.root.ID)
	for _, name := range routeOrder(parseRules(t, routeRules)) {
		method, route, _ := strings.Cut(name, " ")
		if strings.HasSuffix(route, "/auth/logout") || name == "DELETE /api/v1/projects/:pid" {
			continue // the rest needs what they end
		}
		send := func(what, path, body string) {
			t.Helper()
			w := s.do(method, path, token, body)
			h, answer := w.Header(), w.Body.String()
			if w.Code == http.StatusInternalServerError {
				t.Errorf("%s with %s: %d %s", name, what, w.Code, answer)
			}
			if h.Get("Content-Security-Policy") == "" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" {
				t.Errorf("%s with %s: headers %v", name, what, h)
			}
			if h.Get("Set-Cookie") != "" || h.Get("X-Evil") != "" {
				t.Errorf("%s with %s sets %v", name, what, h)
			}
			if strings.Contains(h.Get("Content-Type"), "html") && strings.Contains(answer, "<script>alert") {
				t.Errorf("%s with %s shows it as HTML", name, what)
			}
		}
		good := pathOf(t, route, s.here.id, s.here.objects)
		for what, v := range hostile {
			send(what+" in the path", routeParam.ReplaceAllStringFunc(route, func(p string) string {
				if p == ":pid" {
					return s.here.id
				}
				return url.PathEscape(v)
			}), "{}")
			if method != http.MethodGet {
				continue
			}
			for _, q := range queryNames {
				send(what+" as "+q, good+"?"+q+"="+url.QueryEscape(v), "")
			}
		}
		if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
			for _, body := range hostileBodies {
				send("the body "+body[:min(len(body), 20)], good, body)
			}
		}
	}
}
