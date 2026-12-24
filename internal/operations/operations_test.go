package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// fixture: projects A and B; host "web" in both, "db-a" in A, "db-b"
// in B; users with each project role in A, a non-member and a global
// admin.
type fixture struct {
	db      *storage.DB
	svc     *Service
	hostA   *storage.Host // web in A
	hostB   *storage.Host // web in B
	dbA     *storage.Host
	dbB     *storage.Host
	callers map[string]*Caller
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return newFixtureOn(t, db)
}

// newFixtureOn seeds db, which the caller closes.
func newFixtureOn(t *testing.T, db *storage.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	mkUser := func(name string, role user.Role) *Caller {
		u := &user.User{ID: "u-" + name, Username: name, PasswordHash: "x", Role: role, CreatedAt: time.Now().UTC()}
		if err := db.Users().Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		return &Caller{Principal: authz.Principal{UserID: u.ID, Username: name, Role: role}, Origin: OriginMCP}
	}
	f := &fixture{db: db, callers: map[string]*Caller{}}
	f.callers["global-admin"] = mkUser("global-admin", user.RoleAdmin)
	for _, pid := range []string{"A", "B"} {
		if err := db.Projects().Create(ctx, &storage.Project{ID: pid, Name: pid, Slug: strings.ToLower(pid), CreatedAt: time.Now().UTC(), CreatedBy: "u-global-admin"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []user.Role{user.RoleViewer, user.RoleOperator, user.RoleAdmin} {
		c := mkUser("a-"+string(r), user.RoleViewer)
		if err := db.Projects().AddMember(ctx, "A", c.UserID, r); err != nil {
			t.Fatal(err)
		}
		f.callers[string(r)] = c
	}
	f.callers["non-member"] = mkUser("outsider", user.RoleViewer)
	mkHost := func(pid, name, agent string) *storage.Host {
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: pid, MachineID: "m-" + agent, Fingerprint: "fp-" + agent,
			Hostname: name, OS: "linux", SeenAt: time.Now().UTC(), AgentID: agent,
			InitialApproval: storage.HostApprovalApproved,
		})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	f.hostA = mkHost("A", "web", "ag-web-a")
	f.hostB = mkHost("B", "web", "ag-web-b")
	f.dbA = mkHost("A", "db-a", "ag-db-a")
	f.dbB = mkHost("B", "db-b", "ag-db-b")
	f.svc = New(Deps{DB: db})
	return f
}

func TestChainOrder(t *testing.T) {
	f := newFixture(t)
	want := []string{"trace", "audit", "authorize", "rate_limit"}
	if got := f.svc.ChainNames(); !slices.Equal(got, want) {
		t.Fatalf("chain = %v, want %v", got, want)
	}
}

func TestChainRunsInDeclaredOrder(t *testing.T) {
	var order []string
	ic := func(name string) Interceptor {
		return Interceptor{Name: name, Wrap: func(next Handler) Handler {
			return func(ctx context.Context, c *Call) (any, error) {
				order = append(order, name)
				return next(ctx, c)
			}
		}}
	}
	h := buildChain([]Interceptor{ic("trace"), ic(authorizeName), ic("audit")}, func(context.Context, *Call) (any, error) {
		order = append(order, "run")
		return nil, nil
	})
	_, _ = h(context.Background(), &Call{})
	if want := []string{"trace", authorizeName, "audit", "run"}; !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestChainWithoutAuthorizePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("buildChain without authorize did not panic")
		}
	}()
	buildChain([]Interceptor{{Name: "trace", Wrap: traceInterceptor}}, func(context.Context, *Call) (any, error) { return nil, nil })
}

func TestDefineWithoutActionPanics(t *testing.T) {
	s := &Service{}
	s.chain = s.defaultChain()
	defer func() {
		if recover() == nil {
			t.Fatal("define without an action did not panic")
		}
	}()
	define(s, Spec{Name: "nope"}, func(context.Context, *Call, *GetHostRequest) (*HostView, error) { return nil, nil })
}

