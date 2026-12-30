package access

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
)

// Anybody can cause these. An address gets one record of each kind for a while,
// and no text in it or in the log of the server is as long as they like.
func TestRefusalsWithoutAnAccountLeaveLittle(t *testing.T) {
	s := newAccessServer(t)
	knowServerKey(t)
	long := strings.Repeat("é", 4000)
	var logged lockedBuffer
	log.SetHandler(slog.NewJSONHandler(&logged, nil))
	t.Cleanup(func() { must(t, log.Init(log.FileConfig{})) })
	for range 8 { // 5 passwords are checked
		s.do(http.MethodPost, "/api/v1/auth/login", "", `{"username":"`+long+`","password":"wrong"}`)
		s.do(http.MethodPost, "/api/v1/auth/cli-codes/exchange", "", `{"code":"wrong"}`)
		s.do(http.MethodPost, "/api/v1/auth/bootstrap", "", `{"secret":"wrong","username":"`+long+`","password":"long enough now"}`)
		for _, path := range []string{"/api/v1/install/" + long, "/api/v1/install/dl_" + long + ".AAAA", "/v1/manifest/" + long, "/api/v1/agent/link"} {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.Header.Set("User-Agent", long)
			r.Header.Set("Connection", long)
			s.engine.ServeHTTP(httptest.NewRecorder(), r)
		}
	}
	activity.GetRecorder().Close() // writes what is waiting

	got := map[string]int{}
	rows, err := s.db.QueryContext(t.Context(), `
		SELECT action, COALESCE(meta, '') FROM activities WHERE outcome = 'denied'
		UNION ALL SELECT outcome, download_id || COALESCE(client_ua, '') FROM install_download_events`)
	must(t, err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, text string
		must(t, rows.Scan(&kind, &text))
		got[kind]++
		if len(text) > 2048 {
			t.Errorf("%s has %d bytes", kind, len(text))
		}
	}
	must(t, rows.Err())
	for kind, want := range map[string]int{"user.login_failed": 5, "user.login_blocked": 1, "user.bootstrap": 1, "pat.issue": 6, "malformed": 1, "unknown_id": 1} {
		if got[kind] != want {
			t.Errorf("%d records of %s, want %d", got[kind], kind, want)
		}
	}
	for line := range strings.Lines(logged.String()) {
		if len(line) > 2048 {
			t.Errorf("a line of %d bytes: %.200s", len(line), line)
		}
	}
	for _, want := range []string{"link.handshake_failed", "distributor: fetch"} {
		if !strings.Contains(logged.String(), want) {
			t.Errorf("no %s in the log", want)
		}
	}
}

// knowServerKey lets the server make install commands and join keys.
func knowServerKey(t *testing.T) {
	t.Helper()
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	core.SetInstallTrust(core.InstallTrust{ServerKey: func(context.Context) (string, error) { return key, nil }})
	t.Cleanup(func() { core.SetInstallTrust(core.InstallTrust{}) })
}
