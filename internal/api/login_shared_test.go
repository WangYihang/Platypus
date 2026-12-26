package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

var sharedThrottleSecret = []byte("0123456789abcdef0123456789abcdef")

// twoReplicaDBs opens one database twice, as two replicas do.
func twoReplicaDBs(t *testing.T) (a, b *storage.DB) {
	t.Helper()
	open := storage.Open
	where := filepath.Join(t.TempDir(), "shared.db")
	if pgtest.Enabled() {
		open, where = storage.OpenURL, pgtest.NewDatabase(t, "")
	}
	var dbs [2]*storage.DB
	for i := range dbs {
		db, err := open(where)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		dbs[i] = db
	}
	return dbs[0], dbs[1]
}

// replicaThrottle is one replica's throttle on db, on the given clock.
func replicaThrottle(db *storage.DB, secret []byte, now func() time.Time) *loginThrottle {
	return boundedThrottle(db, secret, now, sharedLoginMaxRows)
}

func boundedThrottle(db *storage.DB, secret []byte, now func() time.Time, maxRows int) *loginThrottle {
	rules := sharedLoginRules()
	rules.MaxRows = maxRows
	lt := newLoginThrottle()
	lt.now = now
	lt.shared = authn.NewSharedLogins(db, secret, "login", rules)
	return lt
}

// twoThrottles are the throttles of two replicas, on one clock.
func twoThrottles(t *testing.T) (a, b *loginThrottle, now *time.Time) {
	t.Helper()
	dbA, dbB := twoReplicaDBs(t)
	clock := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	read := func() time.Time { return clock }
	return replicaThrottle(dbA, sharedThrottleSecret, read), replicaThrottle(dbB, sharedThrottleSecret, read), &clock
}

// waitFor is how long lt refuses an attempt for, 0 if it does not.
func waitFor(lt *loginThrottle, ip, username string) time.Duration {
	wait, ok := lt.reserve(ip, username)
	if ok {
		lt.settle(ip, username, operations.LoginUnchecked)
	}
	return wait
}

func TestSharedLoginThrottle_WindowOverReplicas(t *testing.T) {
	a, b, now := twoThrottles(t)
	both := []*loginThrottle{a, b}
	for i := range loginRateMaxFailures {
		r := both[i%2]
		if !r.Allow("1.2.3.4", "alice") {
			t.Fatalf("attempt %d refused within the budget", i+1)
		}
		r.Record("1.2.3.4", "alice", false)
		*now = now.Add(time.Second)
	}
	for i, r := range both {
		if r.Allow("1.2.3.4", "alice") {
			t.Errorf("replica %d allows more than the budget of both", i)
		}
		if got, want := waitFor(r, "1.2.3.4", "alice"), loginRateWindow-loginRateMaxFailures*time.Second; got != want {
			t.Errorf("replica %d: RetryAfter = %s, want %s", i, got, want)
		}
		if !r.Allow("1.2.3.5", "alice") || !r.Allow("1.2.3.4", "bob") {
			t.Errorf("replica %d refuses another address or user name", i)
		}
	}
	*now = now.Add(loginRateWindow - loginRateMaxFailures*time.Second)
	if !b.Allow("1.2.3.4", "alice") {
		t.Error("still refused after the window")
	}
}

func TestSharedLoginThrottle_BackoffOverReplicas(t *testing.T) {
	a, b, now := twoThrottles(t)
	both := []*loginThrottle{a, b}
	for i := range userFreeFailures + 1 {
		ip := fmt.Sprintf("10.0.0.%d", i)
		if !both[i%2].Allow(ip, "alice") {
			t.Fatalf("attempt %d refused before the free failures were used", i+1)
		}
		both[i%2].Record(ip, "alice", false)
	}
	for i, r := range both {
		if r.Allow("10.9.9.9", "alice") || waitFor(r, "10.9.9.9", "alice") != userBaseLock {
			t.Errorf("replica %d does not hold the lock", i)
		}
	}
	*now = now.Add(userBaseLock)
	b.Record("10.9.9.9", "alice", false)
	if got := waitFor(a, "10.9.9.8", "alice"); got != 2*userBaseLock {
		t.Errorf("second lock = %s, want %s", got, 2*userBaseLock)
	}
	// The lock ends, the streak only after a day.
	*now = now.Add(userForgetAfter)
	a.Record("10.9.9.7", "alice", false)
	if !b.Allow("10.9.9.6", "alice") {
		t.Error("an old streak carried over into a new one")
	}
}

