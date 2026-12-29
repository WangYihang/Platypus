package operations

import (
	"context"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// What the channels of the server are told about accounts and rights. An event
// goes with the activity row of the call, which it links to, and into the
// database with it (storage.AccountEvent, docs/design/account-messages.md).

// tell has the channels told of e when the call is recorded, also if it fails
// later: what e says has happened.
func (c *Call) tell(e storage.AccountEvent) { c.tells = append(c.tells, e) }

// maxNamedUsers is how many users of a role a message names.
const maxNamedUsers = 10

// roleNow is a role, without its permissions when they cannot be read: the
// change that is told is made already.
func (s *Service) roleNow(ctx context.Context, slug user.Role) *storage.Role {
	role, err := s.db.Roles().Get(ctx, string(slug))
	if err != nil {
		log.L.WarnContext(ctx, "account_events.role_unread", slog.String("role", string(slug)), slog.String("error", err.Error()))
		return &storage.Role{Slug: string(slug), Name: string(slug)}
	}
	return role
}

// newRights reports whether after may do something on the server that before,
// nil for no role, could not.
func newRights(before, after *storage.Role) bool {
	if before == nil {
		before = &storage.Role{}
	}
	return before.Slug != string(user.RoleAdmin) &&
		(after.Slug == string(user.RoleAdmin) || slices.ContainsFunc(after.Permissions, adminPermissionNotIn(before)))
}

// tellNewAdmin tells of the role that u has now, and had before.
func (s *Service) tellNewAdmin(ctx context.Context, c *Call, u *user.User, before user.Role) {
	var was *storage.Role
	if before != "" {
		was = s.roleNow(ctx, before)
	}
	is := s.roleNow(ctx, u.Role)
	if !newRights(was, is) {
		return
	}
	about := storage.EventAccount{User: u.Username}
	if u.Role != user.RoleAdmin {
		about.Role = is.Name
	}
	c.tell(storage.AccountEvent{Event: storage.EventNewAdmin, Account: about})
}

// tellAdminRole tells of a role that somebody has and that got such a right.
func (s *Service) tellAdminRole(ctx context.Context, c *Call, before, after *storage.Role) {
	was := before
	if !before.IsGlobal { // nobody had it on the server
		was = nil
	}
	if !after.IsGlobal || !newRights(was, after) {
		return
	}
	about := storage.EventAccount{Role: after.Name}
	users, err := s.db.Users().List(ctx)
	if err != nil { // rather too much than nothing
		log.L.WarnContext(ctx, "account_events.users_unread", slog.String("error", err.Error()))
	}
	for _, u := range users {
		if string(u.Role) != after.Slug {
			continue
		}
		if about.Count++; about.Count <= maxNamedUsers {
			about.Users = append(about.Users, u.Username)
		}
	}
	if about.Count > 0 || err != nil {
		c.tell(storage.AccountEvent{Event: storage.EventNewAdmin, Account: about})
	}
}

// tellRemoved tells that somebody else took the protections of u away. by is
// their id, "" for the actor of the activity row.
func (s *Service) tellRemoved(ctx context.Context, c *Call, u *user.User, by string, removed ...string) {
	about, err := ProtectionRemoved(ctx, s.db, u, removed...)
	if err != nil {
		log.L.WarnContext(ctx, "account_events.protection_unread", slog.String("error", err.Error()))
	}
	about.By = by
	c.tell(about)
}

// ProtectionRemoved is the event that somebody else took the protections of u
// away. With an error it lacks what is left.
func ProtectionRemoved(ctx context.Context, db *storage.DB, u *user.User, removed ...string) (storage.AccountEvent, error) {
	e := storage.AccountEvent{Event: storage.EventProtectionRemoved, Account: storage.EventAccount{User: u.Username, Removed: removed}}
	factors, err := db.SecondFactors().Users(ctx)
	if err != nil {
		return e, err
	}
	passkeys, err := db.Passkeys().OfUser(ctx, u.ID)
	e.Account.PasswordAlone = err == nil && !factors[u.ID] && len(passkeys) == 0
	return e, err
}

// tellWideToken tells of a token that can do much. now is what it was, nil for a
// new one.
func (s *Service) tellWideToken(c *Call, now, next *storage.PAT) {
	can := wideRights(&c.Caller.Principal, next)
	if len(can) == 0 || now != nil && !widens(now, next) {
		return
	}
	c.tell(storage.AccountEvent{Event: storage.EventWideToken, Account: storage.EventAccount{
		User: c.Caller.Username, TokenName: next.Name, TokenEnds: next.ExpiresAt.UTC().Format(time.DateOnly), Changed: now != nil, Can: can,
	}})
}

// wideRights is what a token of owner can do on the whole server. A token for
// chosen projects has no right over the server, and only the role admin reaches
// the hosts of all projects.
func wideRights(owner *authz.Principal, t *storage.PAT) (can []string) {
	if !t.Projects.All {
		return nil
	}
	if slices.ContainsFunc(t.Scopes, secondfactor.AdminPermission) {
		can = append(can, storage.CanManage)
	}
	if owner.IsGlobalAdmin() && slices.Contains(t.Scopes, string(authz.HostsExec)) {
		can = append(can, storage.CanExec)
	}
	return can
}

// tellNewNetwork tells of a sign-in of an administrator from a network that they
// have not used for a while; whether they have is known when the row is stored.
func (s *Service) tellNewNetwork(ctx context.Context, c *Call, u *user.User, method string) {
	at := ipinfo.Lookup(c.Caller.IP)
	if at.Version == 0 || at.IsLoopback {
		return
	}
	if !secondfactor.Administrator(u.Role, s.roleNow(ctx, u.Role).Permissions) {
		return
	}
	days := storage.NetworkDays
	if s.settings != nil && s.settings.AuditRetentionDays() > 0 {
		days = min(days, s.settings.AuditRetentionDays())
	}
	c.tell(storage.AccountEvent{
		Event: storage.EventNewNetwork, Account: storage.EventAccount{User: u.Username, Method: method, Network: eventNetwork(at)},
		Network: signInNetwork, KnownFor: days, First: u.LastLoginAt == nil,
	})
}

func eventNetwork(at ipinfo.Info) *storage.EventNetwork {
	return &storage.EventNetwork{Country: at.Country, Province: at.Province, Provider: at.ISP, Address: at.IP}
}

// signInNetwork is the same for addresses of one network: its country, province and
// provider where they are known, else the first bits of the address.
func signInNetwork(address string) string {
	at := ipinfo.Lookup(address)
	if place := strings.Join([]string{at.Country, at.Province, at.ISP}, "|"); place != "||" {
		return place
	}
	ip, err := netip.ParseAddr(at.IP)
	if err != nil {
		return address
	}
	bits := 32
	if ip = ip.Unmap().WithZone(""); ip.Is4() {
		bits = 16
	}
	return netip.PrefixFrom(ip, bits).Masked().String()
}

// signInFailed is loginFailed for a user who exists. The channels are told once
// there are many of them in a row.
func signInFailed(c *Call, u *user.User, reason, msg string) {
	loginFailed(c, reason, msg)
	if reason != wrongPassword && reason != wrongCode {
		return
	}
	about := storage.EventAccount{User: u.Username, RightPassword: reason == wrongCode, Network: eventNetwork(ipinfo.Lookup(c.Caller.IP))}
	c.tell(storage.AccountEvent{Event: storage.EventFailedSignIns, Account: about})
}

// Reasons of a failed sign-in, which storage counts in the activity log.
const (
	wrongPassword = "bad_password"
	wrongCode     = "wrong_code"
)
