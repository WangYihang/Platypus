package authz

import (
	"errors"
	"fmt"
	"slices"

	"github.com/WangYihang/Platypus/internal/storage"
)

// HostUser is as whom an allowed call works on the hosts
// (docs/design/run-as-user.md). Its zero value is no answer: nothing may work
// on a host with it. So what forgets to ask gets nothing, not the rights of
// the agent.
type HostUser struct {
	decided bool
	name    string
	// signedIn: name is signed in at a desktop of Windows.
	signedIn bool
}

// AsAgent is the agent's own user, often root: for a global admin, a role that
// names nobody, and the server's own work.
func AsAgent() HostUser { return HostUser{decided: true} }

// AsSigned is the user of the host that a URL signed by the server names, "" for
// the agent's own.
func AsSigned(name string) HostUser { return HostUser{decided: true, name: name} }

// AsPlace is the user of the host whom files belong to that somebody dropped on a
// terminal or a desktop there. The agent said who it is, and h has to allow it:
// a role that names a user lets nobody work as another one, nor as the agent,
// which is name "".
func (h HostUser) AsPlace(name string, signedIn bool) (HostUser, error) {
	switch {
	case !h.decided:
		return h, nil
	case h.name == "":
		return HostUser{decided: true, name: name, signedIn: signedIn}, nil
	case h.name == name && !signedIn:
		return h, nil
	}
	return HostUser{}, OtherHostUser(h)
}

// SignedIn says that Name is signed in at a desktop of Windows, which is where
// the agent has their rights from.
func (h HostUser) SignedIn() bool { return h.signedIn }

// Decided is false for the zero value.
func (h HostUser) Decided() bool { return h.decided }

// Name is the user of the host, or "" for the agent's own.
func (h HostUser) Name() string { return h.name }

// onHost says whether action works with the rights of the agent on a host, so
// that a role with a user of the hosts gives it in another way.
func onHost(action string) bool { return slices.Contains(storage.HostUserPermissions, action) }

// hostUserFor is as whom somebody does action whose role names the user name.
func hostUserFor(action Action, name string) (HostUser, error) {
	switch {
	case name == "" || !onHost(string(action)):
		return AsAgent(), nil
	case action == PluginsManage:
		// A plugin can have the agent's rights.
		return HostUser{}, deny(ErrHostUser, "your role works on hosts as the user %s, and such a role cannot manage plugins", name)
	}
	return HostUser{decided: true, name: name}, nil
}

// ErrHostUser is an ErrForbidden for somebody whose role names a user of the
// hosts, for what that user cannot do.
var ErrHostUser = fmt.Errorf("%w: as a user of the host", ErrForbidden)

// NotAsHostUser refuses what cannot be done as h.
func NotAsHostUser(h HostUser) error {
	return deny(ErrHostUser, "your role works on hosts as the user %s, and this cannot be done as that user", h.name)
}

// OtherHostUser refuses to go on with what began as another user than now.
func OtherHostUser(now HostUser) error {
	if now.name == "" {
		return deny(ErrHostUser, "the role no longer names the user of the hosts that this began as")
	}
	return deny(ErrHostUser, "the role now works on hosts as another user, %s", now.name)
}

// Given is what an action gives to someone, or acts over: permissions, and the
// users of the hosts that the roles with them name.
type Given struct {
	Permissions []string
	// HostUsers has "" for a role that works as the agent's own user.
	HostUsers []string
}

// Add adds what a role gives. The user counts only with a permission that
// works on hosts.
func (g *Given) Add(perms []string, hostUser string) {
	g.Permissions = append(g.Permissions, perms...)
	if slices.ContainsFunc(perms, onHost) {
		g.HostUsers = append(g.HostUsers, hostUser)
	}
}

// Compact sorts g and leaves out what is there twice.
func (g *Given) Compact() {
	slices.Sort(g.Permissions)
	slices.Sort(g.HostUsers)
	g.Permissions, g.HostUsers = slices.Compact(g.Permissions), slices.Compact(g.HostUsers)
}

// mayGiveHostUsers refuses somebody whose own role names a user to give a role
// with another one, or with none, which would be the agent's rights.
func mayGiveHostUsers(own string, given []string) error {
	if own == "" {
		return nil
	}
	for _, name := range given {
		if name == own {
			continue
		}
		if name == "" {
			return deny(ErrHostUser, "your role works on hosts as the user %s: you cannot give or change one that works as the user of the agent", own)
		}
		return deny(ErrHostUser, "your role works on hosts as the user %s: you cannot give or change one that works as %s", own, name)
	}
	return nil
}

// IsHostUser says that err is a refusal because of a user of the hosts.
func IsHostUser(err error) bool { return errors.Is(err, ErrHostUser) }
