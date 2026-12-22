package credentialfiles

import (
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A host's
// findings follow at its next collection.
const RulesVersion = 1

// Category is the findings' SecurityFinding.Category; with a dot it precedes
// a flag in SecurityFinding.CheckID.
const Category = "credential_files"

const (
	high    = storage.SeverityHigh
	medium  = storage.SeverityMedium
	low     = storage.SeverityLow
	certain = hostaudit.ConfidenceHigh
)

// Flags that File.severity judges by more than the rule.
const (
	readableByEveryone = "readable_by_everyone"
	readableByGroup    = "readable_by_group"
)

const newSecret = " If others use this host, replace the credential too: they may have read it." //nolint:gosec // G101: advice, not a secret

// rules has one rule per flag of the collector.
var rules = hostaudit.NewFlagRules(Category+".", Category,
	map[string]string{
		hostaudit.ConfidenceMedium: "Confidence: medium. A file of this name may hold no credential, or a directory above it that could not be looked at keeps others out.",
	},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          readableByEveryone,
		Title:       "Any user can read a credential file",
		Description: "The mode lets every user of the host read the file, and so does every directory above it. A service that is broken into can use the credential.",
		Remediation: "Close it with `chmod 600`, or give it to the one group that needs it." + newSecret,
	}, Severity: high, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "writable_by_everyone",
		Title:       "Any user can replace a credential file",
		Description: "The file, or a directory above it, can be written by every user. Any of them can put a credential or a setting of their own there, and tools of the owner then use it.",
		Remediation: "Remove the write permission with `chmod o-w` from the file and the directories above it, and check that the content is what you expect.",
	}, Severity: high, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "owned_by_other",
		Title:       "Another user owns a credential file in a home",
		Description: "The file is in a user's home but belongs to an account that is neither that user nor root. That account can read and change it.",
		Remediation: "Set the owner with `chown`, and find out how the file got there." + newSecret,
	}, Severity: high, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "writable_by_group",
		Title:       "A group can change a credential file",
		Description: "The file can be written by a group that has more members than its owner, or may have.",
		Remediation: "Remove the write permission with `chmod g-w`, or check who is in the group.",
	}, Severity: medium, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          readableByGroup,
		Title:       "A group can read a credential file",
		Description: "The file can be read by a group that has more members than its owner, or may have. For a group of a service (gid under 1000) that is often intended, so it is rated lower.",
		Remediation: "Check who is in the group, or close the file with `chmod g-r`.",
	}, Severity: medium, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "owner_has_no_account",
		Title:       "A credential file belongs to an account that is not there",
		Description: "No account in /etc/passwd has the file's uid. The next account that is given this uid gets the credential. Accounts from a directory service such as LDAP are not in /etc/passwd.",
		Remediation: "Delete the file if its user is gone, and revoke the credential; else set the owner with `chown`.",
	}, Severity: medium, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "protected_by_directory_only",
		Title:       "Only a closed directory protects a credential file",
		Description: "The file itself is open to every user. A directory above it keeps them out, until the file is copied or moved or the directory is opened.",
		Remediation: "Close the file too, with `chmod 600`.",
	}, Severity: low, Confidence: certain},
)

// Flags lists the rules that a flag of the collector names.
func Flags() []string { return rules.Flags() }
