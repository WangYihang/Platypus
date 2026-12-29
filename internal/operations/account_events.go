package operations

import (
	"cmp"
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
	"github.com/WangYihang/Platypus/internal/settings"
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

// tellNewPassword tells that somebody else had the password of an administrator
// changed, and passkeys removed with it if there were any. by is as for
// tellRemoved.
func (s *Service) tellNewPassword(ctx context.Context, c *Call, u *user.User, by string, passkeys int) {
	var removed []string
	if cmp.Or(by, c.Caller.UserID) != u.ID && secondfactor.Administrator(u.Role, s.roleNow(ctx, u.Role).Permissions) {
		removed = append(removed, storage.RemovedPassword)
	}
	if passkeys > 0 {
		removed = append(removed, storage.RemovedPasskeys)
	}
	if len(removed) > 0 {
		s.tellRemoved(ctx, c, u, by, removed...)
	}
}

// requiresLess reports whether after asks fewer users for a second factor.
func requiresLess(before, after string) bool {
	order := []string{secondfactor.RequireNobody, secondfactor.RequireAdministrators, secondfactor.RequireEverybody}
	return slices.Index(order, after) < slices.Index(order, before)
}

// changeSetting makes a change of the setting key, and tells if it asks fewer
// users for a second factor.
func (s *Service) changeSetting(ctx context.Context, c *Call, reg *settings.Registry, key string, change func() error) error {
	if key != settings.KeyAuthRequireSecondFactor {
		return change()
	}
	required := func(otherwise string) string {
		who, err := reg.RequireSecondFactor(ctx)
		if err != nil { // rather too much than nothing
			log.L.WarnContext(ctx, "account_events.setting_unread", slog.String("error", err.Error()))
			return otherwise
		}
		return who
	}
	before := required(secondfactor.RequireEverybody)
	if err := change(); err != nil {
		return err
	}
	after := required(secondfactor.RequireNobody)
	if requiresLess(before, after) {
		c.tell(storage.AccountEvent{Event: storage.EventProtectionRemoved, Account: storage.EventAccount{
			Removed: []string{storage.RemovedRequirement}, RequiredOf: after,
		}})
	}
	return nil
}

// tellWideToken tells of a token that can do much. now is what it was, nil for a
// new one.
func (s *Service) tellWideToken(ctx context.Context, c *Call, now, next *storage.PAT) {
	if now == nil || widens(now, next) {
		s.tellToken(ctx, c, next, storage.EventAccount{Changed: now != nil})
	}
}

// tellToken tells of t, if it can do much. a says what happened to it.
func (s *Service) tellToken(ctx context.Context, c *Call, t *storage.PAT, a storage.EventAccount) {
	can, in := s.wideRights(ctx, &c.Caller.Principal, t)
	if len(can) == 0 {
		return
	}
	a.User, a.TokenName, a.TokenEnds, a.Can, a.InProjects = c.Caller.Username, t.Name, t.ExpiresAt.UTC().Format(time.DateOnly), can, in
	c.tell(storage.AccountEvent{Event: storage.EventWideToken, Account: a})
}

// wideInProjects are the permissions that are wide in several projects: with any of
// them somebody can run commands, change the hosts or what runs there, or get at
// secrets. docs/design/account-messages.md says why others are not here.
var wideInProjects = []struct {
	can     string
	actions []authz.Action
}{
	{storage.CanExec, []authz.Action{authz.HostsExec}},
	{storage.CanChange, []authz.Action{
		authz.FilesWrite, authz.FilesDelete, authz.RPCInvoke, authz.PluginsManage, authz.DesktopsOpen, authz.TunnelsOpen,
	}},
	{storage.CanSecret, []authz.Action{
		authz.ProjectsSecrets, authz.ProjectsPKI, authz.HostsEnroll, authz.InventorySecrets, authz.FilesRead, authz.RecordingsReadInput,
	}},
}

// wideRights is what a token of owner can do on the whole server, or in several
// projects: in has the number of these for each of can that is not in all. A
// token for chosen projects has no right over the server.
func (s *Service) wideRights(ctx context.Context, owner *authz.Principal, t *storage.PAT) (can []string, in map[string]int) {
	if t.Projects.All && slices.ContainsFunc(t.Scopes, secondfactor.AdminPermission) {
		can = append(can, storage.CanManage)
	}
	in = map[string]int{}
	for _, wide := range wideInProjects {
		switch projects, all := s.reach(ctx, owner, t, wide.actions); {
		case all:
			can = append(can, wide.can)
		case projects >= severalProjects:
			can = append(can, wide.can)
			in[wide.can] = projects
		}
	}
	return can, in
}

// severalProjects is how many with hosts are told of. One is everyday work,
// unless it is the only one: then the token reaches all hosts.
const severalProjects = 2

// reach returns in how many projects with hosts t lets do one of actions, and
// whether these are all, however t names them. One without hosts, as each server
// has at first, does not count: whoever leaves it out reaches all hosts.
func (s *Service) reach(ctx context.Context, owner *authz.Principal, t *storage.PAT, actions []authz.Action) (n int, all bool) {
	actions = slices.DeleteFunc(slices.Clone(actions), func(a authz.Action) bool { return !slices.Contains(t.Scopes, string(a)) })
	if len(actions) == 0 {
		return 0, false
	}
	if t.Projects.All && owner.IsGlobalAdmin() {
		return 0, true
	}
	asking := *owner
	asking.Asking = true
	projects, err := s.projectsWithHosts(ctx)
	may := map[string]bool{}
	for _, action := range actions {
		var ids []string
		if err == nil {
			ids, err = s.authz.VisibleProjects(ctx, &asking, action)
		}
		for _, id := range ids {
			may[id] = t.Projects.All || slices.Contains(t.Projects.IDs, id)
		}
	}
	if err != nil { // rather too much than nothing
		log.L.WarnContext(ctx, "account_events.projects_unread", slog.String("error", err.Error()))
		return 0, true
	}
	for _, id := range projects {
		if may[id] {
			n++
		}
	}
	return n, n > 0 && n == len(projects)
}

// projectsWithHosts are the ids of these, or of all projects while none has any.
func (s *Service) projectsWithHosts(ctx context.Context) ([]string, error) {
	projects, err := s.db.Projects().List(ctx)
	if err != nil {
		return nil, err
	}
	all := make([]string, len(projects))
	for i, p := range projects {
		all[i] = p.ID
	}
	hosts, err := s.db.Hosts().CountByProject(ctx, storage.AllHosts(), all, time.Now())
	if err != nil {
		return nil, err
	}
	with := slices.DeleteFunc(slices.Clone(all), func(id string) bool { return hosts[id].Hosts == 0 })
	if len(with) == 0 {
		return all, nil
	}
	return with, nil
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
func (s *Service) signInFailed(ctx context.Context, c *Call, u *user.User, reason, msg string) {
	loginFailed(c, reason, msg)
	if reason != wrongPassword && reason != wrongCode && reason != noCode {
		return
	}
	about := storage.EventAccount{User: u.Username, RightPassword: reason != wrongPassword, Network: eventNetwork(ipinfo.Lookup(c.Caller.IP))}
	if reason == noCode {
		about.NoCode, about.Failures = true, codesMissing
	}
	c.tell(storage.AccountEvent{
		Event: storage.EventFailedSignIns, Account: about, Administrator: secondfactor.Administrator(u.Role, s.roleNow(ctx, u.Role).Permissions),
	})
}

// Reasons of a failed sign-in, of which storage counts the first two in the activity log.
const (
	wrongPassword = "bad_password"
	wrongCode     = "wrong_code"
	noCode        = "no_code"
)