func TestSharedLoginThrottle_SuccessClearsBoth(t *testing.T) {
	a, b, now := twoThrottles(t)
	for i := range userFreeFailures {
		a.Record(fmt.Sprintf("10.0.0.%d", i/loginRateMaxFailures), "alice", false)
	}
	if b.Allow("10.0.0.0", "alice") {
		t.Fatal("not throttled")
	}
	b.Record("10.0.0.0", "alice", true)
	if !a.Allow("10.0.0.0", "alice") {
		t.Error("the window of the address outlived a success on the other replica")
	}
	*now = now.Add(time.Second)
	a.Record("10.0.0.9", "alice", false)
	if !b.Allow("10.0.0.8", "alice") {
		t.Error("the streak outlived a success")
	}
}

// Failures on both replicas at the same moment all count.
func TestSharedLoginThrottle_ConcurrentFailures(t *testing.T) {
	a, b, _ := twoThrottles(t)
	var wg sync.WaitGroup
	for i := range userFreeFailures {
		wg.Go(func() { []*loginThrottle{a, b}[i%2].Record(fmt.Sprintf("10.0.0.%d", i), "alice", false) })
	}
	wg.Wait()
	if !b.Allow("10.9.9.9", "alice") {
		t.Fatal("locked within the free failures")
	}
	a.Record("10.9.9.9", "alice", false)
	if got := waitFor(b, "10.9.9.8", "alice"); got != userBaseLock {
		t.Errorf("lock = %s, want %s: a failure was lost", got, userBaseLock)
	}
}

// Without the database a replica applies the limits to its own count.
func TestSharedLoginThrottle_DatabaseGone(t *testing.T) {
	db, _ := twoReplicaDBs(t)
	s := replicaThrottle(db, sharedThrottleSecret, time.Now)
	s.Record("1.2.3.4", "alice", false)
	_ = db.Close()
	for i := range loginRateMaxFailures - 1 {
		if !s.Allow("1.2.3.4", "alice") {
			t.Fatalf("attempt %d refused within the budget", i+2)
		}
		s.Record("1.2.3.4", "alice", false)
	}
	if s.Allow("1.2.3.4", "alice") || waitFor(s, "1.2.3.4", "alice") <= 0 {
		t.Error("no limit without the database")
	}
}

// A failure that could not be stored still counts on this replica when
// the database answers again.
func TestSharedLoginThrottle_MissedFailureCounts(t *testing.T) {
	dbA, dbB := twoReplicaDBs(t)
	a, b := replicaThrottle(dbA, sharedThrottleSecret, time.Now), replicaThrottle(dbB, sharedThrottleSecret, time.Now)
	rename := func(from, to string) {
		t.Helper()
		if _, err := dbA.ExecContext(t.Context(), "ALTER TABLE "+from+" RENAME TO "+to); err != nil {
			t.Fatal(err)
		}
	}
	rename("login_throttle", "login_throttle_away")
	for range loginRateMaxFailures {
		a.Record("1.2.3.4", "alice", false)
	}
	rename("login_throttle_away", "login_throttle")
	if a.Allow("1.2.3.4", "alice") || waitFor(a, "1.2.3.4", "alice") <= 0 {
		t.Error("failures that were not stored do not count")
	}
	if !b.Allow("1.2.3.4", "alice") {
		t.Error("the other replica cannot know them")
	}
}

