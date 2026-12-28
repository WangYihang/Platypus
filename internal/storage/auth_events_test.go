package storage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

const second = int64(1_000_000)

// authAt is the time of the tests' events, in microseconds.
const authAt = int64(1_700_000_000) * second

// authEvent is an event of source at seconds after authAt; its key is
// unique per source, kind, user and time.
func authEvent(source, kind, user string, at float64) *storage.AuthEvent {
	return &storage.AuthEvent{
		EventKey: fmt.Sprintf("%s/%s/%s/%v", source, kind, user, at), Source: source, Kind: kind, User: user,
		TsUs: authAt + int64(at*float64(second)), RemoteIP: "192.0.2.1",
	}
}

func insertAuth(t testing.TB, db *storage.DB, h *storage.Host, events ...*storage.AuthEvent) int {
	t.Helper()
	n, err := db.AuthEvents().Insert(context.Background(), h.ID, h.ProjectID, events, 1)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func listAuth(t testing.TB, db *storage.DB, f storage.AuthEventFilter, size int) []*storage.AuthEvent {
	t.Helper()
	var out []*storage.AuthEvent
	for cursor := ""; ; {
		page, next, err := db.AuthEvents().List(context.Background(), storage.AllHosts(), f, cursor, size)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, page...)
		if next == "" {
			return out
		}
		cursor = next
	}
}

func authKeys(events []*storage.AuthEvent) string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = fmt.Sprintf("%s:%s@%d", strings.Join(e.Sources, "+"), e.User, (e.TsUs-authAt)/second)
	}
	return strings.Join(out, " ")
}

func TestAuthEvents_StoredOnceAndCollapsed(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	all := storage.AuthEventFilter{ProjectID: h.ProjectID, HostID: h.ID}

	journal := authEvent("journal", "login", "alice", 10.4)
	journal.PID, journal.KeyFingerprint, journal.Method = 42, "SHA256:k", "publickey"
	wtmp := authEvent("wtmp", "login", "alice", 11)
	wtmp.TTY, wtmp.RemoteIP = "pts/0", "::ffff:192.0.2.1"
	first := []*storage.AuthEvent{
		journal,
		authEvent("journal", "login", "bob", 11), // another user
		authEvent("journal", "login", "alice", 100), // two logins of the same source
		authEvent("journal", "login", "alice", 101),
	}
	if n := insertAuth(t, db, h, first...); n != 4 {
		t.Fatalf("stored %d", n)
	}
	far := authEvent("wtmp", "login", "alice", 107) // over 5 s from 101
	otherIP := authEvent("wtmp", "login", "bob", 11)
	otherIP.RemoteIP = "192.0.2.9"
	if n := insertAuth(t, db, h, wtmp, far, otherIP, authEvent("wtmp", "login", "alice", 101.5), authEvent("wtmp", "login", "alice", 102)); n != 5 {
		t.Fatalf("stored %d", n)
	}
	// Again, in other pages and with something new among them.
	again := append(slices.Clone(first), authEvent("journal", "logout", "", 200))
	for _, e := range again {
		e.ID = ""
	}
	if n := insertAuth(t, db, h, again...); n != 1 {
		t.Fatalf("the second collection stored %d", n)
	}

	got := listAuth(t, db, all, 3)
	want := "journal:@200 wtmp:alice@107 journal+wtmp:alice@101 journal+wtmp:alice@100 wtmp:bob@11 journal:bob@11 journal+wtmp:alice@10"
	if s := authKeys(got); s != want && s != strings.Replace(want, "wtmp:bob@11 journal:bob@11", "journal:bob@11 wtmp:bob@11", 1) {
		t.Fatalf("timeline = %s", s)
	}
	// The event has what either log knows.
	e := got[len(got)-1]
	if e.TTY != "pts/0" || e.KeyFingerprint != "SHA256:k" || e.PID != 42 || e.Method != "publickey" || e.DupOf != "" {
		t.Errorf("merged = %+v", e)
	}
	// A source lists its own records, duplicates included.
	all.Source = "wtmp"
	raw := listAuth(t, db, all, 2)
	if len(raw) != 5 || raw[len(raw)-2].DupOf == "" && raw[len(raw)-1].DupOf == "" {
		t.Errorf("wtmp = %s", authKeys(raw))
	}
}

