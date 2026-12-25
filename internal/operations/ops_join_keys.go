package operations

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Limits of a join key (#680). It approves by itself, so it has an end and a
// number of hosts unless the request says that it has none. The two largest
// values only keep the numbers in range.
const (
	joinDefaultTTL  = 30 * 24 * time.Hour
	joinMaxTTL      = 50 * 365 * 24 * time.Hour
	joinMinTTL      = time.Minute
	joinDefaultUses = 100
	joinMaxUses     = 1_000_000_000
	joinMaxNetworks = 16
	joinMaxTags     = 16
)

// JoinPolicy is whether hosts can join a project by themselves with a key.
type JoinPolicy struct {
	Enabled bool `json:"enabled"`
	// Search: the project's hosts carry others, so a new host finds them in its
	// network. Without it a key needs the server's address.
	Search bool `json:"search"`
}

// SetJoinPolicyRequest sets the project's switch.
type SetJoinPolicyRequest struct {
	Project string
	Enabled *bool
}

func (r *SetJoinPolicyRequest) scope() Scope { return Scope{Project: r.Project} }

// JoinKeyTag is a tag that the hosts of a join key get.
type JoinKeyTag struct {
	Key   string `json:"key" example:"env"`
	Value string `json:"value,omitempty" example:"prod"`
}

// CreateJoinKeyRequest makes a join key.
type CreateJoinKeyRequest struct {
	Project     string `json:"-"`
	Description string `json:"description,omitempty" example:"Image of the web servers"`
	// How long it can be used; 0 is 30 days.
	TTLSeconds int `json:"ttl_seconds,omitempty" example:"2592000" maximum:"1576800000"`
	// It has no end: only revoking ends it. Not with ttl_seconds.
	NoEnd bool `json:"no_end,omitempty" example:"false"`
	// For how many hosts; 0 is 100.
	MaxUses int `json:"max_uses,omitempty" example:"20" maximum:"1000000000"`
	// For any number of hosts. Not with max_uses.
	NoLimit bool `json:"no_limit,omitempty" example:"false"`
	// Where hosts reach the server.
	ServerEndpoint string `json:"server_endpoint" example:"platypus.example.com:9443"`
	// Put the address into the key, so that a host that reaches the server needs no other host.
	IncludeServer bool `json:"include_server,omitempty" example:"true"`
	// Hosts of the project to ask where the search finds none.
	Hosts []string `json:"hosts,omitempty" example:"10.0.0.5"`
	// Networks that new hosts may be in, as the server sees them; all if empty.
	Networks []string `json:"networks,omitempty" example:"10.0.0.0/8"`
	// Tags that new hosts get.
	Tags []JoinKeyTag `json:"tags,omitempty"`
}

func (r *CreateJoinKeyRequest) scope() Scope { return Scope{Project: r.Project} }

// CreatedJoinKey has the text of the key, which nobody can read again.
type CreatedJoinKey struct {
	Text string
	Key  *storage.JoinToken
}

// JoinKeyRequest names a join key in a project.
type JoinKeyRequest struct {
	Project string
	KeyID   string
}

func (r *JoinKeyRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectJoinKey, ID: r.KeyID}}
}

// ListJoinKeysRequest lists a project's join keys: the good ones, or all with
// IncludeInactive.
type ListJoinKeysRequest struct {
	Project         string
	IncludeInactive bool
	HostID          string // only keys that this host joined with
	ListPage
}

func (r *ListJoinKeysRequest) scope() Scope { return Scope{Project: r.Project} }

// JoinKeys are join keys of a project.
type JoinKeys struct {
	Keys []*storage.JoinToken
	// NextCursor is the cursor of the next page, "" on the last.
	NextCursor string
}

func (s *Service) registerJoinKeys() {
	s.GetJoinPolicy = define(s, Spec{Name: "get_join_policy", Action: authz.ProjectsRead, Reach: ReachNoHosts}, s.getJoinPolicy)
	s.SetJoinPolicy = define(s, Spec{
		Name: "set_join_policy", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: projectAudit("project.join.set"),
	}, s.setJoinPolicy)
	s.CreateJoinKey = define(s, Spec{
		Name: "create_join_key", Action: authz.HostsEnroll, Reach: ReachRefused, SideEffect: Additive, Audit: enrollAudit("join_key.create"),
	}, s.createJoinKey)
	s.ListJoinKeys = define(s, Spec{Name: "list_join_keys", Action: authz.HostsEnroll, Reach: ReachRefused}, s.listJoinKeys)
	s.RevokeJoinKey = define(s, Spec{
		Name: "revoke_join_key", Action: authz.HostsEnroll, Reach: ReachRefused, SideEffect: Destructive, Audit: enrollAudit("join_key.revoke"),
	}, s.revokeJoinKey)
}

