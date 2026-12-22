package sshaudit

import (
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

func userPrefix(user string) string {
	if user == "" {
		return ""
	}
	return user + ":"
}

// writableByOthers says who besides owner and root can change it, ""
// when nobody can or it is not known. group is true when it is only
// the group.
func (o Owned) writableByOthers(owner uint32) (problem string, group bool) {
	return o.openTo(0o022, owner, "writable")
}

// readableByOthers is writableByOthers for a secret: reading counts
// too.
func (o Owned) readableByOthers(owner uint32) (problem string, group bool) {
	problem, group = o.openTo(0o077, owner, "accessible")
	return problem, group && o.Mode&0o020 == 0
}

func (o Owned) openTo(mask, owner uint32, how string) (string, bool) {
	switch {
	case o.UID != nil && *o.UID != 0 && *o.UID != owner:
		return fmt.Sprintf("owned by uid %d (mode %04o)", *o.UID, o.Mode), false
	case o.Mode&mask&0o007 != 0:
		return fmt.Sprintf("%s by everyone (mode %04o)", how, o.Mode), false
	case o.Mode&mask != 0:
		return fmt.Sprintf("%s by its group (mode %04o)", how, o.Mode), true
	}
	return "", false
}

func groupOr(group bool, forGroup, otherwise string) string {
	if group {
		return forGroup
	}
	return otherwise
}

// accounts judges the files of every account.
func (e *evaluation) accounts() {
	e.privateKeyWarnings("", e.audit.Warnings)
	for _, a := range e.audit.Accounts {
		e.accountDirs(a)
		for _, f := range a.AuthorizedKeysFiles {
			if problem, group := a.of(f.Owned).writableByOthers(a.uid()); problem != "" {
				e.hit("authorized_keys_permissions", groupOr(group, storage.SeverityMedium, storage.SeverityHigh), ConfidenceHigh,
					"%s:%s: %s", a.User, f.Path, problem)
			}
		}
		for _, l := range a.InvalidKeyLines {
			lines := fmt.Sprint(l.Line)
			if l.LastLine > l.Line {
				lines = fmt.Sprintf("%d (%d lines up to %d)", l.Line, l.Count, l.LastLine)
			}
			e.hit("invalid_key_lines", storage.SeverityLow, ConfidenceHigh, "%s:%s:%s: %s", a.User, l.File, lines, l.Reason)
		}
		e.privateKeys(a)
		e.privateKeyWarnings(a.User, a.Warnings)
	}
}

func (e *evaluation) privateKeys(a *Account) {
	for _, k := range a.PrivateKeys {
		if problem, group := a.of(k.Owned).readableByOthers(a.uid()); problem != "" {
			e.hit("private_key_permissions", groupOr(group, storage.SeverityMedium, storage.SeverityHigh), ConfidenceHigh,
				"%s:%s: %s", a.User, k.Path, problem)
		}
		if k.Encrypted != nil && !*k.Encrypted {
			e.hit("unencrypted_private_key", storage.SeverityMedium, ConfidenceHigh, "%s:%s", a.User, k.Path)
		}
	}
}

// accountDirs judges the directories above the keys; the home only of
// an account that has a ~/.ssh.
func (e *evaluation) accountDirs(a *Account) {
	if a.SSHDir.Status != DirStatusOK {
		return
	}
	ssh := strings.TrimSuffix(a.Home, "/") + "/.ssh"
	if problem, group := a.of(a.SSHDir.Owned).writableByOthers(a.uid()); problem != "" {
		e.hit("ssh_dir_permissions", groupOr(group, storage.SeverityMedium, storage.SeverityHigh), ConfidenceHigh, "%s:%s: %s", a.User, ssh, problem)
	}
	if a.HomeDir.Status != DirStatusOK {
		return
	}
	if problem, _ := a.of(a.HomeDir.Owned).writableByOthers(a.uid()); problem != "" {
		e.hit("home_dir_permissions", storage.SeverityMedium, ConfidenceHigh, "%s:%s: %s", a.User, a.Home, problem)
	}
}

func (a *Account) uid() uint32 {
	if a.UID == nil {
		return 0
	}
	return *a.UID
}

// of leaves the owner out of o when the account's uid is not known:
// there is nothing to compare it with.
func (a *Account) of(o Owned) Owned {
	if a.UID == nil {
		o.UID = nil
	}
	return o
}

func keyAt(k *storage.SSHKey) string {
	if k.Kind == storage.SSHKeyHost {
		return k.Path
	}
	return fmt.Sprintf("%s:%s:%d", k.User, k.Path, k.Line)
}

// everyAddress are from= patterns that match any client.
var everyAddress = []string{"*", "0.0.0.0/0", "::/0"}

func (e *evaluation) authorizedKeys() {
	superusers := map[string]bool{}
	for _, a := range e.audit.Accounts {
		superusers[a.User] = a.UID != nil && *a.UID == 0
	}
	for _, k := range e.keys {
		if k.Kind != storage.SSHKeyAuthorized {
			continue
		}
		at := keyAt(k)
		if weakKey(k.KeyType, k.Bits) {
			e.hit("weak_authorized_key", storage.SeverityHigh, ConfidenceHigh, "%s: %s %d bits %s", at, k.KeyType, k.Bits, k.Fingerprint)
		}
		has := e.keyOptions(at, k)
		limited := has["restrict"] || has["command"] || has["from"]
		if has["cert-authority"] && !has["principals"] {
			e.hit("cert_authority_without_principals", storage.SeverityLow, ConfidenceHigh, "%s: %s", at, k.Fingerprint)
		}
		// Cut options may include one of those.
		if superusers[k.User] && !limited && !k.Truncated {
			e.hit("root_key_unrestricted", storage.SeverityInfo, ConfidenceHigh, "%s: %s", at, k.Fingerprint)
		}
	}
}

// keyOptions judges the options of k and returns their names.
func (e *evaluation) keyOptions(at string, k *storage.SSHKey) map[string]bool {
	has := map[string]bool{}
	for _, o := range k.Options {
		has[o.Name] = true
		e.keyOption(at, o)
	}
	return has
}

func (e *evaluation) keyOption(at string, o storage.SSHKeyOption) {
	switch {
	case !o.Known:
		e.hit("unknown_key_option", storage.SeverityLow, ConfidenceHigh, "%s: option %q", at, o.Name)
	case o.Name == "environment":
		e.hit("key_sets_environment", storage.SeverityLow, ConfidenceHigh, "%s", at)
	case o.Name == "from" && o.Value != nil:
		if slices.ContainsFunc(strings.Split(*o.Value, ","), func(p string) bool {
			return slices.Contains(everyAddress, strings.TrimSpace(p))
		}) {
			e.hit("key_from_matches_everyone", storage.SeverityLow, ConfidenceHigh, "%s", at)
		}
	}
}

// sharedKeys judges keys that are in more than one place.
func (e *evaluation) sharedKeys() {
	users := map[string][]*storage.SSHKey{} // the first key of each user, by fingerprint
	var order []string
	for _, k := range e.keys {
		if k.Kind == storage.SSHKeyHost {
			e.sharedOverHosts("shared_host_key", storage.SeverityHigh, k)
			continue
		}
		same := users[k.Fingerprint]
		if same == nil {
			order = append(order, k.Fingerprint)
			e.sharedOverHosts("shared_authorized_key_hosts", storage.SeverityInfo, k)
		}
		if !slices.ContainsFunc(same, func(o *storage.SSHKey) bool { return o.User == k.User }) {
			users[k.Fingerprint] = append(same, k)
		}
	}
	for _, fp := range order {
		same := users[fp]
		if len(same) < 2 {
			continue
		}
		at := []string{keyAt(same[0]), keyAt(same[1])}
		if len(same) > 2 {
			at = append(at, fmt.Sprintf("%d more users", len(same)-2))
		}
		e.hit("shared_authorized_key_users", storage.SeverityLow, ConfidenceHigh, "%s: %s", strings.Join(at, ", "), fp)
	}
}

func (e *evaluation) sharedOverHosts(rule, severity string, k *storage.SSHKey) {
	if s, ok := e.shared[k.Kind][k.Fingerprint]; ok {
		e.hit(rule, severity, ConfidenceHigh, "%s: %s is also on %d other host(s), such as %s", keyAt(k), k.Fingerprint, s.Hosts, s.Example)
	}
}
