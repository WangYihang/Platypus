package sshaudit

import "slices"

// harmlessWarnings are the warnings about an account that do not mean
// that some of its authorized keys may be missing.
var harmlessWarnings = []string{
	"authorized_keys_file_uncertain", "directory_too_large", "missing", "private_key_in_config", "subdirectories_not_searched",
}

// UnreadAccounts names the accounts some of whose authorized keys the audit
// may lack.
func (a *Audit) UnreadAccounts() []string {
	out := slices.Clone(a.MissingUsers)
	for _, acc := range a.Accounts {
		if acc.Incomplete || slices.ContainsFunc(acc.Warnings, func(w Warning) bool { return !slices.Contains(harmlessWarnings, w.Code) }) {
			out = append(out, acc.User)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// commandKeywords are the sshd settings whose value is a command, or sets
// variables: a secret may be in it.
var commandKeywords = []string{"forcecommand", "authorizedkeyscommand", "authorizedprincipalscommand", "subsystem", "setenv"}

// PrivateKeyword says that the value of an sshd setting may hold a secret.
func PrivateKeyword(keyword string) bool { return slices.Contains(commandKeywords, keyword) }