func (s *Service) getJoinPolicy(ctx context.Context, c *Call, _ *ProjectRequest) (*JoinPolicy, error) {
	v := &JoinPolicy{}
	var err error
	if v.Enabled, err = s.db.Projects().JoinEnabled(ctx, c.Resource.ProjectID); err != nil {
		return nil, lookupError(err, "project", "read join settings")
	}
	if v.Search, err = s.db.Relay().Enabled(ctx, c.Resource.ProjectID); err != nil {
		return nil, lookupError(err, "project", "read join settings")
	}
	on := false
	if s.settings != nil {
		if on, err = s.settings.Relay(ctx); err != nil {
			return nil, lookupError(err, "setting", "read join settings")
		}
	}
	v.Search = v.Search && on
	return v, nil
}

func (s *Service) setJoinPolicy(ctx context.Context, c *Call, req *SetJoinPolicyRequest) (*JoinPolicy, error) {
	if req.Enabled == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "send enabled")
	}
	pid := c.Resource.ProjectID
	c.setTarget("project", pid, pid)
	c.setMeta("enabled", *req.Enabled)
	if err := projectUpdated(s.db.Projects().SetJoinEnabled(ctx, pid, *req.Enabled)); err != nil {
		return nil, err
	}
	s.db.Relay().Notify()
	return s.getJoinPolicy(ctx, c, nil)
}

func (s *Service) createJoinKey(ctx context.Context, c *Call, req *CreateJoinKeyRequest) (*CreatedJoinKey, error) {
	svc, err := s.needEnrollment()
	if err != nil {
		return nil, err
	}
	in, err := s.joinKeyInput(req)
	if err != nil {
		return nil, err
	}
	policy, err := s.getJoinPolicy(ctx, c, nil)
	switch {
	case err != nil:
		return nil, err
	case !policy.Enabled:
		return nil, Errorf(apierror.CodeConflict, "joining with a key is switched off in this project")
	case !policy.Search && !req.IncludeServer:
		return nil, Errorf(apierror.CodeConflict, "the hosts of this project do not carry others, so nobody would answer a new host: "+
			"put the server's address into the key, or switch on hosts behind hosts")
	}
	if in.Join.WritesTags, err = s.joinTagsAllowed(ctx, c, in.Join.Tags); err != nil {
		return nil, err
	}
	if err := s.knowAddress(ctx, c, in.Join.ServerEndpoint); err != nil {
		return nil, err
	}
	in.ProjectID, in.IssuedByUser = c.Resource.ProjectID, c.Caller.UserID
	if in.ServerKey, err = core.InstallServerKey(ctx); err != nil {
		return nil, &Error{Kind: apierror.CodeNotConfigured, Msg: "the server's key is not available", Err: err}
	}
	c.Meta = metaOf(req)
	c.setTarget("join_key", "", "")
	text, key, err := svc.MintJoinKey(ctx, *in)
	if errors.Is(err, storage.ErrTooManyJoinKeys) {
		return nil, Errorf(apierror.CodeConflict, "the project has %d join keys that can be used; revoke one first", storage.MaxJoinKeys)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create join key", Err: err}
	}
	c.setTarget("join_key", key.TokenID, key.TokenID)
	s.db.Relay().Notify()
	return &CreatedJoinKey{Text: text, Key: key}, nil
}

// joinKeyInput checks what the request says by itself.
func (s *Service) joinKeyInput(req *CreateJoinKeyRequest) (*enrollment.MintJoinKeyInput, error) {
	if err := nameFits("description", req.Description); err != nil {
		return nil, err
	}
	in := &enrollment.MintJoinKeyInput{
		Description: strings.TrimSpace(req.Description), TTL: joinDefaultTTL, MaxUses: joinDefaultUses,
		Join: storage.JoinKey{ServerEndpoint: strings.TrimSpace(req.ServerEndpoint), InKey: req.IncludeServer},
	}
	if err := joinLimits(req, in); err != nil {
		return nil, err
	}
	if err := checkServerEndpoint(in.Join.ServerEndpoint); err != nil {
		return nil, err
	}
	var err error
	if in.Join.Addrs, err = joinHosts(req.Hosts); err != nil {
		return nil, err
	}
	if in.Join.Networks, err = joinNetworks(req.Networks); err != nil {
		return nil, err
	}
	in.Join.Tags, err = joinTags(req.Tags)
	return in, err
}