func TestEveryOperationDeclaresAction(t *testing.T) {
	f := newFixture(t)
	specs := f.svc.Specs()
	if len(specs) < 7 {
		t.Fatalf("only %d operations registered", len(specs))
	}
	for _, s := range specs {
		if s.Action == "" {
			t.Errorf("%s declares no action", s.Name)
		}
		if s.SideEffect != ReadOnly && s.Audit == nil {
			t.Errorf("%s has side effects but no audit row", s.Name)
		}
	}
}

// call runs operation name for caller against host h in project A
// (by host id, as MCP addresses hosts) and returns the error.
func (f *fixture) call(name string, c *Caller, h *storage.Host) error {
	ctx := context.Background()
	target := HostTarget{Host: h.ID}
	var err error
	switch name {
	case "list_projects":
		_, err = f.svc.ListProjects.Do(ctx, c, &ListProjectsRequest{})
	case "list_hosts":
		_, err = f.svc.ListHosts.Do(ctx, c, &ListHostsRequest{Project: h.ProjectID})
	case "get_host":
		_, err = f.svc.GetHost.Do(ctx, c, &GetHostRequest{HostTarget: target})
	case "list_processes":
		_, err = f.svc.ListProcesses.Do(ctx, c, &ListProcessesRequest{HostTarget: target})
	case "fs_list":
		_, err = f.svc.FsList.Do(ctx, c, &FsListRequest{HostTarget: target, Path: "/"})
	case "fs_read":
		_, err = f.svc.FsRead.Do(ctx, c, &FsReadRequest{HostTarget: target, Path: "/etc/hostname"})
	case "exec":
		_, err = f.svc.Exec.Do(ctx, c, &ExecRequest{HostTarget: target, Command: "id"})
	default:
		panic(name)
	}
	return err
}

// allowed: authorization passed. Without an agent link the agent
// operations then fail as not configured, which is not a denial.
func allowed(err error) bool {
	k := KindOf(err)
	return err == nil || k == apierror.CodeNotConfigured
}

func TestAuthorizationMatrix(t *testing.T) {
	f := newFixture(t)
	ops := []string{"list_projects", "list_hosts", "get_host", "list_processes", "fs_list", "fs_read", "exec"}
	// role → operations allowed on a host of project A.
	want := map[string][]string{
		"viewer":       {"list_projects", "list_hosts", "get_host", "list_processes"},
		"operator":     ops,
		"admin":        ops,
		"global-admin": ops,
		"non-member":   {"list_projects"},
	}
	for role, allowedOps := range want {
		for _, op := range ops {
			err := f.call(op, f.callers[role], f.dbA)
			if got, exp := allowed(err), slices.Contains(allowedOps, op); got != exp {
				t.Errorf("%s %s: allowed=%v want %v (err %v)", role, op, got, exp, err)
			}
			if !allowed(err) {
				k := KindOf(err)
				if k != apierror.CodeForbidden && k != apierror.CodeNotFound {
					t.Errorf("%s %s: denial kind %s (%v)", role, op, k, err)
				}
			}
		}
	}
}

func TestTokenScopesLimitOperations(t *testing.T) {
	f := newFixture(t)
	c := *f.callers["operator"]
	c.Token, c.EnforceScopes, c.TokenID, c.Scopes = true, true, "tok-1", []string{"hosts:read"}
	c.Limits = &storage.TokenProjects{All: true}
	if err := f.call("get_host", &c, f.dbA); !allowed(err) {
		t.Fatalf("get_host with hosts:read: %v", err)
	}
	for _, op := range []string{"fs_list", "exec"} {
		if err := f.call(op, &c, f.dbA); KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s without scope: %v, want forbidden", op, err)
		}
	}
}

func TestHostInOtherProjectDenied(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	viewer := f.callers["viewer"]
	// Named by id: a host of B is invisible to a member of A only.
	_, err := f.svc.GetHost.Do(ctx, viewer, &GetHostRequest{HostTarget: HostTarget{Host: f.dbB.ID}})
	if KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("host of B by id: %v, want not found", err)
	}
	// Project A in the request, host of B: refused.
	_, err = f.svc.GetHost.Do(ctx, viewer, &GetHostRequest{HostTarget: HostTarget{Project: "A", HostID: f.dbB.ID}})
	if KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("A/hostB by id: %v, want not found", err)
	}
	_, err = f.svc.Exec.Do(ctx, f.callers["operator"], &ExecRequest{HostTarget: HostTarget{Project: "A", AgentID: f.dbB.AgentID}, Command: "id"})
	if KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("A/agent of B: %v, want forbidden", err)
	}
	// Project B named outright: not a member.
	_, err = f.svc.GetHost.Do(ctx, viewer, &GetHostRequest{HostTarget: HostTarget{Project: "B", Host: "db-b"}})
	if KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("B/db-b: %v, want forbidden", err)
	}
}

