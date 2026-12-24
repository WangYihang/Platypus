package gitrepos

import (
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A host's
// findings follow at its next collection.
const RulesVersion = 1

// Category is the findings' SecurityFinding.Category; with a dot it precedes
// a flag in SecurityFinding.CheckID.
const Category = "git_repositories"

// Flags that are worked out here.
const (
	credentialInConfig = "credential_in_config" //nolint:gosec // G101: a name of a flag
	inWebRoot          = "in_web_root"
)

var rules = hostaudit.NewFlagRules(Category+".", Category,
	map[string]string{
		hostaudit.ConfidenceMedium: "Confidence: medium. Nobody asked the web server: it may not serve the directory, or refuse /.git.",
	},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          credentialInConfig,
		Title:       "The configuration of a repository holds a credential",
		Description: "The address of a remote, or a header that git sends, has a password or token in it. Everyone who can read the configuration can use it, and copies and backups of the directory have it too. The credential itself was not sent to this server.",
		Remediation: "Revoke the credential and take it out: `git remote set-url` with an address without it, or `git config --unset-all` for the header. Use an SSH key or a credential helper.",
	}, Severity: storage.SeverityHigh, Confidence: hostaudit.ConfidenceHigh},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          signWritable,
		Title:       "Any user can change what git runs in a repository",
		Description: "Every user of the host can write to the .git directory or its configuration. Hooks and settings there name programs, which run as whoever uses git in the repository next.",
		Remediation: "Take the permission away with `chmod -R o-w` on the .git directory, and check its hooks and configuration for what does not belong there.",
	}, Severity: storage.SeverityHigh, Confidence: hostaudit.ConfidenceHigh},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          inWebRoot,
		Title:       "A repository is where a web server reads",
		Description: "It is in /var/www. If the web server hands out its .git directory, anyone can download the code with its history, and secrets that were ever in it.",
		Remediation: "Ask the web server for /.git/HEAD. Have it refuse /.git, or deploy the files without the repository.",
	}, Severity: storage.SeverityMedium, Confidence: hostaudit.ConfidenceMedium},
)
