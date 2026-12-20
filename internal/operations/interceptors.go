package operations

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/telemetry"
)

// Limiter is a per-key token bucket (the HTTP RPC throttle).
type Limiter interface {
	Allow(key string) bool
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
			return nil, refuse(Errorf(KindInvalidArgument, "missing request"))
		}
		if err := s.authorize(ctx, c); err != nil {
			return nil, refuse(err)
		}
		return next(ctx, c)
	}
}

func (s *Service) authorize(ctx context.Context, c *Call) error {
	sc := c.Request.scope()
	action := c.Spec.Action
	p := &c.Caller.Principal
	if err := authz.CheckScope(p, action); err != nil {
		return fromAuthz(err)
	}
	switch {
	case sc.Host != nil:
		if err := s.scopeHost(ctx, c, sc); err != nil {
			return err
		}
	case sc.Transfer != "":
		if err := s.scopeTransfer(ctx, c, sc); err != nil {
			return err
		}
	case sc.Project != "":
		c.Resource = authz.Resource{ProjectID: sc.Project}
	case sc.Global:
		c.Resource = authz.Resource{Global: true}
	case sc.AllProjects:
		ids, err := s.authz.VisibleProjects(ctx, p, action)
		if err != nil {
			return fromAuthz(err)
		}
		c.Projects = ids
		return nil
	}
	if err := s.authz.Authorize(ctx, p, action, c.Resource); err != nil {
		return fromAuthz(err)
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
		err := s.authz.Authorize(ctx, &c.Caller.Principal, c.Spec.Action, authz.Resource{ProjectID: project, Path: sc.Path})
		if err != nil {
			return fromAuthz(err)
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

// scopeTransfer resolves a transfer-scoped request into c.Transfer and
// c.Resource. The project is authorized before the lookup, so a
// caller without access learns nothing about its transfers; authz
// then checks the transfer belongs to the project.
func (s *Service) scopeTransfer(ctx context.Context, c *Call, sc Scope) error {
	project := authz.Resource{ProjectID: sc.Project}
	if err := s.authz.Authorize(ctx, &c.Caller.Principal, c.Spec.Action, project); err != nil {
		return fromAuthz(err)
	}
	ft, err := s.transferByID(ctx, sc.Transfer)
	if err != nil {
		return err
	}
	c.Transfer = ft
	project.Owned = []authz.Owned{{Kind: "transfer", ID: ft.ID, ProjectID: ft.ProjectID}}
	c.Resource = project
	return nil
}

// rateLimitInterceptor draws from the caller's RPC budget for
// operations that declare RateLimited. REST calls are skipped: their
// routes still carry RBAC.RequireRPCRateLimit, which charges the same
// bucket, until the HTTP middleware is retired (#441).
func (s *Service) rateLimitInterceptor(next Handler) Handler {
	return func(ctx context.Context, c *Call) (any, error) {
		if c.Spec.RateLimited && s.limiter != nil && c.Caller.Origin != OriginREST {
			if !s.limiter.Allow(c.Caller.rateKey()) {
				return nil, Errorf(KindRateLimited, "rpc rate limit exceeded — slow down")
			}
		}
		return next(ctx, c)
	}
}

// auditInterceptor writes the operation's activity row.
func auditInterceptor(next Handler) Handler {
	return func(ctx context.Context, c *Call) (any, error) {
		out, err := next(ctx, c)
		a := c.Spec.Audit
		if a == nil || (a.Reads && !c.Caller.Origin.auditsReads()) || (a.FailuresOnly && err == nil) {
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
		ActorIP:    c.Caller.IP,
		ActorUA:    c.Caller.UserAgent,
		RequestID:  c.Caller.RequestID,
		ActorUser:  c.Caller.UserID,
		ActorType:  storage.ActorTypeUser,
		Outcome:    storage.OutcomeSuccess,
	}
	if c.Caller.Token {
		in.ActorType = storage.ActorTypeAPIToken
		in.ActorTokenID = c.Caller.TokenID
	}
	if pid := c.Resource.ProjectID; pid != "" {
		in.ProjectID = &pid
	}
	if c.Host != nil {
		in.TargetType, in.TargetID = "agent", c.Host.AgentID
	}
	if err != nil {
		in.Outcome = storage.OutcomeError
		in.Error = err.Error()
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
