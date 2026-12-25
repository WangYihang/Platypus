package operations

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Links with which a display on a wall shows a project
// (docs/design/wall-display.md). They are made by people who may change the
// project, and each works only while its maker may.

// maxDisplayAddresses is how many addresses and ranges a link can have.
const maxDisplayAddresses = 20

// CreateDisplayRequest makes a link for a display.
type CreateDisplayRequest struct {
	Project string
	Name    string
	// Names: the display names the hosts.
	Names bool
	// Addresses is where it may be used from; without any, from anywhere.
	Addresses []string
}

// An access token cannot make one: the link would outlive it.
func (r *CreateDisplayRequest) scope() Scope { return Scope{Project: r.Project, Session: true} }

// NewDisplay is a link just made. The secret is shown only here.
type NewDisplay struct {
	Link   *storage.DisplayLink
	Secret string
}

// DisplayLinkRequest names a link of a project.
type DisplayLinkRequest struct{ Project, ID string }

func (r *DisplayLinkRequest) scope() Scope { return Scope{Project: r.Project} }

// DisplayLinks are the links of a project.
type DisplayLinks struct{ Links []*DisplayLinkView }

// DisplayLinkView is a link as the list shows it.
type DisplayLinkView struct {
	*storage.DisplayLink
	Maker string
	// Refused: its maker may not change the project any more, so it does not work.
	Refused bool
}

// ReadDisplayRequest asks, with the secret of a link, for what its display shows.
type ReadDisplayRequest struct{ Secret string }

func (*ReadDisplayRequest) scope() Scope { return Scope{} }

func (s *Service) registerDisplays() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryProject, Action: action}
	}
	s.ListDisplays = define(s, Spec{Name: "list_displays", Action: authz.ProjectsSettings, Reach: ReachNoHosts}, s.listDisplays)
	s.CreateDisplay = define(s, Spec{
		Name: "create_display", Action: authz.ProjectsSettings, Reach: ReachNoHosts, SideEffect: Additive, Audit: audit("project.display_create"),
	}, s.createDisplay)
	s.DeleteDisplay = define(s, Spec{
		Name: "delete_display", Action: authz.ProjectsSettings, Reach: ReachNoHosts, SideEffect: Destructive, Audit: audit("project.display_delete"),
	}, s.deleteDisplay)
	// The hosts are read by ProjectDisplay, for the maker of the link.
	s.ReadDisplay = define(s, Spec{Name: "read_display", Action: authz.Public, Reach: ReachNoHosts}, s.readDisplay)
}

func (s *Service) createDisplay(ctx context.Context, c *Call, req *CreateDisplayRequest) (*NewDisplay, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "say where the display is")
	}
	if err := nameFits("name", name); err != nil {
		return nil, err
	}
	addresses, err := displayAddresses(req.Addresses)
	if err != nil {
		return nil, err
	}
	id, _, hash, secret, err := optoken.Generate(optoken.DisplayPrefix)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "generate link", Err: err}
	}
	l := &storage.DisplayLink{
		ID: id, ProjectID: c.Resource.ProjectID, SecretHash: hash, Name: name, Names: req.Names, Addresses: addresses,
		MadeBy: c.Caller.UserID, CreatedAt: s.now().UTC(),
	}
	c.setTarget("display", l.ID, l.Name)
	c.setMeta("names", l.Names)
	if len(addresses) > 0 {
		c.setMeta("addresses", addresses)
	}
	switch err := s.db.Displays().Create(ctx, l); {
	case errors.Is(err, storage.ErrTooManyDisplays):
		return nil, Errorf(apierror.CodeConflict, "the project has %d displays: remove those that nobody needs", storage.MaxDisplays)
	case err != nil:
		return nil, lookupError(err, "project", "store display")
	}
	return &NewDisplay{Link: l, Secret: secret}, nil
}

