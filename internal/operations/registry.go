package operations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// SideEffect classifies what an operation does to the world. MCP maps
// it to tool annotations (readOnlyHint / destructiveHint).
type SideEffect int

// Side-effect classes.
const (
	// ReadOnly changes nothing.
	ReadOnly SideEffect = iota
	// Additive changes state but destroys nothing (create, upload).
	Additive
	// Destructive may change or destroy anything (exec, delete).
	Destructive
)

// AuditSpec is the activity row an operation writes.
type AuditSpec struct {
	Category string
	Action   string
	// Reads marks a metadata read: recorded only for origins that
	// audit reads (see Origin.auditsReads).
	Reads bool
	// FailuresOnly records refused and failed calls only. For the
	// operations that open a file transfer, whose outcome the
	// transfer's own activity row records when it finishes.
	FailuresOnly bool
	// Target names the row's target: TargetAgent (the default: the
	// resolved host's agent, if any), TargetHost (the host itself) or
	// TargetProject (the project the call acted on).
	Target AuditTarget
}

// AuditTarget is what an activity row names as its target.
type AuditTarget int

// Audit targets.
const (
	TargetAgent AuditTarget = iota
	TargetHost
	TargetProject
)

// Spec declares an operation. Every field but RateLimited and Audit is
// required; define panics otherwise.
type Spec struct {
	// Name is the operation's stable identifier, also its MCP tool
	// name: lower_snake_case.
	Name string
	// Action is the permission the caller needs on the resolved
	// resource. Required: there is no unauthorized operation.
	Action     authz.Action
	SideEffect SideEffect
	// HostUser says what the operation does for a caller whose role names a
	// user of the hosts. Without it the call is refused.
	HostUser HostUserRule
	// Reach says what the operation does for a caller who sees only some of the
	// hosts of a project. Required.
	Reach ReachRule
	// ForTerminals: a command line that is signed in for terminals only may call
	// it (authz.Principal.ForTerminals). Any other operation refuses that one.
	ForTerminals bool
	// RateLimited draws one token from the caller's RPC budget.
	RateLimited bool
	// Audit, when set, records one activity row per call.
	Audit *AuditSpec
}

// HostUserRule is what an operation does for a caller whose role names a user
// of the hosts, if its Action works with the rights of the agent there
// (docs/design/run-as-user.md).
type HostUserRule int

// Rules for a user of the hosts.
const (
	// HostUserRefused is the default: whoever adds an operation has to decide.
	HostUserRefused HostUserRule = iota
	// HostUserNoHost is for what only reads or writes the database.
	HostUserNoHost
	// HostUserReport is for what the agent does by itself for everybody, and
	// the caller cannot say what to run or open: inventory, reports, and a
	// connection that any user of the host could make.
	HostUserReport
	// HostUserRuns is for what runs programs or uses files on a host: as that
	// user.
	// The operation passes Call.hostAs to every call to an agent, and the agent
	// refuses what it cannot do as a user.
	HostUserRuns
)

// on is as whom to call an agent for somebody who works as h.
func (r HostUserRule) on(h authz.HostUser) authz.HostUser {
	if r == HostUserReport && h.Decided() {
		return authz.AsAgent()
	}
	return h
}

// ReachRule is what an operation does for a caller with a limit to chosen hosts
// (docs/design/access-by-tag.md).
type ReachRule int

// Rules for a limit to chosen hosts. There is no default.
const (
	_ ReachRule = iota
	// ReachHost is for what is about the hosts, or the object of a host, that
	// the request names: authz decides about those.
	ReachHost
	// ReachFiltered is for what shows, counts or changes only what Call.visible
	// reaches. An operation that says this and does not ask is refused.
	ReachFiltered
	// ReachNoHosts is for what gives away nothing about any host.
	ReachNoHosts
	// ReachRefused is for what is about all hosts.
	ReachRefused
)

// visible is which hosts the caller may know of.
func (c *Call) visible() storage.HostReach {
	c.askedReach = true
	return c.reach
}

// hostAs is as whom c calls an agent.
func (c *Call) hostAs() authz.HostUser { return c.Spec.HostUser.on(c.As) }