// Made-up user names stop filling the table at its bound: rows that exist
// go on, new names count on the replica alone, and there is room again
// once rows are gone.
func TestSharedLoginThrottle_TableBounded(t *testing.T) {
	dbA, dbB := twoReplicaDBs(t)
	now := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	read := func() time.Time { return now }
	const maxRows = 21 // three for each of seven names
	a := boundedThrottle(dbA, sharedThrottleSecret, read, maxRows)
	b := boundedThrottle(dbB, sharedThrottleSecret, read, maxRows)
	rows := func() int {
		t.Helper()
		n, err := dbA.LoginThrottle().Count(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	a.Record("1.2.3.4", "alice", false)
	for i := range 3 * maxRows {
		a.Record(fmt.Sprintf("10.0.0.%d", i), fmt.Sprintf("made-up-%d", i), false)
	}
	if n := rows(); n != maxRows {
		t.Fatalf("%d rows, want %d", n, maxRows)
	}
	for range loginRateMaxFailures - 1 {
		a.Record("1.2.3.4", "alice", false)
	}
	if b.Allow("1.2.3.4", "alice") {
		t.Error("a row that exists no longer counts for all replicas")
	}
	for range loginRateMaxFailures {
		a.Record("1.2.3.4", "carol", false)
	}
	if a.Allow("1.2.3.4", "carol") {
		t.Error("a name without a row is not limited on its replica")
	}
	if n := rows(); n != maxRows {
		t.Errorf("%d rows, want %d", n, maxRows)
	}

	now = now.Add(userForgetAfter)
	if err := dbA.LoginThrottle().DeleteExpired(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	for range loginRateMaxFailures {
		a.Record("1.2.3.4", "carol", false)
	}
	if b.Allow("1.2.3.4", "carol") {
		t.Error("new names are still not shared after the table emptied")
	}
}

// The ids of the rows are the same on replicas with the same secret and
// tell neither name nor address: they depend on the secret.
func TestSharedLoginThrottle_StoresNoNames(t *testing.T) {
	db, _ := twoReplicaDBs(t)
	for _, secret := range []string{strings.Repeat("a", 32), strings.Repeat("a", 32), strings.Repeat("b", 32)} {
		replicaThrottle(db, []byte(secret), time.Now).Record("1.2.3.4", "correct-horse", false)
	}
	rows, err := db.QueryContext(t.Context(), `SELECT id FROM login_throttle`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		if n++; len(id) != 64 || strings.Contains(id, "correct-horse") || strings.Contains(id, "1.2.3.4") {
			t.Errorf("id = %q", id)
		}
	}
	if err := rows.Err(); err != nil || n != 6 {
		t.Errorf("%d rows (%v), want 3 for each of the two secrets", n, err)
	}
}

// One address has a limit over all names and replicas; a name that
// signed in from there before, on whichever replica, is exempt.
func TestSharedLoginThrottle_AddressLimit(t *testing.T) {
	a, b, now := twoThrottles(t)
	both := []*loginThrottle{a, b}
	a.Record("192.0.2.1", "alice", true)
	for i := range addrMaxFailures {
		if name := fmt.Sprintf("u%d", i); both[i%2].Allow("192.0.2.1", name) {
			both[i%2].Record("192.0.2.1", name, false)
		} else {
			t.Fatalf("attempt %d refused within the limit", i+1)
		}
	}
	for i, r := range both {
		if got := waitFor(r, "192.0.2.1", "new"); got != loginRateWindow {
			t.Errorf("replica %d: wait = %s, want %s", i, got, loginRateWindow)
		}
		if !r.Allow("192.0.2.1", "alice") {
			t.Errorf("replica %d refuses a name known at the address", i)
		}
		if !r.Allow("192.0.2.2", "new") {
			t.Errorf("replica %d refuses another address", i)
		}
	}
	*now = now.Add(loginRateWindow)
	if !b.Allow("192.0.2.1", "new") {
		t.Error("still refused after the window")
	}
}

// Attempts at the same moment on one replica never get past the limit,
// also when they end while others read the counts.
func TestSharedLoginThrottle_ParallelAttempts(t *testing.T) {
	a, b, _ := twoThrottles(t)
	var checked atomic.Int64
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			if _, ok := a.reserve("1.2.3.4", "alice"); ok {
				checked.Add(1)
				a.settle("1.2.3.4", "alice", operations.LoginFailed)
			}
		})
	}
	wg.Wait()
	if n := checked.Load(); n < 1 || n > loginRateMaxFailures {
		t.Errorf("%d attempts were checked, want at most %d", n, loginRateMaxFailures)
	}
	if len(a.pending)+len(a.pendingAddrs)+len(a.pendingUsers) != 0 {
		t.Error("ended attempts are still counted as under way")
	}
	for range loginRateMaxFailures - int(checked.Load()) {
		b.Record("1.2.3.4", "alice", false)
	}
	if b.Allow("1.2.3.4", "alice") {
		t.Error("the other replica does not count them")
	}
}

// Wrong current passwords are shared too, apart from failed sign-ins.
func TestShareLoginThrottle_BothThrottles(t *testing.T) {
	dbA, dbB := twoReplicaDBs(t)
	share := func(db *storage.DB) (login, password *loginThrottle) {
		h := NewAuthHandler(db, nil, bootstrapSecret).ShareLoginThrottle(db, sharedThrottleSecret)
		return h.deps.LoginThrottle.(*loginThrottle), h.deps.PasswordThrottle.(*loginThrottle)
	}
	_, a := share(dbA)
	login, b := share(dbB)
	for range loginRateMaxFailures {
		a.Record("1.2.3.4", "session", false)
	}
	if b.Allow("1.2.3.4", "session") {
		t.Error("wrong current passwords are not shared")
	}
	if !login.Allow("1.2.3.4", "session") {
		t.Error("they count as failed sign-ins")
	}
	if login.gate != b.gate {
		t.Error("the two throttles do not share the password gate")
	}
}