func TestHostnameResolution(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.callers["global-admin"]
	v, err := f.svc.GetHost.Do(ctx, admin, &GetHostRequest{HostTarget: HostTarget{Host: "db-b"}})
	if err != nil || v.ID != f.dbB.ID {
		t.Fatalf("db-b: %v %v", v, err)
	}
	_, err = f.svc.GetHost.Do(ctx, admin, &GetHostRequest{HostTarget: HostTarget{Host: "web"}})
	if KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), f.hostA.ID) || !strings.Contains(err.Error(), f.hostB.ID) {
		t.Fatalf("ambiguous web: %v", err)
	}
	v, err = f.svc.GetHost.Do(ctx, admin, &GetHostRequest{HostTarget: HostTarget{Project: "B", Host: "web"}})
	if err != nil || v.ID != f.hostB.ID {
		t.Fatalf("B/web: %v %v", v, err)
	}
	// A member of A sees only A's web: not ambiguous for them.
	v, err = f.svc.GetHost.Do(ctx, f.callers["viewer"], &GetHostRequest{HostTarget: HostTarget{Host: "WEB"}})
	if err != nil || v.ID != f.hostA.ID {
		t.Fatalf("viewer web: %v %v", v, err)
	}
	_, err = f.svc.GetHost.Do(ctx, f.callers["viewer"], &GetHostRequest{HostTarget: HostTarget{Host: "nope"}})
	if KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("nope: %v", err)
	}
}