// joinLimits sets the end and the number of hosts, if req has other ones than
// usual.
func joinLimits(req *CreateJoinKeyRequest, in *enrollment.MintJoinKeyInput) error {
	if req.NoEnd {
		if req.TTLSeconds != 0 {
			return Errorf(apierror.CodeInvalidArgument, "ttl_seconds and no_end exclude each other")
		}
		in.TTL = 0
	}
	if req.NoLimit {
		if req.MaxUses != 0 {
			return Errorf(apierror.CodeInvalidArgument, "max_uses and no_limit exclude each other")
		}
		in.MaxUses = 0
	}
	if req.TTLSeconds != 0 {
		if req.TTLSeconds < int(joinMinTTL/time.Second) || req.TTLSeconds > int(joinMaxTTL/time.Second) {
			return Errorf(apierror.CodeInvalidArgument, "ttl_seconds must be between %d and %d", joinMinTTL/time.Second, joinMaxTTL/time.Second)
		}
		in.TTL = time.Duration(req.TTLSeconds) * time.Second
	}
	if req.MaxUses != 0 {
		if req.MaxUses < 0 || req.MaxUses > joinMaxUses {
			return Errorf(apierror.CodeInvalidArgument, "max_uses must be between 1 and %d", joinMaxUses)
		}
		in.MaxUses = req.MaxUses
	}
	return nil
}

func joinHosts(hosts []string) (addrs []string, err error) {
	if len(hosts) > joinkey.MostAddrs {
		return nil, Errorf(apierror.CodeInvalidArgument, "hosts can have %d addresses at most", joinkey.MostAddrs)
	}
	for _, h := range hosts {
		a, err := joinkey.Addr(h)
		if err != nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "hosts: %.255q is %s", h, err)
		}
		addrs = append(addrs, a)
	}
	return addrs, nil
}

func joinNetworks(networks []string) (out []string, err error) {
	if len(networks) > joinMaxNetworks {
		return nil, Errorf(apierror.CodeInvalidArgument, "networks can have %d entries at most", joinMaxNetworks)
	}
	for _, n := range networks {
		n = strings.TrimSpace(n)
		p, err := netip.ParsePrefix(n)
		if a, addrErr := netip.ParseAddr(n); addrErr == nil && a.Zone() == "" {
			p, err = netip.PrefixFrom(a, a.BitLen()), nil
		}
		if err != nil || p.Addr().Is4In6() {
			return nil, Errorf(apierror.CodeInvalidArgument, "networks: %.255q is no network, as 10.0.0.0/8, and no address", n)
		}
		out = append(out, p.Masked().String())
	}
	return out, nil
}

func joinTags(tags []JoinKeyTag) (out [][2]string, err error) {
	if len(tags) > joinMaxTags {
		return nil, Errorf(apierror.CodeInvalidArgument, "tags can have %d entries at most", joinMaxTags)
	}
	for _, t := range tags {
		key, err := tagToSet(t.Key, t.Value)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(out, func(have [2]string) bool { return have[0] == key }) {
			return nil, Errorf(apierror.CodeInvalidArgument, "tags: %s is there twice", key)
		}
		out = append(out, [2]string{key, t.Value})
	}
	return out, nil
}

