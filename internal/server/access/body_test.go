package access

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// endless is a JSON body without an end. It counts what is read and gives up after 64 MiB.
type endless struct{ read int }

func (e *endless) Read(p []byte) (int, error) {
	if e.read >= 64<<20 {
		return 0, http.ErrBodyReadAfterClose
	}
	n := len(p)
	for i := range p {
		p[i] = 'a'
	}
	if e.read == 0 {
		n = copy(p, `{"username":"`)
	}
	e.read += n
	return n, nil
}

// No route reads more of a body than it needs from a caller who has not
// signed in.
func TestBodiesWithoutSessionAreBounded(t *testing.T) {
	const most = 1<<20 + 64<<10 // the limit and one read more
	s := newAccessServer(t)
	for name := range parseRules(t, routeRules) {
		method, route, _ := strings.Cut(name, " ")
		if method == http.MethodGet || method == http.MethodDelete {
			continue
		}
		body := &endless{}
		r := httptest.NewRequestWithContext(t.Context(), method, pathOf(t, route, s.here.id, s.here.objects), body)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.engine.ServeHTTP(w, r)
		if body.read > most {
			t.Errorf("%s read %d MiB without a session and answered %d", name, body.read>>20, w.Code)
		}
	}
}