func TestListHostsFiltersAndPages(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.callers["global-admin"]
	res, err := f.svc.ListHosts.Do(ctx, admin, &ListHostsRequest{Limit: 3})
	if err != nil || len(res.Hosts) != 3 || res.Total != 4 || res.NextCursor == "" {
		t.Fatalf("page 1: %+v %v", res, err)
	}
	res, err = f.svc.ListHosts.Do(ctx, admin, &ListHostsRequest{Limit: 3, Cursor: res.NextCursor})
	if err != nil || len(res.Hosts) != 1 || res.NextCursor != "" {
		t.Fatalf("page 2: %+v %v", res, err)
	}
	res, err = f.svc.ListHosts.Do(ctx, f.callers["viewer"], &ListHostsRequest{Query: "ag-db"}) // "g" is not hex, so no random UUID matches
	if err != nil || len(res.Hosts) != 1 || res.Hosts[0].ID != f.dbA.ID {
		t.Fatalf("viewer query db: %+v %v", res, err)
	}
	offline := false
	res, err = f.svc.ListHosts.Do(ctx, admin, &ListHostsRequest{Online: &offline})
	if err != nil || len(res.Hosts) != 0 {
		t.Fatalf("offline filter: %+v %v", res, err)
	}
	// A host waiting for approval is not online, however recently seen.
	pending, err := f.db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: "A", MachineID: "m-new", Fingerprint: "fp-new", Hostname: "new", SeenAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err = f.svc.ListHosts.Do(ctx, admin, &ListHostsRequest{Online: &offline})
	if err != nil || len(res.Hosts) != 1 || res.Hosts[0].ID != pending.ID || res.Hosts[0].Online {
		t.Fatalf("pending host: %+v %v", res, err)
	}
	if _, err := f.svc.ListHosts.Do(ctx, admin, &ListHostsRequest{Cursor: "x"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("bad cursor: %v", err)
	}
}

func TestDoWithoutCaller(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.ListProjects.Do(context.Background(), nil, nil)
	if KindOf(err) != apierror.CodeUnauthenticated {
		t.Fatalf("nil caller: %v", err)
	}
}

func TestRateLimitedOperationsDrawFromBudget(t *testing.T) {
	f := newFixture(t)
	lim := &countingLimiter{budget: 1}
	f.svc = New(Deps{DB: f.db, Limiter: lim})
	op := f.callers["operator"]
	if err := f.call("exec", op, f.dbA); KindOf(err) == apierror.CodeRateLimited {
		t.Fatalf("first exec rate limited")
	}
	err := f.call("exec", op, f.dbA)
	if KindOf(err) != apierror.CodeRateLimited || !Refused(err) {
		t.Fatalf("second exec: %v, want a rate-limit refusal", err)
	}
	if err := f.call("get_host", op, f.dbA); err != nil {
		t.Fatalf("get_host is not rate limited: %v", err)
	}
}

// REST routes carry no limiter of their own any more: the operation
// charges a REST call too, exactly once, and only once authorized.
func TestRESTCallsChargedOnceAfterAuthorization(t *testing.T) {
	f := newFixture(t)
	lim := &countingLimiter{budget: 10}
	f.svc = New(Deps{DB: f.db, Limiter: lim})
	rest := *f.callers["operator"]
	rest.Origin = OriginREST
	if err := f.call("exec", &rest, f.dbA); KindOf(err) == apierror.CodeRateLimited {
		t.Fatalf("REST exec rate limited")
	}
	if lim.calls != 1 {
		t.Fatalf("REST exec drew %d tokens, want 1", lim.calls)
	}
	viewer := *f.callers["viewer"]
	viewer.Origin = OriginREST
	denied := func(err error) bool { return Refused(err) && KindOf(err) != apierror.CodeRateLimited }
	for range 5 {
		if err := f.call("exec", &viewer, f.dbA); !denied(err) {
			t.Fatalf("viewer exec: %v, want a denial", err)
		}
	}
	if err := f.call("exec", &rest, f.dbB); !denied(err) {
		t.Fatalf("operator exec on a host of B: %v, want a denial", err)
	}
	if lim.calls != 1 {
		t.Fatalf("refused calls drew tokens: %d draws, want 1", lim.calls)
	}
	// Out of budget, a refused call is still refused for its reason.
	lim.budget = 0
	if err := f.call("exec", &viewer, f.dbA); !denied(err) {
		t.Fatalf("viewer exec, no budget: %v, want a denial", err)
	}
	if err := f.call("exec", &rest, f.dbA); KindOf(err) != apierror.CodeRateLimited {
		t.Fatalf("operator exec, no budget: %v, want rate limited", err)
	}
}

type countingLimiter struct{ budget, calls int }

func (l *countingLimiter) Allow(string) bool {
	l.calls++
	l.budget--
	return l.budget >= 0
}

func (l *countingLimiter) RetryAfter(string) time.Duration { return time.Second }

func TestErrorsMapToHTTP(t *testing.T) {
	for _, c := range apierror.Codes {
		if got := HTTPStatus(Errorf(c.Code, "x")); got != c.Status {
			t.Errorf("%s → %d, want %d", c.Code, got, c.Status)
		}
	}
	cases := map[apierror.Code]int{apierror.CodeInvalidArgument: 400, apierror.CodeForbidden: 403, apierror.CodeNotFound: 404, apierror.CodeOffline: 404,
		apierror.CodeUnsupported: 501, apierror.CodeUpstream: 502, apierror.CodeTimeout: 504, apierror.CodeRateLimited: 429, apierror.CodeInternal: 500}
	for k, want := range cases {
		if got := HTTPStatus(Errorf(k, "x")); got != want {
			t.Errorf("%s → %d, want %d", k, got, want)
		}
	}
	if HTTPStatus(context.DeadlineExceeded) != 504 || HTTPStatus(errors.New("x")) != 500 {
		t.Error("untyped errors")
	}
}

func TestTrimPartialRune(t *testing.T) {
	s := []byte("héllo")
	if got := string(clipUTF8(s, 2)); got != "h" {
		t.Fatalf("clip 2 = %q", got)
	}
	if got := string(clipUTF8(s, 3)); got != "hé" {
		t.Fatalf("clip 3 = %q", got)
	}
	bin := []byte{0xff, 0xfe, 0x00}
	if string(trimPartialRune(bin)) != string(bin) || isText(bin) {
		t.Fatal("binary data mistaken for text")
	}
}