// displayAddresses are in, each in its usual spelling.
func displayAddresses(in []string) ([]string, error) {
	if len(in) > maxDisplayAddresses {
		return nil, Errorf(apierror.CodeInvalidArgument, "a display can have %d addresses", maxDisplayAddresses)
	}
	out := []string{}
	for _, a := range in {
		p, ok := optoken.ParseAddress(a)
		if !ok || p != p.Masked() {
			return nil, Errorf(apierror.CodeInvalidArgument, "not an address or range such as 203.0.113.0/24: %s", clip(a))
		}
		out = append(out, addressText(p))
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func addressText(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

func (s *Service) listDisplays(ctx context.Context, c *Call, _ *ProjectRequest) (*DisplayLinks, error) {
	links, err := s.db.Displays().List(ctx, c.Resource.ProjectID, s.now())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list displays", Err: err}
	}
	out := &DisplayLinks{Links: []*DisplayLinkView{}}
	for _, l := range links {
		maker, err := s.displayMaker(ctx, l)
		if err != nil && !errors.Is(err, errDisplayEnded) {
			return nil, err
		}
		out.Links = append(out.Links, &DisplayLinkView{DisplayLink: l, Maker: maker.Username, Refused: err != nil})
	}
	return out, nil
}

func (s *Service) deleteDisplay(ctx context.Context, c *Call, req *DisplayLinkRequest) (*Done, error) {
	c.setTarget("display", req.ID, "")
	l, err := s.db.Displays().Delete(ctx, c.Resource.ProjectID, req.ID)
	if err != nil {
		return nil, lookupError(err, "display", "remove display")
	}
	c.setTarget("display", l.ID, l.Name)
	return &Done{}, nil
}

// errDisplayEnded is the same whatever is wrong, so it tells nothing. A display
// clears its screen on this and on no other error.
var errDisplayEnded = Errorf(apierror.CodeDisplayEnded, "this display has no access, or not any more")

// displayMaker is who made l, as they are now. errDisplayEnded when they may
// not change the project any more; the caller is given then too.
func (s *Service) displayMaker(ctx context.Context, l *storage.DisplayLink) (*Caller, error) {
	maker, err := storedCaller(ctx, s.db, l.MadeBy, "", OriginREST)
	if err != nil {
		return &Caller{}, &Error{Kind: apierror.CodeInternal, Msg: "lookup maker of display", Err: err}
	}
	return maker, endedIfRefused(s.CreateDisplay.Check(ctx, maker, &CreateDisplayRequest{Project: l.ProjectID}))
}

func endedIfRefused(err error) error {
	if denied(err) {
		return errDisplayEnded
	}
	return err
}

func (s *Service) readDisplay(ctx context.Context, c *Call, req *ReadDisplayRequest) (*Display, error) {
	l, err := s.displayLink(ctx, c, req.Secret)
	if errors.Is(err, errDisplayEnded) {
		return nil, s.refuseDisplay(c)
	}
	if err != nil {
		return nil, err
	}
	// Only now, so that nobody else can use up the requests of a display.
	if s.displayLimiter != nil && !s.displayLimiter.Allow(l.ID) {
		return nil, &Error{Kind: apierror.CodeRateLimited, Msg: "too many requests from this display", RetryAfter: s.displayLimiter.RetryAfter(l.ID)}
	}
	maker, err := s.displayMaker(ctx, l)
	if err != nil {
		return nil, err
	}
	d, err := s.ProjectDisplay.Do(ctx, maker, &ProjectRequest{Project: l.ProjectID})
	if err != nil {
		return nil, endedIfRefused(err)
	}
	if err := s.db.Displays().Used(ctx, l, s.now(), c.Caller.IP); err != nil {
		log.L.Warn("display_use_not_noted", "error", err)
	}
	if !l.Names {
		return d.withoutNames(), nil
	}
	return d, nil
}

// displayLink is the link of secret, or errDisplayEnded.
func (s *Service) displayLink(ctx context.Context, c *Call, secret string) (*storage.DisplayLink, error) {
	id, raw, err := optoken.Parse(secret, optoken.DisplayPrefix)
	if err != nil {
		return nil, errDisplayEnded
	}
	l, err := s.db.Displays().Get(ctx, id, s.now())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errDisplayEnded
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup display", Err: err}
	}
	if !optoken.Equal(optoken.Hash(raw), l.SecretHash) || !optoken.AllowsFrom(l.Addresses, c.Caller.IP) {
		return nil, errDisplayEnded
	}
	return l, nil
}

// refuseDisplay answers a wrong secret. The right one is random and long, and
// never has to wait: other displays may have the same address.
func (s *Service) refuseDisplay(c *Call) error {
	if ip := c.Caller.IP; s.wrongDisplayLimiter != nil && !s.wrongDisplayLimiter.Allow(ip) {
		return &Error{Kind: apierror.CodeRateLimited, Msg: "too many wrong links — wait a moment and try again", RetryAfter: s.wrongDisplayLimiter.RetryAfter(ip)}
	}
	return errDisplayEnded
}
