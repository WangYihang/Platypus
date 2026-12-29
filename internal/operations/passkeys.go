package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/passkey"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Passkeys: signing in with one, using one where the password is asked for
// again, and the caller's own. See docs/design/passkeys.md.

// Passkeys says where passkeys work.
type Passkeys struct {
	Addresses passkey.Addresses
	// Known are the addresses of this server, HOST:PORT.
	Known func(context.Context) ([]string, error)
	// OwnCertificate says whether the server shows a certificate that it made
	// itself, which browsers do not trust.
	OwnCertificate func() bool
}

// PasskeyOptions is what the browser needs, as JSON
// (navigator.credentials, parseRequestOptionsFromJSON).
type (
	PasskeyRequestOptions  struct{ JSON json.RawMessage }
	PasskeyCreationOptions struct{ JSON json.RawMessage }
)

// PasskeyAddress asks for options at an address: the host in the address bar,
// with its port.
type PasskeyAddress struct{ Address string }

func (*PasskeyAddress) scope() Scope { return Scope{} }

// PasskeySignInRequest is the answer of the browser to SignInOptions.
type PasskeySignInRequest struct{ Answer []byte }

func (*PasskeySignInRequest) scope() Scope { return Scope{} }

// ListPasskeysRequest asks for the caller's own.
type ListPasskeysRequest struct {
	Address string
	// Direct: no proxy passed the request on.
	Direct bool
}

func (*ListPasskeysRequest) scope() Scope { return Scope{} }

// OwnPasskeys are those of the caller.
type OwnPasskeys struct {
	Passkeys []PasskeyView `json:"passkeys"`
	// Unavailable is why none can be added at the address that the request
	// names; "" if one can.
	Unavailable passkey.Reason `json:"unavailable" swaggertype:"string" enums:",ip_address,quick_tunnel,unknown_address,certificate"`
}

