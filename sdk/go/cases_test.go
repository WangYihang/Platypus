package platypus

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// answer is one of a server, or of what is in front of it.
type answer struct {
	Status     int             `json:"status"`
	Body       json.RawMessage `json:"body"`
	Text       string          `json:"text"`
	RetryAfter string          `json:"retry_after"`
	Broken     bool            `json:"broken"`
}

// fake gives one answer after the other, and keeps the requests, their bodies
// and the pauses.
type fake struct {
	t        *testing.T
	answers  []answer
	requests []*http.Request
	bodies   []string
	pauses   []int
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.requests = append(f.requests, r)
	body := ""
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
	}
	f.bodies = append(f.bodies, body)
	if len(f.answers) == 0 {
		f.t.Fatalf("call %d has no answer: %s %s", len(f.requests), r.Method, r.URL)
	}
	a := f.answers[0]
	f.answers = f.answers[1:]
	if a.Broken {
		return nil, io.ErrUnexpectedEOF
	}
	res := &http.Response{StatusCode: a.Status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(a.Text + string(a.Body))), Request: r}
	if a.RetryAfter != "" {
		res.Header.Set("Retry-After", a.RetryAfter)
	}
	return res, nil
}

func newFake(t *testing.T, answers ...answer) (*Client, *fake) {
	t.Helper()
	f := &fake{t: t, answers: answers}
	c, err := New("https://platypus.test/", "pat_x", WithTransport(f))
	if err != nil {
		t.Fatal(err)
	}
	c.wait = func(_ context.Context, d time.Duration) error {
		f.pauses = append(f.pauses, int(d/time.Second))
		return nil
	}
	return c, f
}

type wantError struct {
	Status      int    `json:"status"`
	Code        Code   `json:"code"`
	Permission  string `json:"permission"`
	RetryAfter  int    `json:"retry_after"`
	Connection  bool   `json:"connection"`
	NotPlatypus bool   `json:"not_platypus"`
}

// TestCases runs sdk/cases.json, which every client has to pass.
func TestCases(t *testing.T) {
	raw, err := os.ReadFile("../cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string     `json:"name"`
		Call    string     `json:"call"`
		Answers []answer   `json:"answers"`
		Calls   int        `json:"calls"`
		Pauses  []int      `json:"pauses"`
		Error   *wantError `json:"error"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			c, f := newFake(t, tc.Answers...)
			var err error
			switch tc.Call {
			case "read":
				_, err = c.ListHosts(t.Context(), "p", nil)
			case "change":
				_, err = c.BulkExec(t.Context(), "p", &BulkExecRequest{AgentIDs: []string{"a"}, Command: "id", Async: new(true)})
			default:
				t.Fatalf("no call %q", tc.Call)
			}
			if len(f.requests) != tc.Calls || !slices.Equal(f.pauses, tc.Pauses) {
				t.Errorf("%d calls with the pauses %v, want %d with %v", len(f.requests), f.pauses, tc.Calls, tc.Pauses)
			}
			for _, body := range f.bodies {
				if body != f.bodies[0] {
					t.Errorf("a repetition sent %q, not %q", body, f.bodies[0])
				}
			}
			checkError(t, err, tc.Error)
		})
	}
}

func checkError(t *testing.T, err error, want *wantError) {
	t.Helper()
	var e *Error
	switch {
	case want == nil:
		if err != nil {
			t.Errorf("err = %v", err)
		}
	case want.Connection:
		if err == nil || errors.As(err, &e) || errors.Is(err, ErrNotPlatypus) {
			t.Errorf("err = %v, want one of the connection", err)
		}
	case want.NotPlatypus:
		if !errors.Is(err, ErrNotPlatypus) {
			t.Errorf("err = %v, want ErrNotPlatypus", err)
		}
	case !errors.As(err, &e):
		t.Errorf("err = %v, want an *Error", err)
	default:
		got := wantError{Status: e.Status, Code: e.Code, Permission: e.Permission, RetryAfter: int(e.RetryAfter / time.Second)}
		if got != *want {
			t.Errorf("err = %+v, want %+v", got, *want)
		}
		if want.Code != "" && !IsCode(err, want.Code) {
			t.Errorf("IsCode(%v, %s) = false", err, want.Code)
		}
	}
}
