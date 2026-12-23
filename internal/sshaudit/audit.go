// Package sshaudit holds the SSH audit of a host as the server keeps it
// (#444) and the rules that turn it into findings. The rules are pure
// functions of the audit: collecting is internal/inventory's job.
package sshaudit

// Audit is the stored snapshot of one host. The public keys are kept
// apart, in storage's host_ssh_keys.
type Audit struct {
	CollectedAtUnix int64  `json:"collected_at_unix"`
	RulesVersion    int    `json:"rules_version"`
	Config          Config `json:"config"`
	// Accounts are in name order.
	Accounts []*Account `json:"accounts"`
	// Warnings are the collector's notes about no account in
	// particular; those about the sshd configuration are in Config.
	Warnings   []Warning `json:"warnings,omitempty"`
	Errors     []string  `json:"errors,omitempty"`
	UsersTotal int       `json:"users_total"`
	// AuthorizedKeys counts the keys kept.
	AuthorizedKeys int `json:"authorized_keys"`
	// KeysDigest covers the keys, so a changed key changes the
	// snapshot's content hash.
	KeysDigest string `json:"keys_digest"`

	// Incomplete: something on the host is missing from the audit.
	// IncompleteReasons says what, MissingUsers whose data (the first
	// ones; MissingUsersTotal counts all that are known).
	Incomplete        bool     `json:"incomplete"`
	IncompleteReasons []string `json:"incomplete_reasons,omitempty"`
	MissingUsers      []string `json:"missing_users,omitempty"`
	MissingUsersTotal int      `json:"missing_users_total,omitempty"`
}

// Config is the reply of collect_ssh_config.
type Config struct {
	SSHD        SSHD         `json:"sshd"`
	Files       []File       `json:"files" extensions:"x-nullable"`
	MatchBlocks []MatchBlock `json:"match_blocks" extensions:"x-nullable"`
	Settings    []Setting    `json:"settings" extensions:"x-nullable"`
	// What applies to an ordinary user, and to root.
	Effective          Effective   `json:"effective"`
	EffectiveRoot      Effective   `json:"effective_root"`
	ExternalKeySources []KeySource `json:"external_key_sources" extensions:"x-nullable"`
	HostKeys           []HostKey   `json:"host_keys" extensions:"x-nullable"`
	PrivateHostKeys    []File      `json:"private_host_keys" extensions:"x-nullable"`
	Warnings           []Warning   `json:"warnings" extensions:"x-nullable"`
	Truncated          bool        `json:"truncated"`
}

// SSHD is the server binary; Installed is null when it could not be
// told.
type SSHD struct {
	Path          string  `json:"path"`
	Installed     *bool   `json:"installed" extensions:"x-nullable"`
	Version       *string `json:"version" extensions:"x-nullable"`
	ConfigPresent bool    `json:"config_present"`
}

// Owned is who may write something. UID and GID are missing when the
// agent does not report owners.
type Owned struct {
	Mode uint32  `json:"mode"`
	UID  *uint32 `json:"uid,omitempty"`
	GID  *uint32 `json:"gid,omitempty"`
}

// File is a file's state. SHA256 is only set for configuration files
// that were read in full.
type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Owned
}

// MatchBlock is a Match line; Match holds the criteria that must all
// apply, those of the blocks around it included.
type MatchBlock struct {
	File  string   `json:"file"`
	Line  int      `json:"line"`
	Match []string `json:"match" extensions:"x-nullable"`
}