// PasskeyView is a passkey of the caller.
type PasskeyView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Host is the name of the server that it works for.
	Host string `json:"host"`
	// Usable: the server still has that name.
	Usable     bool       `json:"usable"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// NewPasskeyRequest asks for the options to make one.
type NewPasskeyRequest struct {
	Address string
	Proof
}

func (*NewPasskeyRequest) scope() Scope { return Scope{} }

// AddPasskeyRequest is the answer of the browser to NewPasskey.
type AddPasskeyRequest struct {
	Name   string
	Answer []byte
}

func (*AddPasskeyRequest) scope() Scope { return Scope{} }

// RenamePasskeyRequest renames one of the caller.
type RenamePasskeyRequest struct{ ID, Name string }

func (*RenamePasskeyRequest) scope() Scope { return Scope{} }

// RemovePasskeyRequest removes one of the caller.
type RemovePasskeyRequest struct {
	ID string
	Proof
}

func (*RemovePasskeyRequest) scope() Scope { return Scope{} }

// RemovePasskeysRequest removes all of somebody else.
type RemovePasskeysRequest struct {
	UserID string
	Proof
}

func (r *RemovePasskeysRequest) scope() Scope {
	return (&RemoveSecondFactorRequest{UserID: r.UserID}).scope()
}

func (s *Service) registerPasskeys() {
	own := func(name string, effect SideEffect, audit string) Spec {
		spec := Spec{Name: name, Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: effect}
		if audit != "" {
			spec.Audit = authAudit(audit)
		}
		return spec
	}
	s.ListPasskeys = define(s, own("list_passkeys", ReadOnly, ""), s.listPasskeys)
	s.NewPasskey = define(s, own("new_passkey", ReadOnly, "user.passkey_add"), s.newPasskey)
	s.AddPasskey = define(s, own("add_passkey", Additive, "user.passkey_add"), s.addPasskey)
	s.RenamePasskey = define(s, own("rename_passkey", Additive, "user.passkey_rename"), s.renamePasskey)
	s.RemovePasskey = define(s, own("remove_passkey", Destructive, "user.passkey_remove"), s.removePasskey)
	s.ConfirmOptions = define(s, own("passkey_confirm_options", ReadOnly, ""), s.confirmOptions)
}

// errPasskey is every refused passkey's answer; the activity log says why.
func errPasskey(kind apierror.Code) error {
	return Errorf(kind, "this passkey does not work here: it may have been removed, or belong to another address")
}

func isStalePasskey(err error) bool {
	return errors.Is(err, storage.ErrChallengeUsed) || errors.Is(err, storage.ErrPasskeyChanged)
}

// place is where the web UI of the caller is, or an error that says why no
// passkey works there.
func (s *Service) place(ctx context.Context, address string) (passkey.Place, error) {
	known, err := s.knownAddresses(ctx)
	if err != nil {
		return passkey.Place{}, err
	}
	at, why := s.passkeys.at(known, address)
	if why != "" {
		return at, Errorf(apierror.CodeConflict, "passkeys do not work at this address (%s)", why)
	}
	return at, nil
}

func (p *Passkeys) at(known []string, address string) (passkey.Place, passkey.Reason) {
	if p == nil {
		return passkey.Place{}, passkey.UnknownAddress
	}
	return p.Addresses.At(known, address)
}

func (s *Service) knownAddresses(ctx context.Context) ([]string, error) {
	if s.passkeys == nil {
		return nil, nil
	}
	known, err := s.passkeys.Known(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the addresses of the server", Err: err}
	}
	return known, nil
}

// passkeysAt reports whether somebody can sign in with one at address.
func (s *Service) passkeysAt(ctx context.Context, address string) (bool, error) {
	if address == "" || s.passkeys == nil {
		return false, nil
	}
	known, err := s.knownAddresses(ctx)
	if err != nil {
		return false, err
	}
	at, why := s.passkeys.at(known, address)
	if why != "" {
		return false, nil
	}
	yes, err := s.db.Passkeys().AnyFor(ctx, at.Name)
	if err != nil {
		return false, &Error{Kind: apierror.CodeInternal, Msg: "look for passkeys", Err: err}
	}
	return yes, nil
}

// passkeyNames are the names of this server that passkeys work for.
func (s *Service) passkeyNames(ctx context.Context) ([]string, error) {
	known, err := s.knownAddresses(ctx)
	if err != nil || s.passkeys == nil {
		return nil, err
	}
	return s.passkeys.Addresses.Names(known), nil
}

// passkeyHosts are those names that the user has a passkey for.
func (s *Service) passkeyHosts(ctx context.Context, userID string) ([]string, error) {
	list, err := s.passkeysOf(ctx, userID)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	names, err := s.passkeyNames(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(names, func(name string) bool {
		return !slices.ContainsFunc(list, func(p *storage.Passkey) bool { return p.RPID == name })
	}), nil
}

// usersWithPasskey are those with one that works for a name of this server.
func (s *Service) usersWithPasskey(ctx context.Context) (map[string]bool, error) {
	names, err := s.passkeyNames(ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.db.Passkeys().PasskeyNames(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id, theirs := range all {
		out[id] = slices.ContainsFunc(theirs, func(n string) bool { return slices.Contains(names, n) })
	}
	return out, nil
}

func (s *Service) passkeysOf(ctx context.Context, userID string) ([]*storage.Passkey, error) {
	list, err := s.db.Passkeys().OfUser(ctx, userID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the passkeys", Err: err}
	}
	return list, nil
}

// person is a user with those of passkeys that are for the name.
func person(id, username, name string, passkeys ...*storage.Passkey) (*passkey.Person, error) {
	who := &passkey.Person{ID: id, Name: username}
	for _, p := range passkeys {
		if p.RPID != name {
			continue
		}
		c, err := passkey.Unmarshal(p.Credential)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the passkey", Err: err}
		}
		who.Credentials = append(who.Credentials, c)
	}
	return who, nil
}

func requestOptions(at passkey.Place, who *passkey.Person, b passkey.Binding, now time.Time) (*PasskeyRequestOptions, error) {
	made, err := passkey.RequestOptions(at, who, b, now)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "ask for a passkey", Err: err}
	}
	raw, err := json.Marshal(made)
	return &PasskeyRequestOptions{JSON: raw}, err
}

func (s *Service) signInOptions(ctx context.Context, _ *Call, req *PasskeyAddress) (*PasskeyRequestOptions, error) {
	at, err := s.place(ctx, req.Address)
	if err != nil {
		return nil, err
	}
	return requestOptions(at, nil, passkey.Binding{Purpose: passkey.SignIn}, s.now())
}

// passkeyAttempt counts against the address alone: each attempt has a name of
// its own, so that nobody can lock a user or a passkey.
func passkeyAttempt(ctx context.Context, t LoginThrottle, ip string) (func(LoginOutcome), time.Duration) {
	return beginAttempt(ctx, t, ip, "passkey "+uuid.NewString())
}

// refusedPasskey is why an answer does not count, with the reason for the
// activity log.
type refusedPasskey struct {
	reason string
	err    error
}

func (e *refusedPasskey) Error() string { return e.err.Error() }

// checkPasskey checks an answer of the browser, of userID unless that is "". Its
// error is a *refusedPasskey, or one of the server. The use is not stored yet.
func (s *Service) checkPasskey(ctx context.Context, b passkey.Binding, userID string, answer []byte) (*storage.PasskeyUse, error) {
	if s.passkeys == nil {
		return nil, errPasskey(apierror.CodeConflict)
	}
	known, err := s.knownAddresses(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	wrong := func(err error) error {
		if _, ok := errors.AsType[*passkey.Refused](err); ok {
			return &refusedPasskey{"wrong_passkey", err}
		}
		return &Error{Kind: apierror.CodeInternal, Msg: "check the passkey", Err: err}
	}
	a, err := s.passkeys.Addresses.Read(known, b, answer, now)
	if err != nil {
		return nil, wrong(err)
	}
	p, err := s.answeredWith(ctx, a, userID)
	if err != nil {
		return nil, err
	}
	who, err := person(p.UserID, "", p.RPID, p)
	if err != nil {
		return nil, err
	}
	c, err := a.Verify(who)
	if err != nil {
		return nil, wrong(err)
	}
	text, err := passkey.Marshal(c)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "keep the counter of the passkey", Err: err}
	}
	return &storage.PasskeyUse{Passkey: p, Credential: text, Challenge: storage.Challenge(a.Used), At: now}, nil
}

// answeredWith is the passkey that a names, if it is one of userID, or of
// anybody if that is "", for the address that a comes from.
func (s *Service) answeredWith(ctx context.Context, a *passkey.Assertion, userID string) (*storage.Passkey, error) {
	p, err := s.db.Passkeys().Get(ctx, a.ID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "look up the passkey", Err: err}
	}
	unknown := &refusedPasskey{"unknown_passkey", errors.New("the server does not have this passkey for this user and address")}
	if err != nil || p.RPID != a.Place.Name {
		return nil, unknown
	}
	// At sign-in the answer has to say whose it is, elsewhere the session does.
	said := a.UserID
	if said == "" {
		said = userID
	}
	if said != p.UserID || userID != "" && userID != p.UserID {
		return nil, unknown
	}
	return p, nil
}

func (s *Service) signInWithPasskey(ctx context.Context, c *Call, req *PasskeySignInRequest) (*NewSession, error) {
	ip := c.Caller.IP
	end, retryAfter := passkeyAttempt(ctx, s.loginThrottle, ip)
	if end == nil {
		c.setAction("user.login_blocked")
		c.setMeta("client_ip", ip)
		s.refusedByAddress(c, "rate limit exceeded")
		return nil, &Error{Kind: apierror.CodeRateLimited, Msg: "too many login attempts — wait a moment and try again", RetryAfter: retryAfter}
	}
	defer end(LoginUnchecked) // a success too: there is no count that it would end
	use, err := s.checkPasskey(ctx, passkey.Binding{Purpose: passkey.SignIn}, "", req.Answer)
	if no, ok := errors.AsType[*refusedPasskey](err); ok {
		end(LoginFailed)
		loginFailed(c, no.reason, no.Error())
		return nil, errPasskey(apierror.CodeUnauthenticated)
	}
	if err != nil {
		return nil, err
	}
	u, err := s.db.Users().GetByID(ctx, use.Passkey.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("username", u.Username)
	c.setMeta("method", FactorPasskey)
	c.setMeta("passkey", use.Passkey.Name)
	before, err := s.secondFactorOf(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out, err := s.sessionAfter(ctx, c, u, before, use)
	if err != nil {
		return nil, err
	}
	s.noteSignIn(ctx, u.ID, "", "", time.Now())
	c.setActorUser(u.ID)
	return out, nil
}

func (s *Service) confirmOptions(ctx context.Context, c *Call, req *PasskeyAddress) (*PasskeyRequestOptions, error) {
	at, err := s.place(ctx, req.Address)
	if err != nil {
		return nil, err
	}
	list, err := s.passkeysOf(ctx, c.Caller.UserID)
	if err != nil {
		return nil, err
	}
	who, err := person(c.Caller.UserID, c.Caller.Username, at.Name, list...)
	if err != nil {
		return nil, err
	}
	if len(who.Credentials) == 0 {
		return nil, Errorf(apierror.CodeConflict, "you have no passkey for this address")
	}
	return requestOptions(at, who, passkey.Binding{Purpose: passkey.Confirm, Session: c.Caller.TokenID}, s.now())
}

// confirmPasskey takes a passkey of the caller in place of the password and a
// code. The challenge was made for this session, and works once.
func (s *Service) confirmPasskey(ctx context.Context, c *Call, answer []byte) error {
	if c.Caller.Token || c.Caller.TokenID == "" {
		return Errorf(apierror.CodeSessionRequired, "an access token cannot confirm who you are like this: sign in")
	}
	end, retryAfter := passkeyAttempt(ctx, s.passwordThrottle, c.Caller.IP)
	if end == nil {
		return &Error{Kind: apierror.CodeRateLimited, Msg: "too many wrong attempts — wait a moment and try again", RetryAfter: retryAfter}
	}
	defer end(LoginUnchecked)
	use, err := s.checkPasskey(ctx, passkey.Binding{Purpose: passkey.Confirm, Session: c.Caller.TokenID}, c.Caller.UserID, answer)
	if _, ok := errors.AsType[*refusedPasskey](err); ok {
		end(LoginFailed)
		return errPasskey(apierror.CodeConfirmationRequired)
	}
	if err != nil {
		return err
	}
	err = s.db.Passkeys().Use(ctx, use)
	if isStalePasskey(err) {
		return errPasskey(apierror.CodeConfirmationRequired)
	}
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "store the use of the passkey", Err: err}
	}
	c.setMeta("confirmed_with", FactorPasskey)
	return nil
}

func (s *Service) listPasskeys(ctx context.Context, c *Call, req *ListPasskeysRequest) (*OwnPasskeys, error) {
	list, err := s.passkeysOf(ctx, c.Caller.UserID)
	if err != nil {
		return nil, err
	}
	known, err := s.knownAddresses(ctx)
	if err != nil {
		return nil, err
	}
	names, err := s.passkeyNames(ctx)
	if err != nil {
		return nil, err
	}
	out := &OwnPasskeys{Passkeys: make([]PasskeyView, 0, len(list))}
	at, why := s.passkeys.at(known, req.Address)
	if why == "" && at.Name != "localhost" && req.Direct && s.passkeys.OwnCertificate != nil && s.passkeys.OwnCertificate() {
		why = passkey.Certificate
	}
	out.Unavailable = why
	for _, p := range list {
		out.Passkeys = append(out.Passkeys, viewPasskey(p, names))
	}
	return out, nil
}

func viewPasskey(p *storage.Passkey, names []string) PasskeyView {
	v := PasskeyView{ID: p.ID, Name: p.Name, Host: p.RPID, Usable: slices.Contains(names, p.RPID), CreatedAt: p.CreatedAt}
	if !p.LastUsedAt.IsZero() {
		v.LastUsedAt = &p.LastUsedAt
	}
	return v
}

// mayAddPasskey refuses while an older replica would not understand the session
// of one.
func (s *Service) mayAddPasskey(ctx context.Context) error {
	if !s.db.FormatReady(ctx, storage.FormatPasskeys) {
		return Errorf(apierror.CodeConflict, "a server of an older version is still running: try again after the upgrade")
	}
	return nil
}

func errTooManyPasskeys() error {
	return Errorf(apierror.CodeConflict, "you have %d passkeys, which is the most: remove one first", passkey.MaxPerUser)
}

// newPasskey asks for the proof: AddPasskey takes only the answer to a challenge
// that was made here, for the same session.
func (s *Service) newPasskey(ctx context.Context, c *Call, req *NewPasskeyRequest) (*PasskeyCreationOptions, error) {
	c.setTarget("user", c.Caller.UserID, c.Caller.Username)
	at, err := s.place(ctx, req.Address)
	if err != nil {
		return nil, err
	}
	if err := s.mayAddPasskey(ctx); err != nil {
		return nil, err
	}
	list, err := s.passkeysOf(ctx, c.Caller.UserID)
	if err != nil {
		return nil, err
	}
	if len(list) >= passkey.MaxPerUser {
		return nil, errTooManyPasskeys()
	}
	who, err := person(c.Caller.UserID, c.Caller.Username, at.Name, list...)
	if err != nil {
		return nil, err
	}
	if err := s.confirmIdentity(ctx, c, req.Proof); err != nil {
		return nil, err
	}
	made, err := passkey.CreationOptions(at, who, c.Caller.TokenID, s.now())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "ask for a passkey", Err: err}
	}
	raw, err := json.Marshal(made)
	c.skipAudit() // AddPasskey has the entry
	return &PasskeyCreationOptions{JSON: raw}, err
}

func passkeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsFunc(name, unicode.IsControl) {
		return "", Errorf(apierror.CodeInvalidArgument, "a passkey needs a name on one line")
	}
	return name, nameFits("name", name)
}

func (s *Service) addPasskey(ctx context.Context, c *Call, req *AddPasskeyRequest) (*PasskeyView, error) {
	c.setTarget("user", c.Caller.UserID, c.Caller.Username)
	name, err := passkeyName(req.Name)
	if err != nil {
		return nil, err
	}
	c.setMeta("passkey", name)
	if err := s.mayAddPasskey(ctx); err != nil {
		return nil, err
	}
	if s.passkeys == nil {
		return nil, errPasskey(apierror.CodeConflict)
	}
	known, err := s.knownAddresses(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	who := &passkey.Person{ID: c.Caller.UserID, Name: c.Caller.Username}
	made, err := s.passkeys.Addresses.Create(known, who, c.Caller.TokenID, req.Answer, now)
	if _, ok := errors.AsType[*passkey.Refused](err); ok {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "check the new passkey", Err: err}
	}
	text, err := passkey.Marshal(made.Credential)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "keep the passkey", Err: err}
	}
	p := &storage.Passkey{
		ID: passkey.ID(made.Credential.ID), UserID: c.Caller.UserID, RPID: made.Place.Name, Name: name, Credential: text, CreatedAt: now,
	}
	err = s.db.Passkeys().Add(ctx, p, storage.Challenge(made.Used), passkey.MaxPerUser)
	switch {
	case errors.Is(err, storage.ErrTooManyPasskeys):
		return nil, errTooManyPasskeys()
	case errors.Is(err, storage.ErrPasskeyExists), errors.Is(err, storage.ErrChallengeUsed):
		return nil, Errorf(apierror.CodeConflict, "this passkey was added already")
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store the passkey", Err: err}
	}
	c.setMeta("host", p.RPID)
	v := viewPasskey(p, []string{p.RPID})
	return &v, nil
}

// ownPasskey is a passkey of the caller by its id.
func (s *Service) ownPasskey(ctx context.Context, c *Call, id string) (*storage.Passkey, error) {
	c.setTarget("user", c.Caller.UserID, c.Caller.Username)
	p, err := s.db.Passkeys().Get(ctx, id)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "look up the passkey", Err: err}
	}
	if err != nil || p.UserID != c.Caller.UserID {
		return nil, errNoPasskey()
	}
	c.setMeta("passkey", p.Name)
	return p, nil
}

func errNoPasskey() error { return Errorf(apierror.CodeNotFound, "you have no such passkey") }

func (s *Service) renamePasskey(ctx context.Context, c *Call, req *RenamePasskeyRequest) (*Done, error) {
	name, err := passkeyName(req.Name)
	if err != nil {
		return nil, err
	}
	p, err := s.ownPasskey(ctx, c, req.ID)
	if err != nil {
		return nil, err
	}
	c.setMeta("name", name)
	err = s.db.Passkeys().Rename(ctx, p.UserID, p.ID, name)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errNoPasskey()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "rename the passkey", Err: err}
	}
	return &Done{}, nil
}

// removePasskey also ends the sessions made with it: the device may be lost.
func (s *Service) removePasskey(ctx context.Context, c *Call, req *RemovePasskeyRequest) (*Done, error) {
	p, err := s.ownPasskey(ctx, c, req.ID)
	if err != nil {
		return nil, err
	}
	if err := s.confirmIdentity(ctx, c, req.Proof); err != nil {
		return nil, err
	}
	ended, err := s.db.Passkeys().Remove(ctx, p.UserID, p.ID, c.Caller.TokenID, s.now())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errNoPasskey()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "remove the passkey", Err: err}
	}
	for _, id := range ended {
		s.tokenRevoked(id)
	}
	c.setMeta("sessions_revoked", len(ended))
	return &Done{}, nil
}

func errOwnPasskeys() error {
	return Errorf(apierror.CodeConflict, "remove your own passkeys on your account page")
}

// removePasskeys is removeSecondFactor for the passkeys of somebody else.
func (s *Service) removePasskeys(ctx context.Context, c *Call, req *RemovePasskeysRequest) (*Done, error) {
	c.setTarget("user", req.UserID, req.UserID)
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	if u.ID == c.Caller.UserID {
		return nil, errOwnPasskeys()
	}
	var removed int64
	err = s.withConfirmation(ctx, c, req.Proof, insteadOfOthers, func(confirmed bool) (err error) {
		removed, err = s.db.Passkeys().RemoveAll(ctx, u.ID, roleCheck(confirmed))
		return err
	})
	if _, refused := errors.AsType[*Error](err); refused {
		return nil, err
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "remove the passkeys", Err: err}
	}
	c.setMeta("passkeys", removed)
	n, err := s.db.AuthTokens().RevokeAllSessionsForUser(ctx, u.ID, c.Caller.UserID, "passkeys removed", time.Now().UTC())
	s.userChanged(u.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke sessions", Err: err}
	}
	c.setMeta("sessions_revoked", n)
	return &Done{}, nil
}
