package settings

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/website"
)

// SettingDescriptor is the UI-facing projection of a single setting.
// It carries everything the Web UI needs to render the row: label,
// description, type (for input widget selection), current effective
// value, and whether that effective value came from the DB, YAML, or
// hardcoded default.
type SettingDescriptor struct {
	Key  string `json:"key"`
	Type string `json:"type" enums:"duration_seconds,bool,string,int,string_list,choice"`
	// Options are the values of a choice.
	Options []string `json:"options,omitempty"`

	Section      string `json:"section"`
	Label        string `json:"label"`
	Description  string `json:"description"`
	DefaultValue any    `json:"default"`
	YAMLValue    any    `json:"yaml,omitempty"`
	DBValue      any    `json:"db,omitempty"`
	Effective    any    `json:"effective"`
	Source       string `json:"source" enums:"default,yaml,db"` // "db" | "yaml" | "default"
}

// descriptorMeta is the static metadata for each registered setting.
// Dynamic values (Effective, DBValue, YAMLValue, DefaultValue) are
// computed at describe time by the registry.
type descriptorMeta struct {
	Key         string
	Type        string
	Section     string
	Label       string
	Description string
	Options     []string // of a typeChoice
}

var allDescriptors = []descriptorMeta{
	{
		Key:         KeyAuthPATDefaultTTL,
		Type:        typeDurationSeconds,
		Section:     "auth",
		Label:       "PAT default TTL",
		Description: "Default lifetime of a minted PAT when the admin doesn't specify one, in seconds.",
	},
	{
		Key:         KeyAuthRequireSecondFactor,
		Type:        typeChoice,
		Section:     "auth",
		Label:       "Require a second factor",
		Description: "Who must have a second factor. Somebody without one can only set one up after signing in. It applies at once.",
		Options:     []string{secondfactor.RequireNobody, secondfactor.RequireAdministrators, secondfactor.RequireEverybody},
	},
	{
		Key:         KeyAuthMinPasswordLength,
		Type:        typeInt,
		Section:     "auth",
		Label:       "Shortest password (characters)",
		Description: "A new password needs at least this many characters, 8 to 64. Passwords that were set before go on working.",
	},
	{
		Key:         KeyDistributorChannel,
		Type:        typeString,
		Section:     "distributor",
		Label:       "Default release channel",
		Description: "Channel shipped in agent install scripts (e.g. stable, beta, dev).",
	},
	{
		Key:         KeyDistributorPresignedTTL,
		Type:        typeDurationSeconds,
		Section:     "distributor",
		Label:       "Presigned URL TTL",
		Description: "How long S3 presigned download links stay valid, in seconds. Inert on the built-in filesystem store, which streams artifact bytes directly; applies once an object-store backend is configured.",
	},
	{
		Key:         KeyAuditRetentionDays,
		Type:        typeInt,
		Section:     "audit",
		Label:       "Retention (days)",
		Description: "Delete audit entries older than this many days. 0 = keep forever.",
	},
	{
		Key:         KeyNewVersionNotice,
		Type:        typeBool,
		Section:     "updates",
		Label:       "Tell administrators about new versions",
		Description: "The server asks GitHub once a day which versions of Platypus there are. It sends nothing about itself; GitHub sees the address the request comes from.",
	},
	{
		Key:         KeyBackupWarnDays,
		Type:        typeInt,
		Section:     "backup",
		Label:       "Warn when the last backup is older than (days)",
		Description: "Administrators see a warning when platypus-server backup did not run for this many days, or never. 0 = no warning, for example when you back up the whole disk.",
	},
	{
		Key:         KeyBulkTaskRetentionDays,
		Type:        typeInt,
		Section:     "bulk_tasks",
		Label:       "Finished task retention (days)",
		Description: "Delete finished tasks, with the output of their commands, older than this many days. 0 = keep forever.",
	},
	{
		Key:         KeyAlertRetentionDays,
		Type:        typeInt,
		Section:     "alerts",
		Label:       "Finished alert retention (days)",
		Description: "Delete resolved alerts, and acknowledged ones about something that happened, older than this many days. 0 = keep forever.",
	}, {
		Key:         KeyAlertTimeZone,
		Type:        typeString,
		Section:     "alerts",
		Label:       "Time zone of new channels",
		Description: "The times in messages to a new channel are in this time zone, such as Europe/Berlin, unless whoever adds it chooses another. Empty: UTC.",
	},

	{
		Key:         KeyResumableJobRetentionDays,
		Type:        typeInt,
		Section:     "resumable",
		Label:       "Finished job retention (days)",
		Description: "Delete finished (done / failed / cancelled) resumable jobs older than this many days. 0 = keep forever.",
	},
	{
		Key:         KeyClosedSessionRetentionDays,
		Type:        typeInt,
		Section:     "sessions",
		Label:       "Closed session retention (days)",
		Description: "Delete closed (disconnected) sessions older than this many days. 0 = keep forever.",
	},
	{
		Key:         KeyInventoryHistoryRetentionDays,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Command history retention (days)",
		Description: "Delete collected command history entries not seen on their host for this many days. 0 = keep forever.",
	},
	{
		Key:         KeyInventoryHistoryMaxEntriesPerHost,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Command history cap per host",
		Description: "Keep at most this many command history entries per host; the least recently seen are deleted first. 0 = no cap.",
	},
	{
		Key:         KeyInventoryAuthEventsRetentionDays,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Login event retention (days)",
		Description: "Delete logins, failed logins, sudo and su older than this many days. 0 = keep forever.",
	},
	{
		Key:         KeyInventoryAuthEventsMaxPerHost,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Login event cap per host",
		Description: "Keep at most this many login events per host; the oldest are deleted first. 0 = no cap.",
	},
	{
		Key:         KeyInventoryChangesRetentionDays,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Change retention (days)",
		Description: "Delete what changed between collections after this many days. 0 = keep forever.",
	},
	{
		Key:         KeyInventoryNeighboursRetentionDays,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Network machine retention (days)",
		Description: "Delete machines on the networks of the hosts, and their addresses, that no host saw for this many days, but not a machine marked as expected. 0 = keep forever.",
	},
	{
		Key:         KeyInventoryBackupHistoryRetention,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Backup history retention (days)",
		Description: "Delete what the backup checks found (path, size, time) after this many days, but not the newest of each check on a host. No backup is touched. 0 = keep forever.",
	},
	{
		Key:         KeyInventoryChangesMaxPerHost,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Change cap per host",
		Description: "Keep at most this many changes per host; the oldest are deleted first. 0 = no cap.",
	},
	{
		Key:         KeyInventoryFileVersionsRetention,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Watched file version retention (days)",
		Description: "Delete versions of watched files and their contents after this many days. The current and the accepted version always stay. 0 = keep forever.",
	},
	{
		Key:         KeyInventoryScheduleIntervalHours,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Scheduled collection interval (hours)",
		Description: "Re-collect the environment and command history of connected hosts this often. 0 = collect nothing on a schedule, only on connect and on demand; that includes the SSH audit, login events, network security and hardware.",
	},
	{
		Key:         KeyInventoryAccessIntervalHours,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "SSH audit, login, network and hardware collection interval (hours)",
		Description: "Re-collect the SSH audit, login events and network security (listening ports, firewall, certificates) and hardware of connected hosts this often. Alerts on them can be this late. 0 = only on connect and on demand.",
	},
	{
		Key:         KeyInventoryServicesIntervalMinutes,
		Type:        typeInt,
		Section:     "inventory",
		Label:       "Service collection interval (minutes)",
		Description: "Look for failed and restarting services of connected Linux hosts this often. Alerts on them can be this late. 0 = only on connect and on demand.",
	},
	{
		Key:         KeyEnrollmentRequireApproval,
		Type:        typeBool,
		Section:     "enrollment",
		Label:       "Require admin approval",
		Description: "When on, fresh agent enrollments land in `pending` and can't open a link until an admin approves them. Enrollment tokens created with auto_approve=true bypass this regardless of the global setting.",
	},
	{
		Key:         KeyPluginsAllowUnknownPublishers,
		Type:        typeBool,
		Section:     "plugins",
		Label:       "Allow unknown plugin publishers",
		Description: "When off, installing a plugin signed by a publisher key that is not trusted (Plugin publishers; the system key and keys the marketplace lists are trusted implicitly) is refused. Off on fresh deployments; deployments upgraded from before it was added start with it on.",
	},
	{
		Key:         KeyPluginsOfficialIndex,
		Type:        typeBool,
		Section:     "plugins",
		Label:       "Official plugin directory",
		Description: "When on, the Marketplace page lists the plugins of the official directory, and the server asks the Platypus website for the list once a day. The website then sees the address of this server. A plugin index set with PLATYPUS_PLUGIN_INDEX is used instead.",
	},
	{
		Key:         KeyRecordingsEnabled,
		Type:        typeBool,
		Section:     "recordings",
		Label:       "Record terminals and desktops",
		Description: "When off, new terminal sessions are not recorded (no file, no Recordings entry), and neither are desktops: the page says so before they open. Sessions already being recorded finish recording; existing recordings stay viewable.",
	},
	{
		Key:         KeyRecordingsRetentionDays,
		Type:        typeInt,
		Section:     "recordings",
		Label:       "Retention (days)",
		Description: "Delete finished recordings (the files in the object store and the entry) that started more than this many days ago. Checked hourly; recordings still in progress are never deleted. 0 (the default) = keep forever; 90 is a reasonable bound.",
	},
	{
		Key:         KeyReportRetentionDays,
		Type:        typeInt,
		Section:     "reports",
		Label:       "Host report retention (days)",
		Description: "Delete reports on hosts made more than this many days ago. Checked hourly. 0 (the default) = keep forever.",
	},
	{
		Key:         KeyInspectionRetentionDays,
		Type:        typeInt,
		Section:     "inspections",
		Label:       "Inspection run retention (days)",
		Description: "Delete runs of inspections, with their results, that ended more than this many days ago. Checked hourly. 0 (the default) = keep forever. A run stores one row per host and one more per check that did not pass: a daily run on 1,000 hosts with two such checks each adds about 1.1 million rows a year.",
	},
	{
		Key:         KeyUploadKeepDays,
		Type:        typeInt,
		Section:     "uploads",
		Label:       "Unfinished upload retention (days)",
		Description: "Give up an upload, and delete its data on the host, after this many days without progress: 1 to 90. For uploads started from now on.",
	},
	{
		Key:         KeyUploadMaxSizeMB,
		Type:        typeInt,
		Section:     "uploads",
		Label:       "Largest upload (MB)",
		Description: "Refuse to upload larger files to a host. 0 (the default) = only the host's free space limits them.",
	},
	{
		Key:         KeyMetricsIntervalMinutes,
		Type:        typeInt,
		Section:     "metrics",
		Label:       "Interval (minutes)",
		Description: "Record the CPU, memory, disk and network usage of each host this often, 60 at most. 0 = record nothing.",
	},
	{
		Key:         KeyMetricsMinutesRetentionDays,
		Type:        typeInt,
		Section:     "metrics",
		Label:       "Detailed usage retention (days)",
		Description: "After this many days only one average and maximum an hour is kept. 0 = keep everything forever.",
	},
	{
		Key:         KeyMetricsHoursRetentionDays,
		Type:        typeInt,
		Section:     "metrics",
		Label:       "Hourly usage retention (days)",
		Description: "Delete hourly usage older than this many days. 0 = keep forever.",
	},
	{
		Key:         KeyServerAddresses,
		Type:        typeStringList,
		Section:     "server",
		Label:       "Addresses of this server",
		Description: "HOST:PORT, one per line. New install commands use the first, and agents may use every one. The address of --external-addr always works.",
	},
	{
		Key:         KeyRelayEnabled,
		Type:        typeBool,
		Section:     "relay",
		Label:       "Reach hosts through other hosts",
		Description: "Lets hosts of projects that turn it on carry the connections of hosts that cannot reach the server. Turning it off cuts those hosts off, and join keys without the server's address stop working.",
	},
	{
		Key:         KeyDirectEnabled,
		Type:        typeBool,
		Section:     "direct",
		Label:       "Direct connections",
		Description: "In projects that turn it on, platypus-cli cp copies large files directly between the user's computer and the host when that is faster. The server still decides who may, and logs it. The two learn each other's IP addresses.",
	},
	{
		Key:         KeyPublicAddressWebsites,
		Type:        typeBool,
		Section:     "public_address",
		Label:       "Ask websites",
		Description: "Agents ask api.ipify.org, else ident.me, for the public address of their host if neither the connection to the server nor STUN tells it. Turning it off can leave hosts without a public address.",
	},
	{
		Key:         KeyPublicAddressSTUNServers,
		Type:        typeStringList,
		Section:     "public_address",
		Label:       "Other STUN servers",
		Description: "Agents also ask these for their public address over UDP, for example stun.example.com:3478. At most 5, one per line. They see the addresses of the hosts.",
	},
	{
		Key:         KeyTunnelsEnabled,
		Type:        typeBool,
		Section:     "tunnels",
		Label:       "Port forwarding",
		Description: "Lets projects that turn it on forward ports through their hosts, to the targets each project allows. Turning it off ends every open tunnel.",
	},
	{
		Key:         KeyTunnelsMaxPerUser,
		Type:        typeInt,
		Section:     "tunnels",
		Label:       "Tunnels per user",
		Description: "How many tunnels a user may have open. 0 = no limit.",
	},
	{
		Key:         KeyTunnelsMaxPerHost,
		Type:        typeInt,
		Section:     "tunnels",
		Label:       "Tunnels per host",
		Description: "How many tunnels may be open through one host. 0 = no limit.",
	},
	{
		Key:         KeyTunnelsMaxPerServer,
		Type:        typeInt,
		Section:     "tunnels",
		Label:       "Tunnels in all",
		Description: "How many tunnels may be open on the server. 0 = no limit.",
	},
	{
		Key:         KeyTunnelsConnectionIdleMinutes,
		Type:        typeInt,
		Section:     "tunnels",
		Label:       "Idle connection ends after (minutes)",
		Description: "A forwarded connection without a byte in either direction for this long ends. 0 = never.",
	},
	{
		Key:         KeyTunnelsIdleMinutes,
		Type:        typeInt,
		Section:     "tunnels",
		Label:       "Unused tunnel ends after (minutes)",
		Description: "A tunnel without a connection for this long ends. 0 = never.",
	},
	{
		Key:         KeyTunnelsMaxHours,
		Type:        typeInt,
		Section:     "tunnels",
		Label:       "Longest life of a tunnel (hours)",
		Description: "A tunnel ends after this time, also in use. 0 = no limit.",
	},
	{
		Key:         KeyDesktopsEnabled,
		Type:        typeBool,
		Section:     "desktops",
		Label:       "Remote desktop",
		Description: "Lets projects that turn it on show the desktops of their hosts in the browser. Turning it off ends every open desktop.",
	},
	{
		Key:         KeyVulnerabilitiesEnabled,
		Type:        typeBool,
		Section:     "vulnerabilities",
		Label:       "Known vulnerabilities",
		Description: "Compare the installed packages of the hosts with what their distributions publish about vulnerabilities. The comparison is done on this server: the lists of packages do not leave it. Turning it off deletes the results and what was downloaded, but not what was marked as expected.",
	},
	{
		Key:         KeyVulnerabilitiesDownload,
		Type:        typeBool,
		Section:     "vulnerabilities",
		Label:       "Download the data",
		Description: "While known vulnerabilities are on: get the files once a day from osv-vulnerabilities.storage.googleapis.com and security-metadata.canonical.com, for the distributions that the hosts have. They then see the address of this server. When off, only files that somebody copied into the directory vulnerabilities of the data directory are read.",
	},
}