// Scope is the resource an operation acts on, as the request names
// it. The authorize interceptor turns it into an authz.Resource.
type Scope struct {
	// Project is the project id, when the request names one.
	Project string
	// Host is the target host, for operations on one host.
	Host *HostTarget
	// AllProjects: the operation spans every project the caller may
	// act on; the interceptor fills Call.Projects with them.
	AllProjects bool
	// Global: the operation acts on a server-wide resource that spans
	// every project, unfiltered (authz.Resource.Global).
	Global bool
	// Transfer is a file transfer id in Project; the interceptor
	// resolves it into Call.Transfer and authz checks it belongs to
	// Project.
	Transfer string
	// Path is the file path a host-scoped read names, for grants bound
	// to one path.
	Path string
	// Agents are the agent ids of a bulk operation in Project; the
	// interceptor resolves them into Call.Hosts, in order, and authz
	// checks every one belongs to Project.
	Agents []string
	// Bulk marks a request whose Agents must be resolved and
	// authorized (even when the list is empty: the operation then
	// rejects it, after the project check).
	Bulk bool
	// Object is another project-owned object in Project (a resumable
	// job or schedule, a secret); the interceptor resolves it into
	// Call.Object and authz checks it belongs to Project.
	Object *ObjectRef
	// BulkTask is a bulk task in Project; the interceptor resolves it
	// into Call.Object. The caller needs the permission of what the task
	// does (bulkKind.action) in place of the operation's Action.
	BulkTask string
	// Server: the operation needs a server permission, held by the
	// caller's global role (authz.Resource.Server). Project, when set
	// too, only names the project the call is about.
	Server bool
	// Session: a token may not do it (authz.Resource.Session).
	Session bool
	// Grants name what the call hands out or acts over; the caller
	// must hold all of it (authz.Resource.Grants).
	Grants *GrantRef
	// Plugin is the plugin method the request calls generically; the
	// caller needs what that method needs too (plugin_calls.go).
	Plugin *PluginRef
	// Personal is an object of one user (a browser session, a personal
	// access token); the interceptor resolves it into Call.Object and
	// authz checks it is the caller's own.
	Personal *ObjectRef
	// OwnAgent is the agent id of an agent caller acting on its own
	// host in Project; the interceptor resolves the host, if there is
	// one yet, into Call.Host and authz checks it is the agent's.
	OwnAgent string
}

// GrantRef names what an operation gives or acts over: a role, the role of a
// user or a project member, or permissions with the user of the hosts that
// they work as. The authorize interceptor resolves
// it into permissions. One that does not exist adds none, and the operation
// rejects the request itself.
type GrantRef struct {
	Role string
	// Ends is until when Role is given in the project, zero for never; nil
	// leaves the end that the member has.
	Ends       *time.Time
	UserRole   string // a user id: that user's global role
	MemberRole string // a user id: that user's role in the call's project
	EditedRole string // a role slug: that role's current permissions, also wherever a member has it
	// UserProjects is a user id: that user's role in each project they
	// are a member of. For a change that takes over or removes the user.
	UserProjects string
	Permissions  []string
	// HostUser is the one a role gets; nil when an edit does not change it.
	HostUser *string
}

// ObjectRef names a project-owned object by kind and id. Kinds are the
// ones objectByID resolves.
type ObjectRef struct {
	Kind string
	ID   string
}

// Scoped is implemented by every request type: it names the resource
// the operation acts on, so authorization needs no per-operation code.
type Scoped interface {
	scope() Scope
}

