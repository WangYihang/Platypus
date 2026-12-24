package packageaudit

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Pending is what the package manager answers (sys-pkg-linux,
// pending_updates), from the lists the host already has. On Windows the
// collector itself has it.
type Pending struct {
	Manager string `json:"manager"`
	// Unknown says why the updates are not known.
	Unknown         string   `json:"unknown"`
	Updates         []Update `json:"updates"`
	UpdatesTotal    int      `json:"updates_total"`
	SecurityUnknown string   `json:"security_unknown"`
	SecurityTotal   int      `json:"security_total"`
	NotMarkedTotal  int      `json:"not_marked_total"`
	Patches         []Patch  `json:"patches"`
	Keys            []struct {
		PublicKey string `json:"public_key"`
	} `json:"keys"`
	KeysUnknown   string            `json:"keys_unknown"`
	Settings      map[string]string `json:"settings"`
	InstalledUnix int64             `json:"installed_unix"`
}

// managerWindows is Pending.Manager of a Windows host.
const managerWindows = "windows"

// Answered is the answer about updates that the collector gave itself, nil if
// there is none.
func Answered(items []*storage.AuditItem) *Pending {
	for _, it := range items {
		if p, ok := it.Item.(*Pending); ok {
			return p
		}
	}
	return nil
}

// Complete joins what the files say with what the package manager says, flags
// what the rules are about and puts what matters first.
func Complete(items []*storage.AuditItem, p Pending, now time.Time) []*storage.AuditItem {
	var kept []*storage.AuditItem
	var refreshed []*lists
	var settings []Setting
	var repos []*Repository
	for _, it := range items {
		switch v := it.Item.(type) {
		case *lists:
			refreshed = append(refreshed, v)
		case *Setting:
			settings = append(settings, *v)
		case *kernels:
			kept = append(kept, stored("", &Item{Type: TypeRestart, Restart: v.restart()}))
		case *Item:
			if v.Repository != nil {
				v.Repository.apply(p.Settings)
				repos = append(repos, v.Repository)
			}
			kept = append(kept, it)
		}
	}
	updates := p.numbers()
	if oldest := oldestList(refreshed, repos, p.Manager); oldest != nil {
		updates.RefreshedUnix, updates.Repository = oldest.RefreshedUnix, oldest.Repository
	}
	kept = append(kept, stored("", &Item{Type: TypeUpdates, Updates: updates}),
		stored("", &Item{Type: TypeAutomatic, Automatic: automatic(p, settings)}))
	kept = append(kept, p.items()...)

	kept = slices.DeleteFunc(kept, func(it *storage.AuditItem) bool {
		v := it.Item.(*Item)
		v.Flags = v.judge(now)
		it.Flags = v.Flags
		// Of the files only those that others can change matter.
		return v.File != nil && len(v.Flags) == 0
	})
	slices.SortStableFunc(kept, func(a, b *storage.AuditItem) int {
		return cmp.Or(slices.Index(Types, a.Type)-slices.Index(Types, b.Type), cmp.Compare(len(b.Flags), len(a.Flags)))
	})
	return kept
}

// numbers never turns what is not known into a zero.
func (p *Pending) numbers() *Updates {
	u := &Updates{Manager: p.Manager, Unknown: p.Unknown, Security: NotKnown, InstalledUnix: p.InstalledUnix}
	if p.Unknown != "" {
		return u
	}
	u.Total, u.Listed = &p.UpdatesTotal, len(p.Updates)
	switch {
	case p.SecurityUnknown != "" && (p.UpdatesTotal > 0 || p.Manager == "zypper"): // whose patches are not updates
		u.SecurityReason = p.SecurityUnknown
		return u
	case p.NotMarkedTotal > 0:
		u.Security, u.NotMarked = PartlyKnown, p.NotMarkedTotal
	default:
		u.Security = Known
	}
	u.SecurityTotal = &p.SecurityTotal
	return u
}

func (p *Pending) items() []*storage.AuditItem {
	var out []*storage.AuditItem
	for _, v := range p.Patches {
		out = append(out, stored(v.Name, &Item{Type: TypePatch, Patch: &v}))
	}
	for _, v := range p.Updates {
		out = append(out, stored(words(v.Name, v.Available, v.Repository, v.Advisory), &Item{Type: TypeUpdate, Update: &v}))
	}
	for _, v := range p.Keys {
		k := &Key{Manager: p.Manager, AllRepositories: true}
		k.read(formatOpenPGP, v.PublicKey)
		out = append(out, stored(k.words(), &Item{Type: TypeKey, Key: k}))
	}
	return out
}

// oldestList is that of the repositories in use: a repository that was removed
// may leave its list.
func oldestList(all []*lists, repos []*Repository, manager string) *lists {
	if manager == "" {
		return nil
	}
	enabled := map[string]bool{"": true}
	for _, r := range repos {
		enabled[r.Name] = enabled[r.Name] || r.Enabled
	}
	all = slices.DeleteFunc(all, func(l *lists) bool {
		return l.Manager != manager || !enabled[l.Repository]
	})
	if len(all) == 0 {
		return nil
	}
	return slices.MinFunc(all, func(a, b *lists) int { return cmp.Compare(a.RefreshedUnix, b.RefreshedUnix) })
}

// unsigned are the settings of apt that turn the check off for every
// repository.
var unsigned = []string{"APT::Get::AllowUnauthenticated", "Acquire::AllowInsecureRepositories"}

func (r *Repository) apply(settings map[string]string) {
	for _, name := range unsigned {
		if r.Manager == "apt" && r.Signed != "no" && on(settings[name]) {
			r.Signed, r.Setting = "no", name+"="+settings[name]
		}
	}
}

// on is how apt, dnf and systemd say yes; apt also with a number of days.
func on(value string) bool {
	return !slices.Contains([]string{"", "0", "no", "false", "off", "never", "without", "disable"}, strings.ToLower(value))
}

const (
	listsPeriodic   = "APT::Periodic::Update-Package-Lists"
	installPeriodic = "APT::Periodic::Unattended-Upgrade"
)

// Timers and jobs that install updates, and those that only refresh lists or
// download.
var (
	installs  = []string{"dnf-automatic-install.timer", "transactional-update.timer", "online_update"}
	refreshes = []string{"dnf-makecache.timer", "dnf-automatic-download.timer", "packagekit-background.timer"}
	// automaticDNF does what its configuration says.
	automaticDNF = []string{"dnf-automatic.timer", "dnf5-automatic.timer"}
)

func automatic(p Pending, settings []Setting) *Automatic {
	has := map[string]string{}
	for _, s := range settings {
		has[s.Name] = s.Value
	}
	for _, name := range slices.Sorted(maps.Keys(p.Settings)) {
		if name == listsPeriodic || name == installPeriodic {
			settings = append(settings, Setting{Name: name, Value: p.Settings[name]})
		}
	}
	if settings == nil {
		settings = []Setting{}
	}
	state := automaticOthers(has)
	switch {
	case p.Manager == "" || p.Manager == "apt" && p.Unknown != "" && p.Settings == nil:
		state = NotKnown
	case p.Manager == "apt":
		state = automaticAPT(p.Settings, has)
	case p.Manager == managerWindows:
		state = automaticWindows(has)
	}
	return &Automatic{State: state, Settings: settings}
}

func automaticOthers(has map[string]string) string {
	found := func(names []string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return has[n] != "" })
	}
	switch {
	case found(installs) || found(automaticDNF) && on(has["apply_updates"]):
		return On
	case found(refreshes) || found(automaticDNF):
		return ListsOnly
	}
	return Off
}

// automaticAPT: a setting works only with its timer. Without systemd a cron job
// that is not looked at does the same.
func automaticAPT(settings, has map[string]string) string {
	install, refresh := on(settings[installPeriodic]), on(settings[listsPeriodic])
	switch {
	case install && has["apt-daily-upgrade.timer"] != "":
		return On
	case install:
		return NotKnown
	case refresh && has["apt-daily.timer"] != "":
		return ListsOnly
	case refresh:
		return NotKnown
	}
	return Off
}

// automaticWindows: a service that is turned off (4) does nothing, whatever
// the notification level says, which follows the policy of a domain.
func automaticWindows(has map[string]string) string {
	if has["wuauserv.Start"] == "4" {
		return Off
	}
	switch has["NotificationLevel"] {
	case "1":
		return Off
	case "2", "3":
		return ListsOnly
	case "4":
		return On
	}
	return NotKnown
}
