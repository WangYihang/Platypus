package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A peer that answers stays, however quiet it is. One that does not, as its
// computer sleeps, is dropped after a time, unless the server itself
// was too busy to listen.
func TestKeepSocketAlive(t *testing.T) {
	const every, gone = 50 * time.Millisecond, 250 * time.Millisecond
	for name, tc := range map[string]struct{ answers, busy, dropped bool }{
		"answers":          {answers: true},
		"silent":           {dropped: true},
		"nobody listening": {busy: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ended := make(chan time.Duration, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ws, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				var reading atomic.Bool
				reading.Store(!tc.busy)
				start := time.Now()
				go keepSocketAlive(t.Context(), ws, every, gone, &reading)
				_, _, _ = ws.Read(context.Background())
				ended <- time.Since(start)
			}))
			defer srv.Close()
			c, _, err := websocket.Dial(t.Context(), srv.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.CloseNow() }()
			if tc.answers {
				c.CloseRead(t.Context())
			}
			if tc.dropped {
				if after := <-ended; after < gone {
					t.Errorf("dropped after %s, want at least %s", after, gone)
				}
				return
			}
			select {
			case after := <-ended:
				t.Errorf("dropped after %s", after)
			case <-time.After(3 * gone):
			}
		})
	}
}

// The first ping comes at once, the browser answers it, and the shell stays.
func TestTerminalV2_Pings(t *testing.T) {
	l := newTerminalOnLink(t, "agent-term-ping", 10*time.Millisecond)
	l.ws.CloseRead(l.ctx)
	for l.env.pings.Load() == 0 {
		select {
		case <-l.cut:
			t.Fatal("the shell ended")
		case <-l.ctx.Done():
			t.Fatal("no ping")
		case <-time.After(5 * time.Millisecond):
		}
	}
}