// Call is one invocation travelling down the interceptor chain.
type Call struct {
	Spec    *Spec
	Caller  *Caller
	Request Scoped
	// Set by the authorize interceptor.
	Resource authz.Resource
	// As is as whom the call works on hosts; decided only if the Action is a
	// permission.
	As authz.HostUser
	// reach is which hosts the caller may know of; Run asks visible.
	reach      storage.HostReach
	askedReach bool
	Host       *storage.Host
	Hosts      []*storage.Host
	Transfer   *storage.FileTransfer
	Projects   []string
	// Object is the resolved Scope.Object (*storage.ResumableJob,
	// *storage.ResumableJobSchedule, *storage.TerminalRecording) or
	// Scope.BulkTask (*storage.BulkTask).
	Object any
	// taskAction is what the bulk task of Scope.BulkTask needs.
	taskAction authz.Action
	// alsoNeeds, which Run adds to, is asked again with the operation's own
	// right when it writes (checkWrites).
	alsoNeeds []need
	// tagKey, which Run sets, is the key of the tag that the call writes, see
	// writesTag.
	tagKey string
	// rightsUsed, when Run sets it, says that the call has written and may
	// finish, although that changed the caller's own rights.
	rightsUsed bool
	// Meta is the activity row's meta; Run adds to it.
	Meta map[string]any
	// confirmedWith is set by confirmed.
	confirmedWith string
	// fullCommand is set by keepCommand.
	fullCommand string
	// project, when Run sets it, is the activity row's project in
	// place of the authorized one (a project it just created).
	project string
	// action, when Run sets it, is the activity row's action in place
	// of AuditSpec.Action (an update whose action names the change).
	action string
	// category, when set, is the activity row's category in place of
	// AuditSpec.Category.
	category string
	Start    time.Time
	// target, when Run sets it, is the activity row's target in place
	// of the one AuditSpec.Target derives.
	target *auditTargetRow
	// failed, when Run sets it, records a call that returned a result
	// as failed (e.g. a fan-out whose every reply is an error).
	failed bool
	// actorUser, when Run sets it, is the activity row's user in place
	// of the caller's (a login: the user who just signed in).
	actorUser string
	// outcome and auditErr, when Run sets them, are the activity row's
	// outcome and error in place of the ones derived from the result
	// (a login refused for a bad password is denied, and says why).
	outcome, auditErr string
	// noAudit, when Run sets it, writes no activity row for the call
	// (a routine answer such as a renewal asked for too early).
	noAudit bool
	// tells are added by tell.
	tells []storage.AccountEvent
	// strictMasking treats every inventory policy as inventory.StrictPolicy
	// does, for a document that leaves the server.
	strictMasking bool
}

// auditTargetRow is an activity row's target.
type auditTargetRow struct{ typ, id, label string }

func (c *Call) setMeta(k string, v any) {
	if c.Meta == nil {
		c.Meta = map[string]any{}
	}
	c.Meta[k] = v
}

// setChange records which entries of a list a change added and removed, as
// added and removed after prefix.
func (c *Call) setChange(prefix string, before, after []string) {
	added, removed := listChanges(before, after)
	if len(added) > 0 {
		c.setMeta(prefix+"added", added)
	}
	if len(removed) > 0 {
		c.setMeta(prefix+"removed", removed)
	}
}

// listChanges are the entries that only after, and only before has.
func listChanges(before, after []string) (added, removed []string) {
	added = slices.DeleteFunc(slices.Clone(after), func(s string) bool { return slices.Contains(before, s) })
	removed = slices.DeleteFunc(slices.Clone(before), func(s string) bool { return slices.Contains(after, s) })
	return added, removed
}

// setAction names the activity row's action.
func (c *Call) setAction(a string) { c.action = a }

// setProject names the activity row's project.
func (c *Call) setProject(pid string) { c.project = pid }

// skipAudit writes no activity row for the call.
func (c *Call) skipAudit() { c.noAudit = true }

// setFailed records the call as failed in its activity row although it
// returns a result.
func (c *Call) setFailed() { c.failed = true }

// setActorUser names the user the activity row is by.
func (c *Call) setActorUser(userID string) { c.actorUser = userID }

// setOutcome sets the activity row's outcome and error.
func (c *Call) setOutcome(outcome, msg string) { c.outcome, c.auditErr = outcome, msg }

// setTarget names the activity row's target.
func (c *Call) setTarget(typ, id, label string) {
	c.target = &auditTargetRow{typ: typ, id: id, label: label}
}

// Handler runs a call.
type Handler func(ctx context.Context, c *Call) (any, error)

// Interceptor is one named link of the chain.
type Interceptor struct {
	Name string
	Wrap func(next Handler) Handler
}

// authorizeName is the interceptor buildChain insists on.
const authorizeName = "authorize"

// buildChain wraps final in interceptors, the first one outermost.
// It panics when the authorize interceptor is missing: an operation
// cannot run without authorization.
func buildChain(interceptors []Interceptor, final Handler) Handler {
	found := false
	for _, ic := range interceptors {
		if ic.Name == authorizeName {
			found = true
		}
	}
	if !found {
		panic("operations: interceptor chain without " + authorizeName)
	}
	h := final
	for _, interceptor := range slices.Backward(interceptors) {
		h = interceptor.Wrap(h)
	}
	return h
}