// Commands and counts take part in the rule.
func TestAuthEvents_CollapseSudoAndRepeats(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	sudo := func(source, command string, at float64) *storage.AuthEvent {
		e := authEvent(source, "sudo", "alice", at)
		e.Command, e.EventKey = command, e.EventKey+command
		return e
	}
	insertAuth(t, db, h, sudo("journal", "/bin/ls", 1), sudo("journal", "/bin/cat", 1))
	insertAuth(t, db, h, sudo("auth_log", "/bin/ls", 1), sudo("auth_log", "/bin/id", 1))
	repeated := authEvent("journal", "login_failed", "root", 50)
	repeated.Count = 3
	insertAuth(t, db, h, repeated)
	insertAuth(t, db, h, authEvent("btmp", "login_failed", "root", 50), authEvent("btmp", "login_failed", "root", 51),
		authEvent("btmp", "login_failed", "root", 52), authEvent("btmp", "login_failed", "root", 53))
	var got []string
	for _, e := range listAuth(t, db, storage.AuthEventFilter{ProjectID: h.ProjectID, HostID: h.ID}, 50) {
		got = append(got, strings.Join(e.Sources, "+")+e.Command)
	}
	slices.Sort(got)
	want := []string{"auth_log/bin/id", "btmp", "journal+auth_log/bin/ls", "journal+btmp", "journal/bin/cat"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// sshd writes to btmp when it reads a name without an account, and again for each
// password.
func TestAuthEvents_CollapseInvalidUser(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	insertAuth(t, db, h, authEvent("auth_log", "invalid_user", "x", 1.3), authEvent("auth_log", "login_failed", "x", 2.9), authEvent("auth_log", "login_failed", "x", 5.2))
	insertAuth(t, db, h, authEvent("btmp", "login_failed", "x", 5), authEvent("btmp", "login_failed", "x", 2), authEvent("btmp", "login_failed", "x", 1))
	got := listAuth(t, db, storage.AuthEventFilter{ProjectID: h.ProjectID, HostID: h.ID}, 50)
	if s := authKeys(got); s != "auth_log+btmp:x@5 auth_log+btmp:x@2 auth_log+btmp:x@1" || got[2].Kind != "invalid_user" {
		t.Errorf("got %s", s)
	}
}

// Reading a timeline while events, older, newer and duplicates, arrive
// shows what was there exactly once, and nothing twice.
func TestAuthEvents_PagingUnderInserts(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	var before []*storage.AuthEvent
	for i := range 60 {
		// Several share a time, so that the id decides.
		before = append(before, authEvent("journal", "login", fmt.Sprintf("u%d", i), float64(i/4*20)))
	}
	insertAuth(t, db, h, before...)
	ctx := context.Background()
	f := storage.AuthEventFilter{ProjectID: h.ProjectID, HostID: h.ID}
	seen := map[string]int{}
	done := make(chan error, 1)
	for cursor, page := "", 0; ; page++ {
		events, next, err := db.AuthEvents().List(ctx, storage.AllHosts(), f, cursor, 7)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			seen[e.EventKey+e.User+fmt.Sprint(e.TsUs)]++
			seen[e.ID]++
		}
		if next == "" {
			break
		}
		cursor = next
		go func() {
			_, err := db.AuthEvents().Insert(ctx, h.ID, h.ProjectID, []*storage.AuthEvent{
				authEvent("journal", "login", fmt.Sprintf("new%d", page), 5000),
				authEvent("journal", "login", fmt.Sprintf("old%d", page), float64(page*13)),
				authEvent("wtmp", "login", fmt.Sprintf("u%d", page*3), float64(page*3/4*20)+1),
				authEvent("wtmp", "login", fmt.Sprintf("u%d", 59-page*3), float64((59-page*3)/4*20)+1),
			}, 1)
			done <- err
		}()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range before {
		if n := seen[e.ID]; n != 1 {
			t.Errorf("%s was listed %d times", e.User, n)
		}
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("%s was listed %d times", id, n)
		}
	}
	if _, _, err := db.AuthEvents().List(ctx, storage.AllHosts(), f, "garbage", 7); !errors.Is(err, storage.ErrInvalidCursor) {
		t.Errorf("bad cursor: %v", err)
	}
}

// Collections of one host that overlap store an event once.
func TestAuthEvents_ConcurrentCollections(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	errs := make(chan error)
	for w := range 4 {
		go func() {
			for i := range 10 {
				var batch []*storage.AuthEvent
				for j := range 20 {
					at := float64((i*10 + j) * 20)
					batch = append(batch, authEvent([]string{"journal", "wtmp"}[w%2], "login", "alice", at))
				}
				if _, err := db.AuthEvents().Insert(context.Background(), h.ID, h.ProjectID, batch, 1); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	f := storage.AuthEventFilter{ProjectID: h.ProjectID, HostID: h.ID}
	total, byID := 0, map[string]bool{}
	for _, src := range []string{"journal", "wtmp"} {
		f.Source = src
		rows := listAuth(t, db, f, 200)
		if len(rows) != 110 {
			t.Errorf("%s has %d rows, want 110", src, len(rows))
		}
		for _, e := range rows {
			byID[e.ID] = true
			total++
		}
		for _, e := range rows {
			if e.DupOf != "" && src == "wtmp" && !byID[e.DupOf] {
				t.Errorf("a duplicate refers to %s, which is not there", e.DupOf)
			}
		}
	}
}

func TestAuthEvents_FiltersAndPrivateNames(t *testing.T) {
	db := storagetest.OpenDB(t)
	fl := storagetest.SeedFleet(t, db, 2, 3)
	a, b, gone, other := fl.Hosts[0][0], fl.Hosts[0][1], fl.Hosts[0][2], fl.Hosts[1][0]
	yes, no := true, false
	secret := authEvent("btmp", "login_failed", "hunter2", 1)
	secret.UserKnown, secret.Success = &no, &no
	unsure := authEvent("btmp", "login_failed", "maybe", 2)
	known := authEvent("btmp", "login_failed", "root", 3)
	known.UserKnown, known.Success = &yes, &no
	in := authEvent("journal", "login", "ldapuser", 4)
	in.UserKnown, in.Success, in.KeyFingerprint, in.RemoteIP = &no, &yes, "SHA256:k", "2001:DB8::1"
	named := authEvent("wtmp", "login", "carol", 5)
	named.RemoteIP, named.RemoteHost = "", "bastion.example"
	insertAuth(t, db, a, secret, unsure, known, in)
	insertAuth(t, db, b, named)
	insertAuth(t, db, gone, authEvent("wtmp", "login", "carol", 6))
	insertAuth(t, db, other, authEvent("wtmp", "login", "carol", 7))
	if _, err := db.ExecContext(context.Background(), `UPDATE hosts SET archived_at = ? WHERE id = ?`, time.Now().UTC(), gone.ID); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		f    storage.AuthEventFilter
		want string
	}{
		"project":        {storage.AuthEventFilter{}, "carol ldapuser root maybe hunter2"},
		"archived host":  {storage.AuthEventFilter{HostID: gone.ID}, "carol"},
		"hosts":          {storage.AuthEventFilter{HostIDs: []string{b.ID, gone.ID, other.ID}}, "carol"},
		"host elsewhere": {storage.AuthEventFilter{HostIDs: []string{other.ID}}, ""},
		"kind":           {storage.AuthEventFilter{Kind: "login"}, "carol ldapuser"},
		"success":        {storage.AuthEventFilter{Success: &yes}, "ldapuser"},
		"failure":        {storage.AuthEventFilter{Success: &no}, "root hunter2"},
		"user":           {storage.AuthEventFilter{User: "root"}, "root"},
		"ldap user":      {storage.AuthEventFilter{User: "ldapuser"}, "ldapuser"},
		"hidden name":    {storage.AuthEventFilter{User: "hunter2"}, ""},
		"unsure name":    {storage.AuthEventFilter{User: "maybe"}, ""},
		"private names":  {storage.AuthEventFilter{User: "hunter2", PrivateNames: true}, "hunter2"},
		"other spelling": {storage.AuthEventFilter{Remote: "2001:db8:0::1"}, "ldapuser"},
		"mapped address": {storage.AuthEventFilter{HostID: a.ID, Remote: "::ffff:192.0.2.1"}, "root maybe hunter2"},
		"host name":      {storage.AuthEventFilter{Remote: "bastion.example"}, "carol"},
		"source":         {storage.AuthEventFilter{Source: "journal"}, "ldapuser"},
		"fingerprint":    {storage.AuthEventFilter{Fingerprint: "SHA256:k"}, "ldapuser"},
		"time":           {storage.AuthEventFilter{SinceUs: authAt + 2*second, UntilUs: authAt + 4*second}, "ldapuser root maybe"},
	} {
		tc.f.ProjectID = a.ProjectID
		var got []string
		for _, e := range listAuth(t, db, tc.f, 2) {
			got = append(got, e.User)
		}
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("%s: %q, want %q", name, s, tc.want)
		}
	}
	top, hidden, err := db.AuthEvents().TopFailedUsers(context.Background(), a.ID, authAt, 10, false)
	if err != nil || len(top) != 1 || top[0].Value != "root" || hidden != 2 {
		t.Errorf("top failed users = %v, %d hidden, %v", top, hidden, err)
	}
	use, err := db.AuthEvents().LastKeyUse(context.Background(), storage.AllHosts(), a.ProjectID, [][2]string{{a.ID, "SHA256:k"}, {b.ID, "SHA256:k"}, {b.ID, "SHA256:never"}})
	at := authAt + 4*second
	if err != nil || use[[2]string{a.ID, "SHA256:k"}] != (storage.AuthKeyUse{Host: at, Project: at}) ||
		use[[2]string{b.ID, "SHA256:k"}] != (storage.AuthKeyUse{Project: at}) || use[[2]string{b.ID, "SHA256:never"}] != (storage.AuthKeyUse{}) {
		t.Errorf("key use = %v, %v", use, err)
	}
}

func TestAuthEvents_Sessions(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	wtmp := func(kind, user, tty string, at float64) *storage.AuthEvent {
		e := authEvent("wtmp", kind, user, at)
		e.TTY, e.EventKey = tty, e.EventKey+tty
		return e
	}
	ssh := func(source, kind, user string, pid int64, at float64) *storage.AuthEvent {
		e := authEvent(source, kind, user, at)
		e.PID, e.EventKey = pid, fmt.Sprint(e.EventKey, pid)
		return e
	}
	insertAuth(t, db, h,
		ssh("journal", "login", "both", 7, 1), wtmp("login", "both", "pts/0", 1), wtmp("logout", "", "pts/0", 61),
		ssh("journal", "session_closed", "both", 7, 62),
		wtmp("login", "reused", "pts/0", 100), wtmp("login", "crashed", "pts/0", 200), // no logout of reused
		ssh("journal", "login", "scp", 8, 210), ssh("journal", "session_closed", "scp", 8, 215),
		wtmp("boot", "", "", 300), wtmp("login", "now", "pts/0", 400),
	)
	want := map[string]string{"both": "60 logout", "reused": "", "crashed": "100 boot", "scp": "5 session_closed", "now": ""}
	for _, e := range listAuth(t, db, storage.AuthEventFilter{ProjectID: h.ProjectID, HostID: h.ID, Kind: "login"}, 2) {
		got := ""
		if e.Session != nil {
			got = fmt.Sprintf("%d %s", (e.Session.EndUs-e.TsUs)/second, e.Session.End)
		}
		if got != want[e.User] {
			t.Errorf("%s: session %q, want %q", e.User, got, want[e.User])
		}
	}
}

func TestAuthEvents_BoundsWhatItStores(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	e := authEvent("btmp", "login_failed", "a\x00"+strings.Repeat("é", 5000), 1)
	insertAuth(t, db, h, e)
	got := listAuth(t, db, storage.AuthEventFilter{ProjectID: h.ProjectID}, 5)[0]
	if len(got.User) > 256+len("\uFFFD") || strings.Contains(got.User, "\x00") || !slices.Contains(got.Flags, "server_truncated") {
		t.Errorf("stored a name of %d bytes, flags %v", len(got.User), got.Flags)
	}
}

func TestAuthEvents_SourcesAndRetention(t *testing.T) {
	ctx := context.Background()
	db := storagetest.OpenDB(t)
	fl := storagetest.SeedFleet(t, db, 1, 2)
	h, small := fl.Hosts[0][0], fl.Hosts[0][1]
	from := int64(5)
	for _, host := range []*storage.Host{h, small} {
		if err := db.AuthEvents().SaveSource(ctx, host.ID, host.ProjectID, &storage.AuthSourceState{
			Source: "wtmp", WatermarkUs: 9, ReadAtUnix: 7, CompleteFromUnix: &from, Gaps: []storage.AuthGap{{FromUnix: 1, ToUnix: 2, Cursor: "c"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 10 {
		insertAuth(t, db, h, authEvent("journal", "login", "alice", float64(i*100)))
	}
	insertAuth(t, db, small, authEvent("journal", "login", "alice", 0))
	if n, err := db.AuthEvents().TrimPerHost(ctx, 0); n != 0 || err != nil {
		t.Fatalf("no cap deleted %d, %v", n, err)
	}
	if n, err := db.AuthEvents().TrimPerHost(ctx, 4); n != 6 || err != nil {
		t.Fatalf("cap deleted %d, %v", n, err)
	}
	pruned := func(host *storage.Host) int64 {
		states, err := db.AuthEvents().Sources(ctx, host.ID)
		if err != nil {
			t.Fatal(err)
		}
		s := states["wtmp"]
		if s.WatermarkUs != 9 || s.ReadAtUnix != 7 || *s.CompleteFromUnix != 5 || len(s.Gaps) != 1 {
			t.Fatalf("state = %+v", s)
		}
		return s.PrunedBeforeUnix
	}
	if got, other := pruned(h), pruned(small); got != authAt/second+601 || other != 0 {
		t.Errorf("pruned before %d and %d", got, other)
	}
	if n, err := db.AuthEvents().DeleteBefore(ctx, authAt/second+800, 1); n != 3 || err != nil {
		t.Fatalf("retention deleted %d, %v", n, err)
	}
	if got := pruned(h); got != authAt/second+800 {
		t.Errorf("pruned before %d", got)
	}
	if got := authKeys(listAuth(t, db, storage.AuthEventFilter{ProjectID: h.ProjectID}, 9)); got != "journal:alice@900 journal:alice@800" {
		t.Errorf("left: %s", got)
	}
}

// A brute-force attack: 100 000 failed logins on one host, in btmp and
// a tenth also in the journal, next to a few real logins and other hosts.
func TestAuthEvents_Flood(t *testing.T) {
	if testing.Short() {
		t.Skip("stores 110 000 events")
	}
	ctx := context.Background()
	db := storagetest.OpenDB(t)
	fl := storagetest.SeedFleet(t, db, 1, 20)
	h := fl.Hosts[0][0]
	const n, page = 100_000, 1000
	yes, no := true, false
	timed := func(what string, limit time.Duration, f func() error) {
		t.Helper()
		start := time.Now()
		if err := f(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		took := time.Since(start)
		t.Logf("%-45s %8.1f ms", what, float64(took.Microseconds())/1000)
		if took > limit {
			t.Errorf("%s took %s, over %s", what, took, limit)
		}
	}
	for _, other := range fl.Hosts[0] {
		insertAuth(t, db, other, authEvent("journal", "login", "alice", 50), authEvent("journal", "login", "rare-"+other.ID, 51))
	}
	var keyed []*storage.AuthEvent
	for i := range 5000 {
		e := authEvent("journal", "login", "deploy", float64(60_000-i*7))
		e.KeyFingerprint, e.RemoteIP = fmt.Sprintf("SHA256:%d", i%10), "192.0.2.50"
		if i == 0 {
			e.KeyFingerprint = "SHA256:7"
		}
		keyed = append(keyed, e)
	}
	insertAuth(t, db, h, keyed...)
	timed("store 110 000 events", 5*time.Minute, func() error {
		for i := 0; i < n; i += page {
			var btmp, journal []*storage.AuthEvent
			for j := i; j < i+page; j++ {
				attempt := func(source string) *storage.AuthEvent {
					e := authEvent(source, "login_failed", fmt.Sprintf("name%d", j%5000), float64(j))
					e.RemoteIP, e.TTY, e.UserKnown, e.Success = fmt.Sprintf("198.51.%d.%d", j%7, j%250), "ssh:notty", &no, &no
					if j%4 == 0 {
						e.User, e.UserKnown = "root", &yes
					}
					return e
				}
				btmp = append(btmp, attempt("btmp"))
				if j%10 == 0 {
					journal = append(journal, attempt("journal"))
				}
			}
			for _, batch := range [][]*storage.AuthEvent{journal, btmp} {
				if _, err := db.AuthEvents().Insert(ctx, h.ID, h.ProjectID, batch, 1); err != nil {
					return err
				}
			}
		}
		return nil
	})
	list := func(f storage.AuthEventFilter, pages, want int) func() error {
		return func() error {
			got, cursor := 0, ""
			f.ProjectID = h.ProjectID
			for range pages {
				events, next, err := db.AuthEvents().List(ctx, storage.AllHosts(), f, cursor, 50)
				if err != nil {
					return err
				}
				got += len(events)
				if cursor = next; next == "" {
					break
				}
			}
			if got != want {
				return fmt.Errorf("%d events, want %d", got, want)
			}
			return nil
		}
	}
	limit := 3 * time.Second * raceSlowdown
	if storagetest.Engine() != "sqlite" {
		timed("project search, before autovacuum's ANALYZE", limit, list(storage.AuthEventFilter{}, 1, 50))
		if _, err := db.ExecContext(ctx, "ANALYZE"); err != nil {
			t.Fatal(err)
		}
	}
	quiet := fl.Hosts[0][1]
	timed("a quiet host's timeline", limit, list(storage.AuthEventFilter{HostID: quiet.ID}, 1, 2))
	timed("host timeline, first page", limit, list(storage.AuthEventFilter{HostID: h.ID}, 1, 50))
	timed("host timeline, 100 pages", 10*limit, list(storage.AuthEventFilter{HostID: h.ID}, 100, 5000))
	timed("host logins under the flood", limit, list(storage.AuthEventFilter{HostID: h.ID, Kind: "login"}, 1, 50))
	timed("host, a user with one event", limit, list(storage.AuthEventFilter{HostID: h.ID, User: "rare-" + h.ID}, 1, 1))
	timed("host, a user nobody tried", limit, list(storage.AuthEventFilter{HostID: h.ID, User: "nobody"}, 1, 0))
	timed("host, successes only", limit, list(storage.AuthEventFilter{HostID: h.ID, Success: &yes}, 1, 0))
	timed("host, one source, first page", limit, list(storage.AuthEventFilter{HostID: h.ID, Source: "journal"}, 1, 50))
	timed("project search, first page", limit, list(storage.AuthEventFilter{}, 1, 50))
	timed("project search, one user", limit, list(storage.AuthEventFilter{User: "alice"}, 1, 20))
	timed("project search, one address", limit, list(storage.AuthEventFilter{Remote: "198.51.3.3"}, 1, 50))
	timed("project search, a hidden name", limit, list(storage.AuthEventFilter{User: "name7"}, 1, 0))
	timed("project search, fingerprint not used", limit, list(storage.AuthEventFilter{Fingerprint: "SHA256:x"}, 1, 0))
	timed("export of 10 000 events", 10*limit, func() error {
		events, next, err := db.AuthEvents().List(ctx, storage.AllHosts(), storage.AuthEventFilter{ProjectID: h.ProjectID}, "", storage.MaxSearchLimit)
		if err == nil && (len(events) != storage.MaxSearchLimit || next == "") {
			err = fmt.Errorf("%d events", len(events))
		}
		return err
	})
	timed("summary: counts per day", limit, func() error {
		days, err := db.AuthEvents().CountsByDay(ctx, h.ID, authAt)
		total := int64(0)
		for _, d := range days {
			total += d.Count
		}
		if err == nil && total != n+5002 {
			err = fmt.Errorf("counted %d", total)
		}
		return err
	})
	timed("summary: top failed addresses", limit, func() error {
		top, err := db.AuthEvents().TopFailedRemotes(ctx, h.ID, authAt, 10)
		if err == nil && len(top) != 10 {
			err = fmt.Errorf("%v", top)
		}
		return err
	})
	timed("summary: top failed names", limit, func() error {
		top, hidden, err := db.AuthEvents().TopFailedUsers(ctx, h.ID, authAt, 10, false)
		if err == nil && (len(top) != 1 || top[0].Count != n/4 || hidden != 3*n/4) {
			err = fmt.Errorf("%v, %d hidden", top, hidden)
		}
		return err
	})
	timed("summary: last logins", limit, func() error {
		last, err := db.AuthEvents().LastLogins(ctx, h.ID, 100)
		if err == nil && len(last) != 3 {
			err = fmt.Errorf("%v", last)
		}
		return err
	})
	timed("last use of 50 keys", limit, func() error {
		keys := make([][2]string, 50)
		for i := range keys {
			keys[i] = [2]string{h.ID, fmt.Sprintf("SHA256:%d", i)}
		}
		uses, err := db.AuthEvents().LastKeyUse(ctx, storage.AllHosts(), h.ProjectID, keys)
		if err == nil && (len(uses) != 50 || uses[keys[7]].Host != authAt+second*60_000) {
			err = fmt.Errorf("%v", uses[keys[7]])
		}
		return err
	})
	timed("collect the newest 1000 again", limit, func() error {
		var again []*storage.AuthEvent
		for j := n - page; j < n; j++ {
			name := fmt.Sprintf("name%d", j%5000)
			if j%4 == 0 {
				name = "root"
			}
			e := authEvent("btmp", "login_failed", fmt.Sprintf("name%d", j%5000), float64(j))
			e.User = name
			again = append(again, e)
		}
		stored, err := db.AuthEvents().Insert(ctx, h.ID, h.ProjectID, again, 1)
		if err == nil && stored != 0 {
			err = fmt.Errorf("stored %d again", stored)
		}
		return err
	})
}
