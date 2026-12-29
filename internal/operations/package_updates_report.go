package operations

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/vulnerabilities"
)

// PackageChange is one package that an update changes: a new one has no From,
// one that is removed no To.
type PackageChange struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// PackageUpdates is what a check found on a host, or what an install did.
type PackageUpdates struct {
	// Phase is what the host does now; absent once it is done.
	Phase string `json:"phase,omitempty" enums:"starting,refreshing,waiting,checking,installing,collecting,restarting"`
	// Manager is the package manager of the host.
	Manager string `json:"manager,omitempty" enums:"apt,dnf"`
	// Updated, Added and Removed count the packages in Changes.
	Updated int `json:"updated"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
	// Changes are the packages, on a single host only.
	Changes []PackageChange `json:"changes,omitempty"`
	// Held are packages held back on the host, which are left as they are.
	Held []string `json:"held,omitempty"`
	// KeptFiles are configuration files that were changed on the host and
	// stayed; the package's own version is beside each.
	KeptFiles []string `json:"kept_files,omitempty"`
	// ListsFailed: a repository did not answer, so updates may be missing.
	ListsFailed bool `json:"lists_failed,omitempty"`
	// Restart says whether the host needs one after an install, or had it.
	Restart string `json:"restart,omitempty" enums:"needed,not_needed,not_known,done"`
	// Log is the end of what the package manager wrote, on a single host only.
	Log string `json:"log,omitempty"`
	// Fix is there when the task is for a vulnerability.
	Fix *PackageFix `json:"fix,omitempty"`
	// Run names the run on the host, for a retry to find it again.
	Run string `json:"run,omitempty"`
}

// States of a run on a host (package_updates.sh).
const (
	updateRunGone  = "gone"
	updateRunEnded = "ended"
)

// updateReport is an answer of package_updates.sh to a poll.
type updateReport struct {
	state, phase string
	code         int
	PackageUpdates

	// These are there for a vulnerability only: pinned are packages to update that
	// are held back, blockers those that the update would remove, uses the services
	// with an old version, reboot that the host asks for a restart because of the
	// update, and noKernel that no package brings a new kernel.
	pinned, blockers, uses []string
	reboot, noKernel       bool
	// sources says of the new packages what they were built from.
	sources map[string]vulnerabilities.Package
}

// wait is what has to be restarted to use the new version.
func (r *updateReport) wait() storage.VulnerabilityWait {
	switch {
	case r.reboot || slices.Contains(r.uses, "init"):
		return storage.VulnerabilityWait{Waits: storage.WaitsForHost, Services: r.uses}
	case len(r.uses) > 0:
		return storage.VulnerabilityWait{Waits: storage.WaitsForServices, Services: r.uses}
	}
	return storage.VulnerabilityWait{}
}

func parseUpdateReport(out string) updateReport {
	var (
		r   updateReport
		dnf dnfPlan
		// known has versions for dnf's plan, was and now what an install changed.
		known, was, now = map[string][]string{}, map[string][]string{}, map[string][]string{}
	)
	head, log, _ := strings.Cut(out, "\nlog\n")
	words := map[string]*string{"state": &r.state, "phase": &r.phase, "manager": &r.Manager}
	lists := map[string]*[]string{"held": &r.Held, "kept": &r.KeptFiles, "pinned": &r.pinned, "blocker": &r.blockers, "uses": &r.uses}
	r.Log = strings.ToValidUTF8(strings.TrimSpace(log), "?")
	for line := range strings.Lines(head) {
		key, value, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		if word := words[key]; word != nil {
			*word = value
		} else if list := lists[key]; list != nil {
			*list = append(*list, value)
		}
		switch key {
		case "code":
			r.code, _ = strconv.Atoi(value)
		case "note":
			r.ListsFailed = r.ListsFailed || value == "lists_failed"
			r.noKernel = r.noKernel || value == "no_kernel_package"
		case "reboot":
			r.reboot = true
		case "source":
			r.source(strings.Fields(value))
		case "plan":
			if r.Manager == "dnf" {
				dnf.line(value)
			} else if c, ok := aptChange(value); ok {
				r.Changes = append(r.Changes, c)
			}
		case "was", "-", "+":
			name, version, _ := strings.Cut(value, " ")
			of := map[string]map[string][]string{"was": known, "-": was, "+": now}[key]
			of[name] = append(of[name], version)
		}
	}
	r.Changes = slices.Concat(r.Changes, dnf.changes(known), changedVersions(was, now))
	slices.SortStableFunc(r.Changes, func(a, b PackageChange) int { return strings.Compare(a.Name, b.Name) })
	r.KeptFiles = slices.Compact(slices.Sorted(slices.Values(r.KeptFiles)))
	r.count()
	return r
}

// source reads the name of a package, its version, its source if that has another
// name, and the version of the source if that is another.
func (r *updateReport) source(f []string) {
	if len(f) < 2 {
		return
	}
	p := vulnerabilities.Package{Name: f[0], Version: f[1], Source: f[0]}
	if len(f) > 2 {
		p.Source = f[2]
	}
	if len(f) > 3 {
		p.SourceVersion = f[3]
	}
	if r.sources == nil {
		r.sources = map[string]vulnerabilities.Package{}
	}
	r.sources[p.Name] = p
}

func (p *PackageUpdates) count() {
	for _, c := range p.Changes {
		switch {
		case c.From == "":
			p.Added++
		case c.To == "":
			p.Removed++
		default:
			p.Updated++
		}
	}
}

var aptLine = regexp.MustCompile(`^(Inst|Remv) (\S+)(?: \[([^\]]*)\])?(?: \((\S+))?`)

func aptChange(line string) (PackageChange, bool) {
	m := aptLine.FindStringSubmatch(line)
	if m == nil {
		return PackageChange{}, false
	}
	c := PackageChange{Name: m[2], From: m[3]}
	if m[1] == "Inst" {
		c.To = m[4]
	}
	return c, true
}

// changedVersions compares the packages installed before and after. Of a
// kernel several versions are installed, so one that is new may be all.
func changedVersions(was, now map[string][]string) []PackageChange {
	var out []PackageChange
	for name, after := range now {
		before := was[name]
		for i, to := range after {
			c := PackageChange{Name: name, To: to}
			if i < len(before) {
				c.From = before[i]
			}
			out = append(out, c)
		}
	}
	for name, before := range was {
		for _, from := range before[min(len(now[name]), len(before)):] {
			out = append(out, PackageChange{Name: name, From: from})
		}
	}
	return out
}

// dnfPlan reads the table of a transaction, which dnf 4 and 5 write for people.
type dnfPlan struct {
	section string
	// wrapped is a name so long that its row goes on in the next line.
	wrapped string
	rows    []dnfRow
}

type dnfRow struct{ section, name, version string }

var rpmArch = regexp.MustCompile(`^(noarch|x86_64|i[3-6]86|aarch64|armv7hl|ppc64le|s390x|riscv64)$`)

func (p *dnfPlan) line(line string) {
	if !strings.HasPrefix(line, " ") {
		p.section, p.wrapped = strings.TrimSuffix(line, ":"), ""
		return
	}
	f := strings.Fields(line)
	if len(f) == 1 {
		p.wrapped = f[0]
		return
	}
	if p.wrapped != "" {
		f = append([]string{p.wrapped}, f...)
		p.wrapped = ""
	}
	if f[0] == "replacing" {
		p.replaced(f[1:])
		return
	}
	if len(f) >= 3 && rpmArch.MatchString(f[1]) {
		p.rows = append(p.rows, dnfRow{section: p.section, name: f[0] + "." + f[1], version: f[2]})
	}
}

// replaced reads what the package of the row before replaces: dnf 4 writes
// name.arch and the version, dnf 5 a row like the others, and that also for the
// old version of the same package.
func (p *dnfPlan) replaced(f []string) {
	if len(f) >= 3 && rpmArch.MatchString(f[1]) {
		f = []string{f[0] + "." + f[1], f[2]}
	}
	if len(f) < 2 || len(p.rows) > 0 && p.rows[len(p.rows)-1].name == f[0] {
		return
	}
	p.rows = append(p.rows, dnfRow{section: "Removing", name: f[0], version: f[1]})
}

func (p *dnfPlan) changes(known map[string][]string) []PackageChange {
	var out []PackageChange
	for _, r := range p.rows {
		c := PackageChange{Name: r.name, To: r.version}
		switch {
		case strings.HasPrefix(r.section, "Removing"):
			c.From, c.To = r.version, ""
		case strings.HasPrefix(r.section, "Installing"):
		case strings.HasPrefix(r.section, "Upgrading"), strings.HasPrefix(r.section, "Downgrading"):
			c.From = "?"
			if v := known[r.name]; len(v) > 0 {
				c.From = v[len(v)-1]
			}
		default: // such as what it skips
			continue
		}
		out = append(out, c)
	}
	return out
}