// descriptors are the settings there are on this server: the official plugin
// directory needs the address of the website.
func descriptors() []descriptorMeta {
	if website.Address != "" {
		return allDescriptors
	}
	return slices.DeleteFunc(slices.Clone(allDescriptors), func(m descriptorMeta) bool { return m.Key == KeyPluginsOfficialIndex })
}

func descriptor(key string) (descriptorMeta, bool) {
	for _, m := range descriptors() {
		if m.Key == key {
			return m, true
		}
	}
	return descriptorMeta{}, false
}

// DescribeAll returns a snapshot of every registered setting with its
// current effective value, YAML fallback, DB override (if any), and
// the hardcoded default. Never returns an error for a single key — if
// the DB row fails to parse, that key reports source="default" (or
// "yaml" if applicable).
func (r *Registry) DescribeAll(ctx context.Context) ([]SettingDescriptor, error) {
	out := make([]SettingDescriptor, 0, len(allDescriptors))
	for _, m := range descriptors() {
		d := SettingDescriptor{
			Key:         m.Key,
			Type:        m.Type,
			Section:     m.Section,
			Label:       m.Label,
			Options:     m.Options,
			Description: m.Description,
		}
		d.DefaultValue = r.describeDefault(m)
		d.YAMLValue = r.describeYAML(m)
		d.DBValue = r.describeDB(ctx, m)
		d.Effective = r.describeEffective(m)
		switch {
		case d.DBValue != nil:
			d.Source = "db"
		case d.YAMLValue != nil:
			d.Source = "yaml"
		default:
			d.Source = "default"
		}
		out = append(out, d)
	}
	return out, nil
}

