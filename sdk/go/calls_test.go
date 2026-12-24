package platypus

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// callCase is one of sdk/calls.json, which every client has to pass.
type callCase struct {
	Name     string           `json:"name"`
	Call     string           `json:"call"`
	Args     callArgs         `json:"args"`
	Projects []map[string]any `json:"projects"` // without them, only prod
	Answers  []callAnswer     `json:"answers"`
	Requests []callRequest    `json:"requests"` // without those for the projects
	Result   any              `json:"result"`   // the fields that count
	Error    string           `json:"error"`    // a code of the API, or see errorKind
	ErrorHas []string         `json:"error_has"`
}

type callAnswer struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
	Text    string            `json:"text"`
	Broken  bool              `json:"broken"` // no answer
	Cut     bool              `json:"cut"`    // it breaks after the text
}

type callRequest struct {
	Do      string            `json:"do"`
	Headers map[string]string `json:"headers"` // of those in sentHeaders
	Body    any               `json:"body"`    // text for the bytes of a file
}

var sentHeaders = []string{"Range", "X-Transfer-Id"}

// callServer gives the answers of a case one after the other.
type callServer struct {
	t        *testing.T
	projects []byte
	answers  []callAnswer
	requests []callRequest
}

func (s *callServer) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/api/v1/projects" {
		return s.response(callAnswer{Status: 200, Body: s.projects}), nil
	}
	got := callRequest{Do: r.Method + " " + sorted(s.t, r.URL.RequestURI())}
	for _, name := range sentHeaders {
		if value := r.Header.Get(name); value != "" {
			if got.Headers == nil {
				got.Headers = map[string]string{}
			}
			got.Headers[name] = value
		}
	}
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Type") != "application/json" {
			got.Body = string(raw)
		} else if err := json.Unmarshal(raw, &got.Body); err != nil {
			s.t.Error(err)
		}
	}
	s.requests = append(s.requests, got)
	if len(s.answers) == 0 {
		return nil, errors.New("the case has no answer for " + got.Do)
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	if a.Broken {
		return nil, io.ErrUnexpectedEOF
	}
	return s.response(a), nil
}

func (s *callServer) response(a callAnswer) *http.Response {
	var body io.Reader = strings.NewReader(string(a.Body) + a.Text)
	if a.Cut {
		body = io.MultiReader(body, brokenReader{})
	}
	header := http.Header{}
	for name, value := range a.Headers {
		header.Set(name, value)
	}
	return &http.Response{StatusCode: a.Status, Header: header, Body: io.NopCloser(body)}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// sorted has the questions of a request in one order.
func sorted(t *testing.T, uri string) string {
	t.Helper()
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	u.RawQuery = u.Query().Encode()
	return u.String()
}

func TestCalls(t *testing.T) {
	raw, err := os.ReadFile("../calls.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []callCase
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { runCase(t, tc) }) // the pauses take no time
		})
	}
}

func runCase(t *testing.T, tc callCase) {
	if tc.Projects == nil {
		tc.Projects = []map[string]any{{"id": "p1", "name": "prod", "slug": "prod"}}
	}
	projects, err := json.Marshal(map[string]any{"projects": tc.Projects})
	if err != nil {
		t.Fatal(err)
	}
	s := &callServer{t: t, projects: projects, answers: tc.Answers}
	project := "p1"
	if tc.Args.Project != nil {
		project = *tc.Args.Project
	}
	c, err := New(WithServer("https://platypus.test", "pat_x"), WithProject(project), WithAPI(api.WithTransport(s)))
	if err != nil {
		t.Fatal(err)
	}
	do, ok := calls[tc.Call]
	if !ok {
		t.Fatalf("no call %q", tc.Call)
	}
	result, err := do(t, c, tc.Args)
	if got := errorKind(err); got != tc.Error {
		t.Errorf("err = %v (%s), want %q", err, got, tc.Error)
	}
	for _, text := range tc.ErrorHas {
		if err == nil || !strings.Contains(err.Error(), text) {
			t.Errorf("err = %v, want one with %q", err, text)
		}
	}
	if !covers(plain(t, result), tc.Result) {
		t.Errorf("result = %v\nwant %v", plain(t, result), tc.Result)
	}
	for i := range tc.Requests {
		method, uri, _ := strings.Cut(tc.Requests[i].Do, " ")
		tc.Requests[i].Do = method + " " + sorted(t, uri)
	}
	if len(s.requests)+len(tc.Requests) > 0 && !reflect.DeepEqual(s.requests, tc.Requests) {
		t.Errorf("sent %v\nwant %v", s.requests, tc.Requests)
	}
	if len(s.answers) > 0 {
		t.Errorf("%d answers were not asked for", len(s.answers))
	}
}

func errorKind(err error) string {
	e, answered := errors.AsType[*Error](err)
	switch {
	case err == nil:
		return ""
	case answered:
		return string(e.Code)
	case errors.Is(err, fs.ErrExist):
		return "exists"
	}
	for kind, is := range map[string]error{"not_found": ErrNotFound, "ambiguous": ErrAmbiguous, "filter": ErrFilter, "not_run": ErrNotRun} {
		if errors.Is(err, is) {
			return kind
		}
	}
	return "other"
}

// plain is v as JSON has it.
func plain(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// covers: got has everything that want has.
func covers(got, want any) bool {
	switch want := want.(type) {
	case nil:
		return true
	case map[string]any:
		got, ok := got.(map[string]any)
		for name, v := range want {
			ok = ok && covers(got[name], v)
		}
		return ok && (len(want) > 0 || len(got) == 0)
	case []any:
		got, ok := got.([]any)
		ok = ok && len(got) == len(want)
		for i := 0; ok && i < len(want); i++ {
			ok = covers(got[i], want[i])
		}
		return ok
	}
	return reflect.DeepEqual(got, want)
}

// localFile is a file of the test, with content unless that is nil.
func localFile(t *testing.T, content *string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "local")
	if content != nil {
		if err := os.WriteFile(name, []byte(*content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return name
}
