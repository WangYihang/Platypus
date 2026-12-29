package operations

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/telemetry"
)

// Limiter is a per-key token bucket (the HTTP RPC throttle).
type Limiter interface {
	Allow(key string) bool
	// RetryAfter is how long until Allow would let key through.
	RetryAfter(key string) time.Duration
}

// defaultChain is the fixed chain every operation runs through, outer
// to inner. It is the same for every operation and every transport.
func (s *Service) defaultChain() []Interceptor {
	return []Interceptor{
		{Name: "trace", Wrap: traceInterceptor},
		// Audit sits outside authorize so refused calls (denied, rate
		// limited) are recorded too.
		{Name: "audit", Wrap: auditInterceptor},
		{Name: authorizeName, Wrap: s.authorizeInterceptor},
		{Name: "rate_limit", Wrap: s.rateLimitInterceptor},
	}
}

// ChainNames lists the interceptors in the order they run.
func (s *Service) ChainNames() []string {
	out := make([]string, 0, len(s.chain))
	for _, ic := range s.chain {
		out = append(out, ic.Name)
	}
	return out
}

// traceInterceptor opens a span and logs one line per call.
func traceInterceptor(next Handler) Handler {
	return func(ctx context.Context, c *Call) (any, error) {
		ctx, span := telemetry.Tracer().Start(ctx, "operation "+c.Spec.Name)
		defer span.End()
		span.SetAttributes(
			attribute.String("operation.name", c.Spec.Name),
			attribute.String("operation.origin", string(c.Caller.Origin)),
		)
		out, err := next(ctx, c)
		err = typed(err)
		fields := []any{
			"operation", c.Spec.Name,
			"origin", string(c.Caller.Origin),
			"user_id", c.Caller.UserID,
			"elapsed_ms", time.Since(c.Start).Milliseconds(),
		}
		if c.Host != nil {
			fields = append(fields, "host_id", c.Host.ID, "agent_id", c.Host.AgentID)
		}
		if err != nil {
			span.SetStatus(codes.Error, err.Error())
			// The answer does not say why the server failed; the log does.
			if e := (*Error)(nil); errors.As(err, &e) && e.Kind == apierror.CodeInternal && e.Err != nil {
				fields = append(fields, "cause", e.Err.Error())
			}
			log.L.InfoContext(ctx, "operation.error", append(fields, "kind", KindOf(err).String(), "error", err.Error())...)
		} else {
			log.L.DebugContext(ctx, "operation.ok", fields...)
		}
		return out, err
	}
}

// authorizeInterceptor resolves the request's Scope into a resource
// and asks authz. Nothing below it runs on a denial.
func (s *Service) authorizeInterceptor(next Handler) Handler {
	return func(ctx context.Context, c *Call) (any, error) {
		if c.Request == nil {
			return nil, refuse(Errorf(apierror.CodeInvalidArgument, "missing request"))
		}
		if err := s.authorize(ctx, c); err != nil {
			s.nameUser(ctx, c)
			return nil, refuse(err)
		}
		return next(ctx, c)
	}
}

// nameUser makes the user whom a refused call is about the target of its
// activity row. An operation that runs does that itself.
func (s *Service) nameUser(ctx context.Context, c *Call) {
	g := c.Request.scope().Grants
	if c.Spec.Audit == nil || g == nil || g.UserRole == "" {
		return
	}
	c.setTarget("user", g.UserRole, "")
	if u, err := s.db.Users().GetByID(ctx, g.UserRole); err == nil {
		c.setTarget("user", u.ID, u.Username)
	}
}

// authorize decides whether the call may run, and sets c.As. An operation that
// does not say how it works as a user of the host is refused.
func (s *Service) authorize(ctx context.Context, c *Call) error {
	if c.Caller.ForTerminals() && !c.Spec.ForTerminals {
		return Errorf(apierror.CodeForbidden, "this is a sign-in for terminals only")
	}
	err := s.authorizeScope(ctx, c)
	if name := c.hostAs().Name(); name != "" && c.Spec.HostUser != HostUserNoHost {
		c.setMeta("host_user", name)
	}
	if err != nil {
		return err
	}
	if err := c.takesHostUser(); err != nil {
		return err
	}
	return c.takesLimit()
}

// takesLimit refuses a caller with a limit to chosen hosts what does not say
// that it works for them.
func (c *Call) takesLimit() error {
	if !c.reach.Limited() {
		return nil
	}
	switch c.Spec.Reach {
	case ReachNoHosts, ReachFiltered:
		return nil
	case ReachHost:
		// authz has decided about each host that the resource names.
		if len(c.Resource.Hosts) > 0 || slices.ContainsFunc(c.Resource.Owned, func(o authz.Owned) bool { return len(o.HostIDs) > 0 }) {
			return nil
		}
	}
	return fromAuthz(authz.NotForChosenHosts())
}