// intDefaults holds the hardcoded default of every plain-integer
// setting. describeDefault / describeEffective handle these keys
// generically so adding one does not grow their switches.
var intDefaults = map[string]int{
	KeyAuthMinPasswordLength:             user.DefaultMinPasswordLength,
	KeyAuditRetentionDays:                DefaultAuditRetentionDays,
	KeyResumableJobRetentionDays:         DefaultResumableJobRetentionDays,
	KeyClosedSessionRetentionDays:        DefaultClosedSessionRetentionDays,
	KeyInventoryHistoryRetentionDays:     DefaultInventoryHistoryRetentionDays,
	KeyInventoryHistoryMaxEntriesPerHost: DefaultInventoryHistoryMaxEntriesPerHost,
	KeyInventoryAuthEventsRetentionDays:  DefaultInventoryAuthEventsRetentionDays,
	KeyInventoryAuthEventsMaxPerHost:     DefaultInventoryAuthEventsMaxPerHost,
	KeyInventoryChangesRetentionDays:     DefaultInventoryChangesRetentionDays,
	KeyInventoryFileVersionsRetention:    DefaultInventoryFileVersionsRetention,
	KeyInventoryNeighboursRetentionDays:  DefaultInventoryNeighboursRetentionDays,
	KeyInventoryBackupHistoryRetention:   DefaultInventoryBackupHistoryRetention,
	KeyInventoryChangesMaxPerHost:        DefaultInventoryChangesMaxPerHost,
	KeyInventoryScheduleIntervalHours:    DefaultInventoryScheduleIntervalHours,
	KeyInventoryAccessIntervalHours:      DefaultInventoryAccessIntervalHours,
	KeyInventoryServicesIntervalMinutes:  DefaultInventoryServicesIntervalMinutes,
	KeyRecordingsRetentionDays:           DefaultRecordingsRetentionDays,
	KeyBulkTaskRetentionDays:             DefaultBulkTaskRetentionDays,
	KeyAlertRetentionDays:                DefaultAlertRetentionDays,
	KeyBackupWarnDays:                    DefaultBackupWarnDays,
	KeyReportRetentionDays:               DefaultReportRetentionDays,
	KeyInspectionRetentionDays:           DefaultInspectionRetentionDays,
	KeyUploadKeepDays:                    DefaultUploadKeepDays,
	KeyUploadMaxSizeMB:                   DefaultUploadMaxSizeMB,
	KeyMetricsIntervalMinutes:            DefaultMetricsIntervalMinutes,
	KeyMetricsMinutesRetentionDays:       DefaultMetricsMinutesRetentionDays,
	KeyMetricsHoursRetentionDays:         DefaultMetricsHoursRetentionDays,
	KeyTunnelsMaxPerUser:                 DefaultTunnelsMaxPerUser,
	KeyTunnelsMaxPerHost:                 DefaultTunnelsMaxPerHost,
	KeyTunnelsMaxPerServer:               DefaultTunnelsMaxPerServer,
	KeyTunnelsConnectionIdleMinutes:      DefaultTunnelsConnectionIdleMinutes,
	KeyTunnelsIdleMinutes:                DefaultTunnelsIdleMinutes,
	KeyTunnelsMaxHours:                   DefaultTunnelsMaxHours,
}