// joinTagsAllowed refuses tags that decide which hosts a member sees to
// somebody without projects:settings, as writesTag does. all tells whether the
// caller has it: else a tag that gets this meaning later is not set.
func (s *Service) joinTagsAllowed(ctx context.Context, c *Call, tags [][2]string) (all bool, err error) {
	if len(tags) == 0 {
		return false, nil
	}
	for _, t := range tags {
		if err := s.writesTag(ctx, c, t[0]); err != nil {
			return false, err
		}
	}
	c.tagKey = "" // the write asks for all of them, see below
	settings := authz.Resource{ProjectID: c.Resource.ProjectID}
	all, err = s.authz.Can(ctx, &c.Caller.Principal, authz.ProjectsSettings, settings)
	if err != nil {
		return false, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	if all {
		c.alsoNeeds = append(c.alsoNeeds, need{authz.ProjectsSettings, settings})
	}
	return all, nil
}

func (s *Service) listJoinKeys(ctx context.Context, _ *Call, req *ListJoinKeysRequest) (*JoinKeys, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	keys, next, err := s.db.EnrollmentTokens().JoinKeys(ctx, req.Project, storage.JoinKeyFilter{Inactive: req.IncludeInactive, HostID: req.HostID}, page)
	if err != nil {
		return nil, listError("list join keys", err)
	}
	return &JoinKeys{Keys: keys, NextCursor: next}, nil
}

func (s *Service) revokeJoinKey(ctx context.Context, c *Call, req *JoinKeyRequest) (*Done, error) {
	c.setTarget("join_key", req.KeyID, req.KeyID)
	if err := s.db.EnrollmentTokens().Revoke(ctx, req.KeyID, c.Caller.UserID, "", time.Now().UTC()); err != nil {
		return nil, lookupError(err, ObjectJoinKey, "revoke join key")
	}
	s.db.Relay().Notify()
	return &Done{}, nil
}

// enrolledBefore is the certificate that a join key gave to the same request
// before. Whoever sent it again can only read the answer with the key that
// sealed it.
func (s *Service) enrolledBefore(ctx context.Context, req *EnrollAgentRequest) (*Enrolled, error) {
	red := req.Redeemed
	// The first one may still be at work; the agent asks again.
	busy := func(err error) error {
		if errors.Is(err, storage.ErrNotFound) {
			return Errorf(apierror.CodeUnavailable, "the same request is being answered")
		}
		return &Error{Kind: apierror.CodeInternal, Msg: "enroll: look up the certificate", Err: err}
	}
	host, err := s.db.Hosts().GetByAgentID(ctx, red.AgentID)
	if err != nil {
		return nil, busy(err)
	}
	if host.ApprovalStatus != storage.HostApprovalApproved || host.ArchivedAt != nil {
		return nil, Errorf(apierror.CodeForbidden, "this host was removed or rejected")
	}
	key, err := pki.CSRKey(req.Enroll.CsrPem)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "enroll: read CSR", Err: err}
	}
	cert, err := s.db.IssuedCerts().LatestActiveForKey(ctx, red.ProjectID, red.AgentID, key)
	if err != nil {
		return nil, busy(err)
	}
	ca, err := s.db.ProjectCA().Get(ctx, red.ProjectID)
	if err != nil {
		return nil, busy(err)
	}
	return &Enrolled{Cert: &pki.IssueResult{
		Serial: cert.Serial, CertPEM: cert.CertPEM, CAPem: ca.CertPEM, NotBefore: cert.NotBefore, NotAfter: cert.NotAfter,
	}}, nil
}

// setJoinTags gives a new host the tags of its key.
func setJoinTags(ctx context.Context, db *storage.DB, red *enrollment.RedeemResult, hostID string) {
	if len(red.Join.Tags) == 0 {
		return
	}
	var protected []string
	if !red.Join.WritesTags {
		var err error
		if protected, err = db.Projects().ProtectedTagKeys(ctx, red.ProjectID); err != nil {
			log.L.Warn("join key: tags not set", "agent_id", red.AgentID, "error", err.Error())
			return
		}
	}
	for _, t := range red.Join.Tags {
		if slices.Contains(protected, t[0]) {
			log.L.Warn("join key: a tag now decides which hosts members see, and who made the key could not set it",
				"key_id", red.TokenID, "agent_id", red.AgentID, "tag", t[0])
			continue
		}
		if err := db.HostAnnotations().SetTag(ctx, hostID, red.ProjectID, t[0], t[1], "join key "+red.TokenID, time.Now().Unix()); err != nil {
			log.L.Warn("join key: tag not set", "agent_id", red.AgentID, "tag", t[0], "error", err.Error())
		}
	}
}

// AddressNow is addr, or the current address of the server if agents can use
// addr no more: a join key in an image may be older than a change.
func (s *Service) AddressNow(ctx context.Context, addr string) string {
	if s.settings == nil || s.agentHostAllowed == nil || s.agentHostAllowed(link.NormalizeHost(addr)) {
		return addr
	}
	if now := s.settings.Addresses(ctx); len(now) > 0 {
		return now[0]
	}
	return addr
}

// joinDoorsFor is what a host that carries others is told of join keys.
func joinDoorsFor(p *storage.RelayProject) (out []*v2pb.RelayDoor) {
	for _, d := range p.Doors {
		left := joinMaxTTL // without an end
		if d.ExpiresAt != nil {
			left = time.Until(*d.ExpiresAt)
		}
		if left > 0 {
			out = append(out, &v2pb.RelayDoor{Door: d.Door, SecondsLeft: uint32(left / time.Second)}) //nolint:gosec // G115: joinMaxTTL at most
		}
	}
	return out
}