// takesHostUser refuses a caller with a user of the hosts what does not say
// that it works for them.
func (c *Call) takesHostUser() error {
	if c.As.Name() != "" && c.Spec.HostUser == HostUserRefused {
		return fromAuthz(authz.NotAsHostUser(c.As))
	}
	return nil
}

func (s *Service) authorizeScope(ctx context.Context, c *Call) error {
	sc := c.Request.scope()
	action := c.Spec.Action
	p := &c.Caller.Principal
	if sc.Plugin != nil {
		describePluginCall(c, sc.Plugin)
	}
	if sc.BulkTask != "" {
		return s.authorizeBulkTask(ctx, c, sc)
	}
	if err := s.authz.CheckScope(p, action); err != nil {
		return fromAuthz(err)
	}
	if sc.AllProjects && !sc.lookedUp() && !sc.Server && sc.Project == "" && !sc.Global {
		ids, err := s.authz.VisibleProjects(ctx, p, action)
		if err != nil {
			return fromAuthz(err)
		}
		c.Projects = ids
		if c.reach, err = s.authz.Reach(ctx, p); err != nil {
			return &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
		}
		return nil
	}
	if err := s.resolveScope(ctx, c, sc); err != nil {
		return err
	}
	if err := s.authorizeResource(ctx, c, sc.Grants); err != nil || sc.Plugin == nil {
		return err
	}
	return s.authorizePluginCall(ctx, c, sc.Plugin)
}

// lookedUp reports whether the scope names something resolveScope
// looks up (a host, agents, a transfer or another object).
func (sc Scope) lookedUp() bool {
	return sc.Host != nil || sc.Bulk || sc.Transfer != "" || sc.Object != nil || sc.Personal != nil || sc.OwnAgent != ""
}

// resolveScope turns the request's scope into c.Resource, looking up
// what it names.
func (s *Service) resolveScope(ctx context.Context, c *Call, sc Scope) error {
	switch {
	case sc.Host != nil:
		return s.scopeHost(ctx, c, sc)
	case sc.Bulk:
		return s.scopeAgents(ctx, c, sc)
	case sc.Transfer != "":
		return s.scopeTransfer(ctx, c, sc)
	case sc.Object != nil:
		return s.scopeObject(ctx, c, sc)
	case sc.Personal != nil:
		return s.scopePersonal(ctx, c, sc)
	case sc.OwnAgent != "":
		return s.scopeOwnAgent(ctx, c, sc)
	case sc.Server:
		c.Resource = authz.Resource{Server: true, ProjectID: sc.Project, Session: sc.Session}
	case sc.Project != "":
		c.Resource = authz.Resource{ProjectID: sc.Project, Session: sc.Session}
	case sc.Global:
		c.Resource = authz.Resource{Global: true}
	}
	return nil
}

// authorizeResource checks c.Resource, with the permissions the
// request hands out (if any) added to it.
func (s *Service) authorizeResource(ctx context.Context, c *Call, ref *GrantRef) error {
	if ref != nil {
		if err := s.resolveGrants(ctx, &c.Resource, ref); err != nil {
			return err
		}
	}
	may, err := s.authz.Authorize(ctx, &c.Caller.Principal, c.Spec.Action, c.Resource)
	if err != nil {
		return fromAuthz(err)
	}
	c.As, c.reach = may.As, may.Hosts
	return nil
}

// authorizeProject checks res, which names no host or object yet, before these
// are looked up. An operation that is refused to a caller with a limit to chosen
// hosts is refused here, so that it does not tell what is there.
func (s *Service) authorizeProject(ctx context.Context, c *Call, res authz.Resource) error {
	may, err := s.authz.Authorize(ctx, &c.Caller.Principal, c.Spec.Action, res)
	if err != nil {
		return fromAuthz(err)
	}
	if c.Spec.Reach == ReachRefused && may.Hosts.Limited() {
		return fromAuthz(authz.NotForChosenHosts())
	}
	return nil
}