// boolDefaults are the hardcoded defaults of the plain boolean
// settings, described generically.
var boolDefaults = map[string]bool{
	KeyEnrollmentRequireApproval:     DefaultEnrollmentRequireApproval,
	KeyPluginsAllowUnknownPublishers: DefaultPluginsAllowUnknownPublishers,
	KeyPluginsOfficialIndex:          DefaultPluginsOfficialIndex,
	KeyNewVersionNotice:              DefaultNewVersionNotice,
	KeyRecordingsEnabled:             DefaultRecordingsEnabled,
	KeyTunnelsEnabled:                DefaultTunnelsEnabled,
	KeyDesktopsEnabled:               DefaultDesktopsEnabled,
	KeyRelayEnabled:                  DefaultRelayEnabled,
	KeyDirectEnabled:                 DefaultDirectEnabled,
	KeyPublicAddressWebsites:         DefaultPublicAddressWebsites,
	KeyVulnerabilitiesEnabled:        DefaultVulnerabilitiesEnabled,
	KeyVulnerabilitiesDownload:       DefaultVulnerabilitiesDownload,
}

// intSetting resolves a plain-integer setting with its registered
// hardcoded default as the fallback.
func (r *Registry) intSetting(key string) int {
	return r.getInt(key, func() int { return intDefaults[key] })
}

