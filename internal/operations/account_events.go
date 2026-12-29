package operations

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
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
	if now != nil && !widens(now, next) {
		return
	}
	can := s.wideRights(ctx, &c.Caller.Principal, next)
	if len(can) == 0 {
		return
	}
	c.tell(storage.AccountEvent{Event: storage.EventWideToken, Account: storage.EventAccount{
		User: c.Caller.Username, TokenName: next.Name, TokenEnds: next.ExpiresAt.UTC().Format(time.DateOnly), Changed: now != nil, Can: can,
	}})
}

// wideInProjects are the permissions that are wide in all projects: with any of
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
	{storage.CanSecret, []authz.Action{authz.ProjectsSecrets, authz.ProjectsPKI, authz.HostsEnroll, authz.InventorySecrets}},
}

// wideRights is what a token of owner can do on the whole server. A token for
// chosen projects has no right over the server.
func (s *Service) wideRights(ctx context.Context, owner *authz.Principal, t *storage.PAT) (can []string) {
	if t.Projects.All && slices.ContainsFunc(t.Scopes, secondfactor.AdminPermission) {
		can = append(can, storage.CanManage)
	}
	for _, wide := range wideInProjects {
		if slices.ContainsFunc(wide.actions, func(a authz.Action) bool {
			return slices.Contains(t.Scopes, string(a)) && s.inAllProjects(ctx, owner, t, a)
		}) {
			can = append(can, wide.can)
		}
	}
	return can
}

// inAllProjects reports whether t lets do action in every project that has hosts,
// however it names them. One without hosts, as each server has at first, does not
// count: whoever leaves it out reaches all hosts.
func (s *Service) inAllProjects(ctx context.Context, owner *authz.Principal, t *storage.PAT, action authz.Action) bool {
	if t.Projects.All && owner.IsGlobalAdmin() {
		return true
	}
	asking := *owner
	asking.Asking = true
	may, err := s.authz.VisibleProjects(ctx, &asking, action)
	var projects []string
	if err == nil {
		projects, err = s.projectsWithHosts(ctx)
	}
	if err != nil { // rather too much than nothing
		log.L.WarnContext(ctx, "account_events.projects_unread", slog.String("error", err.Error()))
		return true
	}
	return len(projects) > 0 && !slices.ContainsFunc(projects, func(id string) bool {
		return !slices.Contains(may, id) || !t.Projects.All && !slices.Contains(t.Projects.IDs, id)
	})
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

// codesMissing is how many sign-ins in a row may stop where the code is asked
// for. The web page asks that way each time, so one of them says nothing.
const codesMissing = 10

// missingCodes counts them for each user, in this process: a row in the activity
// log for each sign-in with a second factor would be too many. The zero value is
// ready.
type missingCodes struct {
	mu   sync.Mutex
	last map[string]missingCode // by the id of the user
}

type missingCode struct {
	n  int
	at time.Time
}

// maxCodeAge is how long one counts.
const maxCodeAge = 24 * time.Hour

// missed counts one more, and reports whether that makes codesMissing. Then it
// starts again.
func (m *missingCodes) missed(userID string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last == nil {
		m.last = map[string]missingCode{}
	}
	maps.DeleteFunc(m.last, func(_ string, l missingCode) bool { return now.Sub(l.at) > maxCodeAge })
	n := m.last[userID].n + 1
	if n >= codesMissing {
		delete(m.last, userID)
		return true
	}
	m.last[userID] = missingCode{n, now}
	return false
}

// signedIn forgets those of a user who gave a code.
func (m *missingCodes) signedIn(userID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.last, userID)
}

// Reasons of a failed sign-in, of which storage counts the first two in the activity log.
const (
	wrongPassword = "bad_password"
	wrongCode     = "wrong_code"
	noCode        = "no_code"
)