// scopeHost resolves a host-scoped request into c.Host and c.Resource.
// A project named in the request is authorized before the host lookup,
// so a caller without access learns nothing about its hosts.
func (s *Service) scopeHost(ctx context.Context, c *Call, sc Scope) error {
	project := sc.Host.Project
	if project == "" {
		project = sc.Project
	}
	if project != "" {
		// Set before the check so a denial's audit row names the project.
		c.Resource = authz.Resource{ProjectID: project, Path: sc.Path}
		if err := s.authorizeProject(ctx, c, c.Resource); err != nil {
			return err
		}
	}
	host, err := s.resolveHost(ctx, c, sc.Host, project)
	if err != nil {
		return err
	}
	if project == "" {
		project = host.ProjectID
	}
	c.Host = host
	c.Resource = authz.Resource{
		ProjectID: project,
		Hosts:     []authz.Host{{ID: host.ID, ProjectID: host.ProjectID, AgentID: host.AgentID}},
		Path:      sc.Path,
	}
	return nil
}

// scopeAgents resolves the agents of a bulk request into c.Hosts and
// c.Resource. The project is authorized first, so that a caller without access
// learns nothing about its hosts. The first agent that is unknown or elsewhere
// ends it: as a host of no project, which authz refuses by name.
func (s *Service) scopeAgents(ctx context.Context, c *Call, sc Scope) error {
	res := authz.Resource{ProjectID: sc.Project, NameHosts: true}
	if err := s.authorizeProject(ctx, c, res); err != nil {
		return err
	}
	// Refuse an oversized list before looking up each of its agents.
	if n := countDistinct(sc.Agents); n > MaxBulkAgents {
		return tooManyAgents(n)
	}
	for _, id := range sc.Agents {
		if id == "" {
			return Errorf(apierror.CodeInvalidArgument, "agent_ids contains empty entry")
		}
		h, err := s.db.Hosts().GetByAgentID(ctx, id)
		h, err = s.reachable(ctx, c, h, err)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			res.Hosts = append(res.Hosts, authz.Host{AgentID: id})
		case err != nil:
			return &Error{Kind: apierror.CodeInternal, Msg: "agent lookup", Err: err}
		default:
			c.Hosts = append(c.Hosts, h)
			res.Hosts = append(res.Hosts, authz.Host{ID: h.ID, ProjectID: h.ProjectID, AgentID: h.AgentID})
		}
		if last := res.Hosts[len(res.Hosts)-1]; last.ProjectID != sc.Project {
			break
		}
	}
	c.Resource = res
	return nil
}

// scopeTransfer resolves a transfer-scoped request into c.Transfer and
// c.Resource. The project is authorized before the lookup, so a
// caller without access learns nothing about its transfers; authz
// then checks the transfer belongs to the project.
func (s *Service) scopeTransfer(ctx context.Context, c *Call, sc Scope) error {
	project := authz.Resource{ProjectID: sc.Project}
	if err := s.authorizeProject(ctx, c, project); err != nil {
		return err
	}
	ft, err := s.transferByID(ctx, sc.Transfer)
	if err != nil {
		return err
	}
	c.Transfer = ft
	project.Owned = []authz.Owned{{Kind: "transfer", ID: ft.ID, ProjectID: ft.ProjectID, HostIDs: hostIDs(ft.HostID)}}
	c.Resource = project
	return nil
}

// scopeObject resolves a request naming a project-owned object into
// c.Object and c.Resource, the way scopeTransfer does for transfers:
// project first, then the lookup, then authz's ownership check.
func (s *Service) scopeObject(ctx context.Context, c *Call, sc Scope) error {
	project := authz.Resource{ProjectID: sc.Project}
	if err := s.authorizeProject(ctx, c, project); err != nil {
		return err
	}
	owner, obj, err := s.objectByID(ctx, sc.Object)
	if err != nil {
		return err
	}
	c.Object = obj
	owned := authz.Owned{Kind: sc.Object.Kind, ID: sc.Object.ID, ProjectID: owner}
	if err := s.hostsOfObject(ctx, obj, &owned); err != nil {
		return err
	}
	project.Owned = []authz.Owned{owned}
	c.Resource = project
	return nil
}

// authorizeBulkTask resolves a request naming a bulk task into c.Object
// and authorizes it for what the task does: whoever may run commands
// here may read, cancel and retry them, whoever started them. A
// task that is not in the project, or of a kind this server does not
// know, is not found for a caller with the operation's own permission. So is one
// without a host that the caller may see, whatever it does.
func (s *Service) authorizeBulkTask(ctx context.Context, c *Call, sc Scope) error {
	c.Resource = authz.Resource{ProjectID: sc.Project}
	t, err := s.findBulkTask(ctx, storage.AllHosts(), sc.BulkTask)
	if err != nil {
		return err
	}
	action, found := c.Spec.Action, false
	if t != nil && t.ProjectID == sc.Project {
		if kind, ok := s.bulk.kinds[t.Kind]; ok {
			action, found = kind.action, true
		}
	}
	may, err := s.accessInProject(ctx, c.Caller, action, sc.Project)
	if err != nil {
		if found && s.hidesTask(ctx, c, sc) {
			return errNoBulkTask()
		}
		return fromAuthz(err)
	}
	c.As, c.reach = may.As, may.Hosts
	if c.Spec.Reach == ReachRefused {
		if err := c.takesLimit(); err != nil {
			return err
		}
	}
	if found {
		return s.setBulkTask(ctx, c, t, action)
	}
	return noBulkTaskFor(c)
}