// Over HTTP: failures on one replica refuse the sign-in on the other.
func TestLogin_ThrottleSharedByReplicas(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dbA, dbB := twoReplicaDBs(t)
	engine := func(db *storage.DB) *gin.Engine {
		h := NewAuthHandler(db, nil, bootstrapSecret).ShareLoginThrottle(db, sharedThrottleSecret)
		r := gin.New()
		r.POST("/api/v1/auth/bootstrap", h.Bootstrap)
		r.POST("/api/v1/auth/login", h.Login)
		return r
	}
	a, b := engine(dbA), engine(dbB)
	jsonReq(t, a, "POST", "/api/v1/auth/bootstrap", map[string]string{
		"secret": bootstrapSecret, "username": "alice", "password": "correct-horse",
	})
	login := func(r *gin.Engine, password string) int {
		w := jsonReq(t, r, "POST", "/api/v1/auth/login", map[string]string{"username": "alice", "password": password})
		if w.Code == http.StatusTooManyRequests && w.Header().Get("Retry-After") == "" {
			t.Error("429 without Retry-After")
		}
		return w.Code
	}
	if got := login(b, "correct-horse"); got != http.StatusOK {
		t.Fatalf("sign-in = %d, want 200", got)
	}
	for i := range loginRateMaxFailures {
		if got := login([]*gin.Engine{a, b}[i%2], "wrong"); got != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d, want 401", i+1, got)
		}
	}
	for _, r := range []*gin.Engine{a, b} {
		if got := login(r, "correct-horse"); got != http.StatusTooManyRequests {
			t.Errorf("sign-in over the budget = %d, want 429", got)
		}
	}
}

// A failure after a success counts, also when the success is stored behind it.
func TestSharedLoginThrottle_FailureAfterSuccess(t *testing.T) {
	a, b, now := twoThrottles(t)
	for range userFreeFailures {
		a.Record("1.2.3.4", "alice", false)
	}
	success := *now
	*now = now.Add(time.Second)
	b.Record("5.6.7.8", "alice", false)
	a.Succeeded("1.2.3.4", "alice", success)
	if c, err := a.shared.Counts(authn.LoginKey{IP: "5.6.7.8", Block: "5.6.7.8", Username: "alice"}, *now); err != nil || c.Failures != userFreeFailures+1 || len(c.Pair) != 1 {
		t.Errorf("forgotten: %+v, %v", c, err)
	}
	a.Succeeded("1.2.3.4", "alice", *now)
	if c, err := a.shared.Counts(authn.LoginKey{IP: "1.2.3.4", Block: "1.2.3.4", Username: "alice"}, *now); err != nil || c.Failures != 0 || len(c.Pair) != 0 || !c.Known {
		t.Errorf("not forgotten: %+v, %v", c, err)
	}
}

// A sign-in needs the write lock for its session only: when another server takes
// the lock right behind that, it answers, and stores the rest later.
func TestLogin_AnswersWhileAnotherServerWrites(t *testing.T) {
	if !pgtest.Enabled() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	gin.SetMode(gin.TestMode)
	db, other := twoReplicaDBs(t)
	h := NewAuthHandler(db, nil, bootstrapSecret).ShareLoginThrottle(db, sharedThrottleSecret)
	r := gin.New()
	r.POST("/bootstrap", h.Bootstrap)
	r.POST("/login", h.Login)
	jsonReq(t, r, "POST", "/bootstrap", map[string]string{"secret": bootstrapSecret, "username": "alice", "password": "correct-horse"})
	login := func(password string) int {
		return jsonReq(t, r, "POST", "/login", map[string]string{"username": "alice", "password": password}).Code
	}
	if got := login("wrong"); got != http.StatusUnauthorized {
		t.Fatal(got)
	}
	failures := func() int {
		c, err := h.deps.LoginThrottle.(*loginThrottle).shared.Counts(authn.LoginKey{Username: "alice"}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return c.Failures
	}
	if n := failures(); n != 1 {
		t.Fatalf("%d wrong passwords stored before the answer, want 1", n)
	}

	lockWaiters := func(want int) {
		t.Helper()
		for n := -1; n != want; time.Sleep(5 * time.Millisecond) {
			if err := other.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
				AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&n); err != nil {
				t.Fatal(err)
			}
		}
	}
	var first *sql.Tx
	if err := storagetest.Elsewhere(func() (err error) { first, err = other.BeginTx(t.Context(), nil); return err }); err != nil {
		t.Fatal(err)
	}
	answered := make(chan int, 1)
	go func() { answered <- login("correct-horse") }()
	lockWaiters(1) // for the session
	second, err := other.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	locked := make(chan error, 1)
	go func() {
		_, err := second.ExecContext(t.Context(), `SELECT pg_advisory_xact_lock(1886151028)`)
		locked <- err
	}()
	lockWaiters(2)
	if err := errors.Join(first.Commit(), <-locked); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-answered:
		if got != http.StatusOK {
			t.Errorf("sign-in = %d, want 200", got)
		}
	case <-time.After(sharedLoginAnswer):
		t.Error("the sign-in waits for what it could store later")
	}
	if err := second.Rollback(); err != nil {
		t.Fatal(err)
	}
	h.Wait(t.Context())
	if n := failures(); n != 0 {
		t.Errorf("%d wrong passwords left after the sign-in", n)
	}
}

// sharedLoginAnswer is shorter than SharedLogins waits for the database.
const sharedLoginAnswer = 1500 * time.Millisecond
