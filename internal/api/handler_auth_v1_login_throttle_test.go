package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// M1 part 1 — rate limit. After loginRateMaxFailures wrong password
// attempts in 60s, the next attempt from the same (ip, username)
// must return 429, regardless of whether that next attempt would
// have been correct. The bcrypt path is skipped before that, so
// flooders can't drive load even when every response is a denial.
func TestLogin_RateLimitedAfterFailures(t *testing.T) {
	r, _ := authTestSetup(t)
	jsonReq(t, r, "POST", "/api/v1/auth/bootstrap", map[string]string{
		"secret": bootstrapSecret, "username": "alice", "password": "hunter2",
	})

	for i := 0; i < loginRateMaxFailures; i++ {
		w := jsonReq(t, r, "POST", "/api/v1/auth/login", map[string]string{
			"username": "alice", "password": "wrong",
		})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status=%d; want 401", i+1, w.Code)
		}
	}
	w := jsonReq(t, r, "POST", "/api/v1/auth/login", map[string]string{
		"username": "alice", "password": "hunter2", // even the right password
	})
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("over-budget attempt with correct password: status=%d body=%s; want 429",
			w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "too many login attempts") {
		t.Errorf("429 body should hint at the throttle: %s", w.Body.String())
	}
	if s, err := strconv.Atoi(w.Header().Get("Retry-After")); err != nil || s < 1 || s > 60 {
		t.Errorf("Retry-After = %q, want the seconds until a failure leaves the window", w.Header().Get("Retry-After"))
	}
}

// M1 part 1 (cont.) — different usernames on the same IP have their
// own budgets. A user mistyping their own password shouldn't be
// locked out by an unrelated brute-force burst on a different
// account from the same NAT'd source.
func TestLogin_RateLimitIsolatesUsernames(t *testing.T) {
	r, _ := authTestSetup(t)
	jsonReq(t, r, "POST", "/api/v1/auth/bootstrap", map[string]string{
		"secret": bootstrapSecret, "username": "alice", "password": "hunter2",
	})

	for i := 0; i < loginRateMaxFailures; i++ {
		_ = jsonReq(t, r, "POST", "/api/v1/auth/login", map[string]string{
			"username": "bob", "password": "wrong",
		})
	}
	// alice still has her full budget.
	w := jsonReq(t, r, "POST", "/api/v1/auth/login", map[string]string{
		"username": "alice", "password": "hunter2",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("alice locked out by bob's failures: status=%d body=%s",
			w.Code, w.Body.String())
	}
}

// Rotating the client address does not escape the throttle: the
// per-username backoff refuses further guesses for the account however
// many addresses they come from.
func TestLogin_RotatingAddressesStillThrottled(t *testing.T) {
	r, _ := authTestSetup(t)
	jsonReq(t, r, "POST", "/api/v1/auth/bootstrap", map[string]string{
		"secret": bootstrapSecret, "username": "alice", "password": "hunter2",
	})
	codes := map[int]int{}
	for i := 0; i < 50; i++ {
		body := strings.NewReader(`{"username":"alice","password":"wrong"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body)
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = fmt.Sprintf("198.51.%d.%d:4000", i/250, i%250)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		codes[w.Code]++
	}
	if codes[http.StatusUnauthorized] > userFreeFailures+1 {
		t.Errorf("%d guesses were checked from rotating addresses, want at most %d", codes[http.StatusUnauthorized], userFreeFailures+1)
	}
	if codes[http.StatusTooManyRequests] == 0 {
		t.Errorf("throttle never engaged: %v", codes)
	}
}