// setBulkTask makes t the object of c as far as the caller sees it.
func (s *Service) setBulkTask(ctx context.Context, c *Call, t *storage.BulkTask, action authz.Action) error {
	if c.reach.Limited() {
		var err error
		if t, err = s.findBulkTask(ctx, c.visible(), t.ID); err != nil {
			return err
		}
		if t == nil {
			return noBulkTaskFor(c)
		}
	}
	c.Object, c.taskAction = t, action
	return nil
}

// findBulkTask is the task as somebody with reach sees it, nil if there is none.
func (s *Service) findBulkTask(ctx context.Context, reach storage.HostReach, id string) (*storage.BulkTask, error) {
	t, err := s.db.BulkTasks().Get(ctx, reach, id)
	if t == nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "task lookup", Err: err}
	}
	return t, nil
}

func noBulkTaskFor(c *Call) error {
	if err := c.takesHostUser(); err != nil {
		return err
	}
	return errNoBulkTask()
}

func errNoBulkTask() error { return Errorf(apierror.CodeNotFound, "task not found") }

// hidesTask says that c's caller, who may not do what the task does, may not
// know of it either: a refusal would tell them what it is.
func (s *Service) hidesTask(ctx context.Context, c *Call, sc Scope) bool {
	own, err := s.accessInProject(ctx, c.Caller, c.Spec.Action, sc.Project)
	if err != nil || !own.Hosts.Limited() {
		return false
	}
	seen, err := s.db.BulkTasks().Shows(ctx, own.Hosts, sc.BulkTask)
	return err != nil || !seen
}

// mayInProject is nil when caller may do action in the project, within
// the scopes of its token.
func (s *Service) mayInProject(ctx context.Context, caller *Caller, action authz.Action, projectID string) error {
	_, err := s.accessInProject(ctx, caller, action, projectID)
	return err
}

// accessInProject is mayInProject with as whom the caller does it on a host,
// and on which.
func (s *Service) accessInProject(ctx context.Context, caller *Caller, action authz.Action, projectID string) (authz.Access, error) {
	if err := s.authz.CheckScope(&caller.Principal, action); err != nil {
		return authz.Access{}, err
	}
	return s.authz.Authorize(ctx, &caller.Principal, action, authz.Resource{ProjectID: projectID})
}

// scopePersonal resolves a request naming a personal object into
// c.Object and c.Resource; authz checks the caller owns it.
func (s *Service) scopePersonal(ctx context.Context, c *Call, sc Scope) error {
	owner, obj, err := s.personalByID(ctx, sc.Personal)
	if err != nil {
		return err
	}
	c.Object = obj
	c.Resource = authz.Resource{Personal: []authz.Personal{{Kind: sc.Personal.Kind, ID: sc.Personal.ID, UserID: owner}}}
	return nil
}

// scopeOwnAgent resolves an agent caller's own host: none (an
// agent that enrolls now) leaves the project alone in c.Resource.
func (s *Service) scopeOwnAgent(ctx context.Context, c *Call, sc Scope) error {
	c.Resource = authz.Resource{ProjectID: sc.Project}
	if s.db == nil {
		return nil
	}
	h, err := s.db.Hosts().GetByAgentID(ctx, sc.OwnAgent)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return nil
	case err != nil:
		return &Error{Kind: apierror.CodeInternal, Msg: "host lookup failed", Err: err}
	}
	c.Host = h
	c.Resource.Hosts = []authz.Host{{ID: h.ID, ProjectID: h.ProjectID, AgentID: h.AgentID}}
	return nil
}

// rateLimitInterceptor takes one token of the caller's RPC budget for an
// operation with RateLimited, whatever the transport. It comes after
// authorize, so a refused call costs nothing.
func (s *Service) rateLimitInterceptor(next Handler) Handler {
	return func(ctx context.Context, c *Call) (any, error) {
		if key := c.Caller.rateKey(); c.Spec.RateLimited && s.limiter != nil && !s.limiter.Allow(key) {
			err := Errorf(apierror.CodeRateLimited, "rpc rate limit exceeded — slow down")
			err.RetryAfter = s.limiter.RetryAfter(key)
			return nil, refuse(err)
		}
		return next(ctx, c)
	}
}