func (r *Registry) describeDefault(m descriptorMeta) any {
	if n, ok := intDefaults[m.Key]; ok {
		return int64(n)
	}
	if b, ok := boolDefaults[m.Key]; ok {
		return b
	}
	switch m.Key {
	case KeyPublicAddressSTUNServers:
		return []string{}
	case KeyAuthPATDefaultTTL:
		return int64(DefaultPATDefaultTTL.Seconds())
	case KeyAuthRequireSecondFactor:
		return secondfactor.RequireNobody
	case KeyDistributorChannel:
		return DefaultDistributorChannel
	case KeyAlertTimeZone:
		return ""
	case KeyServerAddresses:
		if r.cfg == nil || r.cfg.ExternalAddr == "" {
			return []string{}
		}
		return []string{r.cfg.ExternalAddr}
	case KeyDistributorPresignedTTL:
		return int64(DefaultPresignedTTL.Seconds())
	}
	return nil
}

// describeYAML is the value from the configuration of the server, which has
// none of these settings any more: always nil. The field stays in the payload
// for the UI.
func (r *Registry) describeYAML(m descriptorMeta) any {
	return nil
}

// describeDB returns the parsed DB value for m.Key if an override
// exists, nil otherwise.
func (r *Registry) describeDB(ctx context.Context, m descriptorMeta) any {
	if r.db == nil {
		return nil
	}
	row, err := r.db.AdminSettings().Get(ctx, m.Key)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		return nil
	}
	switch m.Type {
	case typeDurationSeconds, typeInt:
		var n int64
		if json.Unmarshal([]byte(row.Value), &n) == nil {
			return n
		}
	case typeBool:
		var b bool
		if json.Unmarshal([]byte(row.Value), &b) == nil {
			return b
		}
	case typeString, typeChoice:
		var s string
		if json.Unmarshal([]byte(row.Value), &s) == nil {
			return s
		}
	case typeStringList:
		var l []string
		if json.Unmarshal([]byte(row.Value), &l) == nil {
			if l == nil {
				l = []string{}
			}
			return l
		}
	}
	return nil
}

func (r *Registry) describeEffective(m descriptorMeta) any {
	if _, ok := intDefaults[m.Key]; ok {
		return int64(r.intSetting(m.Key))
	}
	if b, ok := boolDefaults[m.Key]; ok {
		return r.getBool(m.Key, func() bool { return b })
	}
	switch m.Key {
	case KeyPublicAddressSTUNServers:
		if p, err := r.PublicAddress(context.Background()); err == nil && p.STUNServers != nil {
			return p.STUNServers
		}
		return []string{}
	case KeyAuthPATDefaultTTL:
		return int64(r.PATDefaultTTL().Seconds())
	case KeyAuthRequireSecondFactor:
		if v, err := r.RequireSecondFactor(context.Background()); err == nil {
			return v
		}
	case KeyDistributorChannel:
		return r.DistributorChannel()
	case KeyAlertTimeZone:
		return r.AlertTimeZone()
	case KeyServerAddresses:
		return r.Addresses(context.Background())
	case KeyDistributorPresignedTTL:
		return int64(r.DistributorPresignedTTL().Seconds())
	}
	return nil
}