// Op is a registered operation with typed request and result.
type Op[Req any, Res any] struct {
	spec  Spec
	run   Handler
	check func(ctx context.Context, c *Call) error
}

// Spec returns the operation's declaration.
func (o *Op[Req, Res]) Spec() Spec { return o.spec }

// Do runs the operation for caller through the full chain.
func (o *Op[Req, Res]) Do(ctx context.Context, caller *Caller, req *Req) (*Res, error) {
	if caller == nil {
		return nil, refuse(Errorf(apierror.CodeUnauthenticated, "unauthenticated"))
	}
	if req == nil {
		req = new(Req)
	}
	scoped, _ := any(req).(Scoped)
	out, err := o.run(ctx, &Call{Spec: &o.spec, Caller: caller, Request: scoped, Start: time.Now()})
	if on, ok := out.(*StillReading); ok {
		return nil, on
	}
	res, _ := out.(*Res)
	return res, err
}

// Check runs only the authorization, without an audit row, and returns nil or
// the refusal of Do. An adapter calls it for a request that it cannot parse,
// so that a caller without access is refused and not told what is wrong with
// the body.
func (o *Op[Req, Res]) Check(ctx context.Context, caller *Caller, req *Req) error {
	_, err := o.authorized(ctx, caller, req)
	return err
}

// authorized is Check, and returns the call with what it was checked for.
func (o *Op[Req, Res]) authorized(ctx context.Context, caller *Caller, req *Req) (*Call, error) {
	if caller == nil {
		return nil, refuse(Errorf(apierror.CodeUnauthenticated, "unauthenticated"))
	}
	if req == nil {
		req = new(Req)
	}
	scoped, _ := any(req).(Scoped)
	c := &Call{Spec: &o.spec, Caller: caller, Request: scoped, Start: time.Now()}
	if err := o.check(ctx, c); err != nil {
		return nil, refuse(err)
	}
	return c, nil
}

// mustBeNew panics if spec leaves out what each has to say.
func (s *Service) mustBeNew(spec Spec) {
	switch {
	case spec.Name == "":
		panic("operations: operation without a name")
	case spec.Action == "":
		panic(fmt.Sprintf("operations: %s declares no authz action", spec.Name))
	case spec.Reach == 0:
		panic(fmt.Sprintf("operations: %s does not say what it does for somebody who sees only some hosts", spec.Name))
	case slices.ContainsFunc(s.specs, func(other Spec) bool { return other.Name == spec.Name }):
		panic("operations: duplicate operation " + spec.Name)
	}
}

// RunFunc is an operation's business logic.
type RunFunc[Req any, Res any] func(ctx context.Context, c *Call, req *Req) (*Res, error)

// define registers an operation on s: validates its Spec and wraps
// run in s's chain. Panics on an invalid declaration so a mistake
// fails at startup, not at the first call.
func define[Req any, Res any](s *Service, spec Spec, run RunFunc[Req, Res]) *Op[Req, Res] {
	s.mustBeNew(spec)
	if run == nil {
		panic(fmt.Sprintf("operations: %s has no Run", spec.Name))
	}
	if _, ok := any(new(Req)).(Scoped); !ok {
		panic(fmt.Sprintf("operations: %s request does not implement Scoped", spec.Name))
	}
	final := func(ctx context.Context, c *Call) (any, error) {
		req, _ := any(c.Request).(*Req)
		if spec.SideEffect != ReadOnly {
			ctx = s.checkWrites(ctx, c)
		}
		res, err := run(ctx, c, req)
		if late, ok := errors.AsType[*refusedWrite](err); ok {
			return nil, late.err
		}
		if on, ok := errors.AsType[*StillReading](err); ok {
			c.setMeta("still_reading", true)
			return on, nil
		}
		if err != nil {
			return nil, err
		}
		if spec.Reach == ReachFiltered && c.reach.Limited() && !c.askedReach {
			return nil, Errorf(apierror.CodeInternal, "%s did not ask which hosts the caller sees", spec.Name)
		}
		return res, nil
	}
	s.specs = append(s.specs, spec)
	return &Op[Req, Res]{spec: spec, run: buildChain(s.chain, final), check: s.authorize}
}