// auditInterceptor writes the operation's activity row.
func auditInterceptor(next Handler) Handler {
	return func(ctx context.Context, c *Call) (any, error) {
		out, err := next(ctx, c)
		a := c.Spec.Audit
		if a == nil || c.noAudit && len(c.tells) == 0 || (a.Reads && !c.Caller.Origin.auditsReads()) || (a.FailuresOnly && err == nil) {
			return out, err
		}
		activity.Record(auditRow(c, err))
		return out, err
	}
}

func auditRow(c *Call, err error) activity.Input {
	dur := time.Since(c.Start).Milliseconds()
	in := activity.Input{
		Category:   c.Spec.Audit.Category,
		Action:     c.Spec.Audit.Action,
		DurationMs: &dur,
		At:         c.Start.UTC(),
		Outcome:    storage.OutcomeSuccess,
		Tells:      c.tells,
	}
	if c.action != "" {
		in.Action = c.action
	}
	if c.category != "" {
		in.Category = c.category
	}
	setActor(&in, c.Caller)
	if c.actorUser != "" {
		in.ActorUser, in.ActorType = c.actorUser, storage.ActorTypeUser
	}
	if pid := auditProject(c); pid != "" {
		in.ProjectID = &pid
	}
	setAuditTarget(&in, c)
	if c.failed {
		in.Outcome = storage.OutcomeError
	}
	if err != nil {
		in.Outcome = storage.OutcomeError
		if k := HTTPStatus(err); k == http.StatusForbidden || k == http.StatusUnauthorized {
			in.Outcome = storage.OutcomeDenied
		}
		in.Error = err.Error()
	}
	if c.outcome != "" {
		in.Outcome, in.Error = c.outcome, c.auditErr
	}
	if c.fullCommand != "" {
		in.FullCommand, in.Error = c.fullCommand, TruncateForAudit(in.Error, shortTextBytes)
		c.shortenAgentError()
	}
	if c.Caller.Origin != OriginREST {
		c.setMeta("origin", string(c.Caller.Origin))
		if c.Caller.Client != "" {
			c.setMeta("client", c.Caller.Client)
		}
	}
	if c.Meta != nil {
		in.Meta = c.Meta
	}
	return in
}

// auditProject is the project a row belongs to: the authorized one,
// or for a refused call the one the request named, so the project's
// log shows attempts on it that were turned away.
func auditProject(c *Call) string {
	if c.project != "" {
		return c.project
	}
	if c.Resource.ProjectID != "" || c.Request == nil {
		return c.Resource.ProjectID
	}
	sc := c.Request.scope()
	if sc.Host != nil && sc.Host.Project != "" {
		return sc.Host.Project
	}
	return sc.Project
}

// setActor fills the row's actor and request fields from caller.
func setActor(in *activity.Input, caller *Caller) {
	in.ActorIP, in.ActorUA, in.RequestID = caller.IP, caller.UserAgent, caller.RequestID
	in.ActorUser, in.ActorType = caller.UserID, storage.ActorTypeUser
	switch {
	case caller.Grant != nil:
		in.ActorUser = caller.Grant.MadeBy
	case caller.Agent != nil:
		in.ActorUser, in.ActorType = caller.Agent.AgentID, storage.ActorTypeAgent
	case caller.Token:
		in.ActorType = storage.ActorTypeAPIToken
		in.ActorTokenID = caller.TokenID
	case caller.UserID == "":
		in.ActorType = storage.ActorTypeAnonymous
	}
}

// setAuditTarget fills the row's target as the operation's AuditSpec
// asks.
func setAuditTarget(in *activity.Input, c *Call) {
	if t := c.target; t != nil {
		in.TargetType, in.TargetID, in.TargetLabel = t.typ, t.id, t.label
		return
	}
	switch c.Spec.Audit.Target {
	case TargetHost:
		if c.Host != nil {
			in.TargetType, in.TargetID, in.TargetLabel = "host", c.Host.ID, c.Host.ID
		}
	case TargetProject:
		if pid := c.Resource.ProjectID; pid != "" {
			in.TargetType, in.TargetID = "project", pid
		}
	default:
		if c.Host != nil {
			in.TargetType, in.TargetID = "agent", c.Host.AgentID
		}
	}
}

// countDistinct is the number of distinct entries of ids.
func countDistinct(ids []string) int {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		seen[id] = struct{}{}
	}
	return len(seen)
}
