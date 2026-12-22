package storage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The lists that grow with data page in SQL with keyset cursors
// (#518). Each one is checked the same way: the default and maximum
// page sizes, a walk that reaches the end with every row exactly once
// and in order, rows added between pages neither repeating nor hiding
// the rows that were there, and a cursor that does not decode.

// pagedList reads one page of a list.
type pagedList func(page storage.PageOpts) (ids []string, next string, err error)

// pagingCase is one list under test: list reads it, add inserts a row
// that sorts first and one that sorts last (between two pages of a
// walk), and want is every id in list order.
type pagingCase struct {
	list pagedList
	add  func(t *testing.T, round int)
	want []string
}

// pagingRows is how many rows each case seeds: more than the maximum
// page, so the cap shows.
const pagingRows = storage.MaxPageLimit + 30

func checkPaging(t *testing.T, c pagingCase) {
	t.Helper()
	ids, next, err := c.list(storage.PageOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != storage.DefaultPageLimit || next == "" {
		t.Fatalf("default page: %d rows, next %q; want %d and a cursor", len(ids), next, storage.DefaultPageLimit)
	}
	if !slices.Equal(ids, c.want[:storage.DefaultPageLimit]) {
		t.Fatalf("default page out of order: %v", ids[:3])
	}
	ids, _, err = c.list(storage.PageOpts{Limit: 10 * storage.MaxPageLimit})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != storage.MaxPageLimit {
		t.Fatalf("limit over the max: %d rows, want %d", len(ids), storage.MaxPageLimit)
	}

	// Walk in pages of 7, adding rows between pages: every row seeded
	// before the walk comes back exactly once, in order.
	var walked []string
	cursor := ""
	for round := 0; ; round++ {
		ids, next, err := c.list(storage.PageOpts{Limit: 7, Cursor: cursor})
		if err != nil {
			t.Fatalf("page %d: %v", round, err)
		}
		walked = append(walked, ids...)
		if next == "" {
			break
		}
		if round > 2*pagingRows {
			t.Fatal("walk does not end")
		}
		cursor = next
		if c.add != nil && round%5 == 0 {
			c.add(t, round)
		}
	}
	seen := map[string]int{}
	for _, id := range walked {
		seen[id]++
	}
	var orig []string
	for _, id := range walked {
		if slices.Contains(c.want, id) {
			orig = append(orig, id)
		}
		if seen[id] > 1 {
			t.Fatalf("%s returned %d times", id, seen[id])
		}
	}
	if !slices.Equal(orig, c.want) {
		t.Fatalf("walk returned %d of the %d seeded rows (or out of order)", len(orig), len(c.want))
	}

	if _, _, err := c.list(storage.PageOpts{Cursor: "not a cursor!"}); !errors.Is(err, storage.ErrInvalidCursor) {
		t.Fatalf("bad cursor: %v, want ErrInvalidCursor", err)
	}
}

func pagingProject(t *testing.T) (*storage.DB, *user.User, *storage.Project) {
	t.Helper()
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	return db, admin, seedProject(t, db, "prod", "Production", admin)
}

func TestPaging_Hosts(t *testing.T) {
	db, _, proj := pagingProject(t)
	other := seedProject(t, db, "other", "Other", seedUser(t, db, "u2", user.RoleViewer))
	ctx := context.Background()
	host := func(project, name, machine string) {
		t.Helper()
		if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: project, MachineID: machine, Fingerprint: "fp-" + machine,
			Hostname: name, OS: "linux", SeenAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Pairs of hosts share a hostname, and a few have none: the id
	// breaks the tie.
	for i := range pagingRows {
		name := fmt.Sprintf("host-%04d", i/2)
		if i < 4 {
			name = ""
		}
		host(proj.ID, name, fmt.Sprintf("m-%04d", i))
	}
	host(other.ID, "host-0000", "m-other") // another project's host never shows
	list := func(page storage.PageOpts) ([]string, string, error) {
		pg, err := db.Hosts().ListPage(ctx, storage.HostListOpts{ProjectIDs: []string{proj.ID}, PageOpts: page})
		if err != nil {
			return nil, "", err
		}
		if pg.Total < pagingRows {
			return nil, "", fmt.Errorf("total %d", pg.Total)
		}
		ids := make([]string, len(pg.Hosts))
		for i, h := range pg.Hosts {
			ids[i] = h.ID
		}
		return ids, pg.NextCursor, nil
	}
	var want []string
	for cursor := ""; ; {
		ids, next, err := list(storage.PageOpts{Limit: storage.MaxPageLimit, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, ids...)
		if cursor = next; cursor == "" {
			break
		}
	}
	if len(want) != pagingRows {
		t.Fatalf("seeded %d hosts, listed %d", pagingRows, len(want))
	}
	checkPaging(t, pagingCase{list: list, want: want, add: func(t *testing.T, round int) {
		host(proj.ID, "", fmt.Sprintf("m-first-%d", round))
		host(proj.ID, "zzz", fmt.Sprintf("m-last-%d", round))
	}})
}

func TestPaging_HostFilters(t *testing.T) {
	db, admin, proj := pagingProject(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for i, name := range []string{"web-1", "web-2", "db-1", "Web-3", "pending"} {
		seen := now
		if i%2 == 1 {
			seen = now.Add(-time.Hour)
		}
		approval := storage.HostApprovalApproved
		if name == "pending" {
			approval = storage.HostApprovalPending
		}
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: proj.ID, MachineID: name, Fingerprint: "fp-" + name, Hostname: name, SeenAt: seen,
			InitialApproval: approval,
		})
		if err != nil {
			t.Fatal(err)
		}
		if name == "db-1" {
			if err := db.HostAnnotations().SetTag(ctx, h.ID, proj.ID, "env", "prod", admin.ID, now.Unix()); err != nil {
				t.Fatal(err)
			}
		}
	}
	names := func(o storage.HostListOpts) []string {
		t.Helper()
		o.ProjectIDs = []string{proj.ID}
		pg, err := db.Hosts().ListPage(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range pg.Hosts {
			out = append(out, h.Hostname)
		}
		if pg.Total != len(out) {
			t.Fatalf("total %d for %d hosts", pg.Total, len(out))
		}
		return out
	}
	on, off := true, false
	after := now.Add(-time.Minute)
	for _, tc := range []struct {
		name string
		opts storage.HostListOpts
		want []string
	}{
		{"query is case-insensitive", storage.HostListOpts{Query: "WEB"}, []string{"Web-3", "web-1", "web-2"}},
		{"query escapes LIKE", storage.HostListOpts{Query: "web_"}, nil},
		{"online", storage.HostListOpts{Online: &on, OnlineAfter: after}, []string{"db-1", "web-1"}},
		{"offline", storage.HostListOpts{Online: &off, OnlineAfter: after}, []string{"Web-3", "pending", "web-2"}},
		{"tag", storage.HostListOpts{Tags: []storage.TagFilter{{Key: "env", Value: "prod"}}}, []string{"db-1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := names(tc.opts)
			slices.Sort(got)
			want := slices.Clone(tc.want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}

func TestPaging_ArchivedHosts(t *testing.T) {
	db, admin, proj := pagingProject(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	var hosts []*storage.Host
	for i := range pagingRows + 10 {
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: proj.ID, MachineID: fmt.Sprintf("m-%04d", i), Fingerprint: fmt.Sprintf("fp-%04d", i),
			Hostname: fmt.Sprintf("h-%04d", i), SeenAt: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, h)
	}
	archive := func(h *storage.Host, at time.Time) {
		t.Helper()
		if err := db.Hosts().Archive(ctx, h.ID, admin.ID, "gone", at); err != nil {
			t.Fatal(err)
		}
	}
	// Archived in threes at one time: the id breaks the tie.
	for i, h := range hosts[:pagingRows] {
		archive(h, base.Add(-time.Duration(i/3)*time.Second))
	}
	list := func(page storage.PageOpts) ([]string, string, error) {
		rows, next, err := db.Hosts().ListArchivedByProject(ctx, proj.ID, page)
		ids := make([]string, len(rows))
		for i, h := range rows {
			ids[i] = h.ID
		}
		return ids, next, err
	}
	want := make([]string, 0, pagingRows)
	for g := 0; g < pagingRows; g += 3 {
		var group []string
		for _, h := range hosts[g:min(g+3, pagingRows)] {
			group = append(group, h.ID)
		}
		slices.Sort(group)
		slices.Reverse(group)
		want = append(want, group...)
	}
	spare := hosts[pagingRows:]
	checkPaging(t, pagingCase{list: list, want: want, add: func(t *testing.T, round int) {
		if len(spare) > 0 {
			archive(spare[0], base.Add(time.Hour)) // newest: before the cursor
			spare = spare[1:]
		}
	}})
}

func TestPaging_Transfers(t *testing.T) {
	db, admin, proj := pagingProject(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	create := func(id string, at time.Time) {
		t.Helper()
		ft := newRunningTransfer(proj.ID, "h", admin.ID)
		ft.ID, ft.StartedAt = id, at
		if err := db.FileTransfers().Create(ctx, ft); err != nil {
			t.Fatal(err)
		}
	}
	var want []string
	for i := range pagingRows {
		create(fmt.Sprintf("ft-%04d", i), base.Add(-time.Duration(i/3)*time.Second))
	}
	for g := 0; g < pagingRows; g += 3 {
		for i := min(g+3, pagingRows) - 1; i >= g; i-- {
			want = append(want, fmt.Sprintf("ft-%04d", i))
		}
	}
	list := func(page storage.PageOpts) ([]string, string, error) {
		rows, next, err := db.FileTransfers().List(ctx, storage.FileTransferFilter{ProjectID: proj.ID, PageOpts: page})
		ids := make([]string, len(rows))
		for i, ft := range rows {
			ids[i] = ft.ID
		}
		return ids, next, err
	}
	checkPaging(t, pagingCase{list: list, want: want, add: func(t *testing.T, round int) {
		create(fmt.Sprintf("ft-new-%d", round), time.Now().UTC().Add(time.Hour))
		create(fmt.Sprintf("ft-old-%d", round), base.Add(-24*time.Hour))
	}})
}

func TestPaging_IssuedCerts(t *testing.T) {
	db, _, proj := pagingProject(t)
	ctx := context.Background()
	now := time.Now().UTC()
	insert := func(serial int64) {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if err := db.IssuedCerts().InsertTx(ctx, tx, &storage.IssuedCert{
			Serial: serial, ProjectID: proj.ID, AgentID: "ag", CertPEM: "c", PubKeyPEM: "k",
			IssuedAt: now, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IssuedReason: "enroll",
		}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	var want []string
	for s := int64(pagingRows); s >= 1; s-- {
		insert(s + 1000)
		want = append(want, fmt.Sprint(s+1000))
	}
	list := func(page storage.PageOpts) ([]string, string, error) {
		rows, next, err := db.IssuedCerts().ListByProject(ctx, proj.ID, true, now, page)
		ids := make([]string, len(rows))
		for i, c := range rows {
			ids[i] = fmt.Sprint(c.Serial)
		}
		return ids, next, err
	}
	checkPaging(t, pagingCase{list: list, want: want, add: func(t *testing.T, round int) {
		insert(int64(100_000 + round)) // a renewal: the highest serial
	}})
}

func TestPaging_EnrollmentTokens(t *testing.T) {
	db, admin, proj := pagingProject(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	create := func(id string, at time.Time) {
		t.Helper()
		exp, uses := at.Add(-time.Minute), 1 // expired rows are listed too
		if err := db.EnrollmentTokens().Create(ctx, &storage.EnrollmentToken{
			TokenID: id, SecretHash: hashBytes([]byte(id)), ProjectID: proj.ID, IssuedByUser: admin.ID,
			IssuedAt: at, ExpiresAt: &exp, MaxUses: &uses,
		}); err != nil {
			t.Fatal(err)
		}
	}
	var want []string
	for i := range pagingRows {
		create(fmt.Sprintf("plt_%04d", i), base.Add(-time.Duration(i/3)*time.Second))
	}
	for g := 0; g < pagingRows; g += 3 {
		for i := min(g+3, pagingRows) - 1; i >= g; i-- {
			want = append(want, fmt.Sprintf("plt_%04d", i))
		}
	}
	list := func(page storage.PageOpts) ([]string, string, error) {
		rows, next, err := db.EnrollmentTokens().ListByProject(ctx, proj.ID, true, page)
		ids := make([]string, len(rows))
		for i, tok := range rows {
			ids[i] = tok.TokenID
		}
		return ids, next, err
	}
	checkPaging(t, pagingCase{list: list, want: want, add: func(t *testing.T, round int) {
		create(fmt.Sprintf("plt_new_%d", round), base.Add(time.Hour))
	}})
}

func TestPaging_InstallTokens(t *testing.T) {
	db, admin, proj := pagingProject(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	create := func(id string, at time.Time) {
		t.Helper()
		if err := db.InstallDownloadTokens().Create(ctx, &storage.InstallDownloadToken{
			DownloadID: id, SecretHash: hashBytes([]byte(id)), ProjectID: proj.ID, IssuedByUser: admin.ID,
			IssuedAt: at, ExpiresAt: at.Add(-time.Minute), ServerEndpoint: "127.0.0.1:13337", PATTTLSeconds: 3600,
		}); err != nil {
			t.Fatal(err)
		}
	}
	var want []string
	for i := range pagingRows {
		create(fmt.Sprintf("dl_%04d", i), base.Add(-time.Duration(i/3)*time.Second))
	}
	for g := 0; g < pagingRows; g += 3 {
		for i := min(g+3, pagingRows) - 1; i >= g; i-- {
			want = append(want, fmt.Sprintf("dl_%04d", i))
		}
	}
	list := func(page storage.PageOpts) ([]string, string, error) {
		rows, next, err := db.InstallDownloadTokens().ListByProject(ctx, proj.ID, false, page)
		ids := make([]string, len(rows))
		for i, tok := range rows {
			ids[i] = tok.DownloadID
		}
		return ids, next, err
	}
	checkPaging(t, pagingCase{list: list, want: want, add: func(t *testing.T, round int) {
		create(fmt.Sprintf("dl_new_%d", round), base.Add(time.Hour))
	}})
}

// A wide history window is thinned as it streams: at most MaxPoints
// samples, evenly spaced, first and last included.
func TestPaging_MachineHistorySampled(t *testing.T) {
	db, _, proj := pagingProject(t)
	ctx := context.Background()
	h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: proj.ID, MachineID: "m", Fingerprint: "fp", Hostname: "h", SeenAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	rows := make([]storage.MachineStat, 1000)
	for i := range rows {
		cpu := float64(i)
		rows[i] = storage.MachineStat{At: base.Add(time.Duration(i) * time.Second), HostID: h.ID, ProjectID: proj.ID, CPUPercent: &cpu}
	}
	if err := db.MeshStats().InsertMachineStats(ctx, rows); err != nil {
		t.Fatal(err)
	}
	for _, max := range []int{0, 1, 2, 7, 999, 1000, 5000} {
		got, err := db.MeshStats().ListMachineHistory(ctx, h.ID, storage.MachineHistoryOpts{Since: base, Until: base.Add(time.Hour), MaxPoints: max})
		if err != nil {
			t.Fatal(err)
		}
		want := max
		if max <= 0 || max > len(rows) {
			want = len(rows)
		}
		if len(got) != want {
			t.Fatalf("max %d: %d points, want %d", max, len(got), want)
		}
		if *got[0].CPUPercent != 0 || (want > 1 && *got[len(got)-1].CPUPercent != 999) {
			t.Fatalf("max %d: first %v last %v, want 0 and 999", max, *got[0].CPUPercent, *got[len(got)-1].CPUPercent)
		}
		for i := 1; i < len(got); i++ {
			if !got[i].At.After(got[i-1].At) {
				t.Fatalf("max %d: points out of order", max)
			}
		}
	}
}