// Setting is a line of the sshd configuration. sshd ignores a Shadowed
// one: an earlier line of the same scope set the keyword.
type Setting struct {
	Keyword  string   `json:"keyword"`
	Value    string   `json:"value"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Match    []string `json:"match" extensions:"x-nullable"`
	Shadowed bool     `json:"shadowed"`
}

// Sources of Effective.
const (
	// SourceSSHD: printed by sshd -T.
	SourceSSHD = "sshd"
	// SourceDerived: worked out from the files and the defaults in
	// sshd_config(5), without the algorithm lists.
	SourceDerived = "derived"
)

// Effective is what sshd uses. Source is "none" when there is nothing
// to report.
type Effective struct {
	// sshd: printed by sshd -T. derived: worked out from the files, without
	// the algorithm lists. none: nothing to report.
	Source   string             `json:"source" enums:"sshd,derived,none"`
	Settings []EffectiveSetting `json:"settings" extensions:"x-nullable"`
}

// EffectiveSetting is one value; Origin is "sshd", "config" or
// "default".
type EffectiveSetting struct {
	Keyword string `json:"keyword"`
	Value   string `json:"value"`
	Origin  string `json:"origin" enums:"sshd,config,default"`
}

// KeySource is a setting that lets keys in from outside
// authorized_keys files.
type KeySource struct {
	Keyword string   `json:"keyword"`
	Value   string   `json:"value"`
	Match   []string `json:"match" extensions:"x-nullable"`
}

// HostKey is a public host key.
type HostKey struct {
	Path        string `json:"path"`
	Type        string `json:"type"`
	Bits        *int64 `json:"bits" extensions:"x-nullable"`
	Fingerprint string `json:"fingerprint"`
}

// Warning is a collector's note. Line is 0 when it is about all of
// Path.
type Warning struct {
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}

// Account is a user and the state of its ~/.ssh.
type Account struct {
	User       string  `json:"user"`
	UID        *uint32 `json:"uid,omitempty"`
	GID        *uint32 `json:"gid,omitempty"`
	Home       string  `json:"home"`
	Shell      string  `json:"shell"`
	LoginShell bool    `json:"login_shell"`
	// Source is "passwd", or "home_dir" for a directory in /home of no
	// account in /etc/passwd.
	Source  string   `json:"source"`
	HomeDir DirState `json:"home_dir"`
	SSHDir  DirState `json:"ssh_dir"`
	// AuthorizedKeys counts the account's keys that were kept.
	AuthorizedKeys      int           `json:"authorized_keys"`
	AuthorizedKeysFiles []File        `json:"authorized_keys_files,omitempty"`
	InvalidKeyLines     []InvalidKeys `json:"invalid_key_lines,omitempty"`
	PrivateKeys         []PrivateKey  `json:"private_keys,omitempty"`
	KnownHosts          []KnownHosts  `json:"known_hosts,omitempty"`
	ClientConfigs       []ClientFile  `json:"client_configs,omitempty"`
	ClientHosts         []ClientHost  `json:"client_hosts,omitempty"`
	Warnings            []Warning     `json:"warnings,omitempty"`
	// Incomplete: some of the account's items were left out.
	Incomplete bool `json:"incomplete,omitempty"`
}

// DirStatusOK is DirState.Status when the directory's mode and owner
// are known; the others are missing, out_of_scope, permission_denied
// and error.
const DirStatusOK = "ok"

// DirState is a directory's state.
type DirState struct {
	Status string `json:"status"`
	Owned
}

// InvalidKeys are Count lines of an authorized keys file, from Line to
// LastLine, that hold no key sshd accepts.
type InvalidKeys struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	LastLine int    `json:"last_line"`
	Count    int    `json:"count"`
	Reason   string `json:"reason"`
}

// PrivateKey is a private key file. Encrypted is null when it could not
// be told.
type PrivateKey struct {
	Path string `json:"path"`
	Owned
	Encrypted *bool `json:"encrypted" extensions:"x-nullable"`
}

// KnownHosts counts a known_hosts file's entries.
type KnownHosts struct {
	File
	Total     int  `json:"total"`
	Hashed    int  `json:"hashed"`
	Truncated bool `json:"truncated"`
}

// ClientFile is a ~/.ssh/config; its blocks are the account's
// ClientHosts.
type ClientFile struct {
	File
	Hosts         int  `json:"hosts"`
	Includes      int  `json:"includes"`
	OtherSettings int  `json:"other_settings"`
	InvalidLines  int  `json:"invalid_lines"`
	Truncated     bool `json:"truncated"`
}

// ClientHost is a block of a ~/.ssh/config. Dropped counts the settings
// the collector does not return the value of, by keyword.
type ClientHost struct {
	File          string         `json:"file"`
	Block         string         `json:"block"`
	Line          int            `json:"line"`
	Patterns      []string       `json:"patterns" extensions:"x-nullable"`
	Hostname      *string        `json:"hostname,omitempty"`
	RemoteUser    *string        `json:"remote_user,omitempty"`
	Port          *string        `json:"port,omitempty"`
	IdentityFiles []string       `json:"identity_files,omitempty"`
	ProxyJump     *string        `json:"proxy_jump,omitempty"`
	Dropped       map[string]int `json:"dropped,omitempty"`
	Truncated     bool           `json:"truncated,omitempty"`
}
