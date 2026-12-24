package platypus

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func ok(body string) answer { return answer{Status: 200, Body: json.RawMessage(body)} }

func TestNew_Address(t *testing.T) {
	for address, good := range map[string]bool{
		"https://platypus.test": true, "https://platypus.test:9443/": true, "https://example.com/platypus": true,
		"http://localhost:1234": true, "http://127.0.0.1": true, "http://[::1]:80": true,
		"http://platypus.test": false, "http://127.0.0.1.example.com": false, "platypus.test": false,
		"https://": false, "https://user:secret@platypus.test": false, "https://platypus.test/?a=b": false, "ftp://localhost": false,
	} {
		if _, err := New(address, "pat_x"); (err == nil) != good {
			t.Errorf("New(%q): err = %v, want good = %v", address, err, good)
		}
	}
	if _, err := New("https://platypus.test", "", WithCA([]byte("no certificate"))); err == nil {
		t.Error("accepted a certificate authority without a certificate")
	}
}

func TestRequest(t *testing.T) {
	c, f := newFake(t, ok(`{}`), ok(`{}`), ok(`{}`), ok(`{}`), ok(`{}`))
	ctx := t.Context()
	_, _ = c.ListHosts(ctx, "a/b", &ListHostsQuery{Limit: 200, Tag: []string{"env=prod", "x"}, Desc: new(false)})
	_, _ = c.FSStat(ctx, "p", "agent", "/a b&c")
	_, _ = c.FSUploadPart(ctx, "p", "agent", "up", 5, "abc", "", strings.NewReader("bytes"))
	_, _ = c.UpdateProject(ctx, "p", &UpdateProjectRequest{AISummariesEnabled: new(false)})
	_, _ = c.UpdateRole(ctx, "ops", &UpdateRoleRequest{Permissions: []string{}})
	for i, want := range []struct{ line, kind, body string }{
		{"GET /api/v1/projects/a%2Fb/hosts?desc=false&limit=200&tag=env%3Dprod&tag=x", "", ""},
		{"GET /api/v1/projects/p/agents/agent/fs/stat?path=%2Fa+b%26c", "", ""},
		{"PUT /api/v1/projects/p/agents/agent/fs/uploads/up?chain=abc&offset=5", "application/octet-stream", "bytes"},
		{"PATCH /api/v1/projects/p", "application/json", `{"ai_summaries_enabled":false}`},
		{"PATCH /api/v1/admin/roles/ops", "application/json", `{"permissions":[]}`},
	} {
		r := f.requests[i]
		if line := r.Method + " " + r.URL.RequestURI(); line != want.line || r.Header.Get("Content-Type") != want.kind || f.bodies[i] != want.body {
			t.Errorf("sent %s %q %q\nwant %s %q %q", line, r.Header.Get("Content-Type"), f.bodies[i], want.line, want.kind, want.body)
		}
		if r.Header.Get("Authorization") != "Bearer pat_x" || r.Header.Get("User-Agent") != "platypus-go" {
			t.Errorf("headers = %v", r.Header)
		}
	}
}

// Which of the two answers it is depends on the status.
func TestSeveralAnswers(t *testing.T) {
	c, _ := newFake(t, answer{Status: 202, Body: json.RawMessage(`{"id": "t"}`)}, ok(`{"results": []}`), answer{Status: 203, Body: json.RawMessage(`{}`)})
	run := func() (*BulkExecAnswer, error) { return c.BulkExec(t.Context(), "p", &BulkExecRequest{}) }
	if a, err := run(); err != nil || a.BulkExecResponse != nil || a.BulkTaskView == nil || a.BulkTaskView.ID != "t" {
		t.Errorf("202: %+v, %v", a, err)
	}
	if a, err := run(); err != nil || a.BulkExecResponse == nil || a.BulkTaskView != nil {
		t.Errorf("200: %+v, %v", a, err)
	}
	if _, err := run(); !errors.Is(err, ErrNotPlatypus) {
		t.Errorf("203: %v", err)
	}
}

// A stream that cannot be read twice is not sent again, damaged.
func TestStreamIsSentOnce(t *testing.T) {
	c, f := newFake(t, answer{Status: 503, Body: json.RawMessage(`{"error": "x", "code": "unavailable"}`)})
	_, err := c.FSWrite(t.Context(), "p", "a", "/f", nil, io.MultiReader(strings.NewReader("abc")))
	if !IsCode(err, CodeUnavailable) || len(f.requests) != 1 {
		t.Errorf("%d calls, err = %v", len(f.requests), err)
	}
}

func TestPages(t *testing.T) {
	c, f := newFake(t, ok(`{"next_cursor": "c+1", "total": 1}`), ok(`{"total": 2}`), ok(`{"next_cursor": "x"}`), answer{Status: 404, Text: "gone"})
	list := func(cursor string) (*HostListResponse, error) {
		return c.ListHosts(t.Context(), "p", &ListHostsQuery{Limit: 1, Cursor: cursor})
	}
	n := 0
	for _, err := range Pages(list) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if q := f.requests[1].URL.RawQuery; n != 2 || q != "cursor=c%2B1&limit=1" {
		t.Errorf("%d pages, the second with %s", n, q)
	}
	var errs []error
	for _, err := range Pages(list) {
		errs = append(errs, err)
	}
	if len(errs) != 2 || errs[0] != nil || errs[1] == nil {
		t.Errorf("errors of the pages = %v, want one at the second and an end", errs)
	}
}

func TestWaitForTask(t *testing.T) {
	c, f := newFake(t, ok(`{"id": "t", "state": "running"}`), ok(`{"id": "t", "state": "finished"}`), ok(`{"id": "t", "state": "running"}`))
	if task, err := c.WaitForTask(t.Context(), "p", "t"); err != nil || task.State != "finished" || len(f.pauses) != 1 {
		t.Errorf("task = %+v, %v after the pauses %v", task, err, f.pauses)
	}
	c.wait = sleep
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.WaitForTask(ctx, "p", "t"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want canceled", err)
	}
}

// The token stays with the server it is for, and an unknown certificate is
// refused at the first try.
func TestRedirectAndCertificate(t *testing.T) {
	calls := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer other.Close()
	redirects := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer redirects.Close()
	c, err := New(redirects.URL, "pat_x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListProjects(t.Context()); err == nil || calls != 0 {
		t.Errorf("err = %v, and the other server had %d calls", err, calls)
	}

	secure := httptest.NewTLSServer(http.NotFoundHandler())
	defer secure.Close()
	if c, err = New(secure.URL, "pat_x"); err != nil {
		t.Fatal(err)
	}
	c.wait = func(context.Context, time.Duration) error {
		t.Error("repeated a call to an unknown server")
		return nil
	}
	if _, err := c.ListProjects(t.Context()); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("err = %v, want one about the certificate", err)
	}
}
