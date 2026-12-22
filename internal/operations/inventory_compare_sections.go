package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The sections of a host comparison (#473): each loader turns what is
// stored about a host into items by key. Whatever the data does not
// cover must be left to CompareSide.Covers, so that it does not read as
// missing on the host.

func notCovered(inventory.CompareKey) bool { return false }

// HostFact is something the agent reported about its host.
type HostFact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// hostFacts has what the agent last reported, without what always
// differs between hosts: the name, the addresses and the boot time. A
// fact it did not report is empty.
func hostFacts(h *storage.Host) []HostFact {
	cores, memory := "", ""
	if h.NumCPU > 0 {
		cores = strconv.Itoa(h.NumCPU)
	}
	if h.MemTotalBytes > 0 {
		// Machines of one size differ by a few pages.
		memory = fmt.Sprintf("%.1f GiB", float64(h.MemTotalBytes)/(1<<30))
	}
	return []HostFact{
		{"Operating system", h.OS}, {"Platform", h.Platform}, {"Platform version", h.PlatformVersion}, {"Kernel", h.KernelVersion},
		{"Architecture", h.Arch}, {"Time zone", h.Timezone},
		{"CPU", h.CPUModel}, {"CPU cores", cores}, {"Memory", memory}, {"GPU", h.GPUSummary},
		{"Machine type", h.MachineType}, {"Chassis", h.ChassisType}, {"Vendor", h.ProductVendor}, {"Product", h.ProductName},
		{"BIOS vendor", h.BIOSVendor}, {"BIOS version", h.BIOSVersion},
		{"Agent version", h.BuildVersion}, {"Agent commit", h.BuildCommit}, {"Agent runs as", h.CurrentUser},
	}
}

func (s *Service) compareFacts(_ context.Context, _ *inventory.Redactor, h *storage.Host) (*compareSide, error) {
	// A fact that is not there was not reported.
	side := &compareSide{at: h.LastSeenAt.Unix(), CompareSide: inventory.CompareSide{Collected: true, Covers: notCovered}}
	for i, f := range hostFacts(h) {
		if f.Value != "" {
			side.Add(inventory.CompareKey{Order: i, Name: f.Name}, f.Value, false, false)
		}
	}
	return side, nil
}

func (s *Service) compareTags(ctx context.Context, _ *inventory.Redactor, h *storage.Host) (*compareSide, error) {
	tags, err := s.db.HostAnnotations().Tags(ctx, h.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load host tags", Err: err}
	}
	side := &compareSide{CompareSide: inventory.CompareSide{Collected: true}}
	for _, t := range tags {
		side.Add(inventory.CompareKey{Name: t.Key}, t.Value, false, false)
	}
	return side, nil
}

// environmentSide loads a host's environment snapshot, nil before the
// first collection.
func (s *Service) environmentSide(ctx context.Context, h *storage.Host) (*compareSide, *inventory.Snapshot, error) {
	stored, err := s.db.EnvSnapshots().Get(ctx, h.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return &compareSide{}, nil, nil
	}
	if err != nil {
		return nil, nil, &Error{Kind: apierror.CodeInternal, Msg: "load environment snapshot", Err: err}
	}
	snap := &inventory.Snapshot{}
	if json.Unmarshal(stored.Payload, snap) != nil {
		return &compareSide{at: stored.CollectedAtUnix, notes: []string{"the stored snapshot cannot be read"}}, nil, nil
	}
	return &compareSide{
		CompareSide: inventory.CompareSide{Collected: true}, at: stored.CollectedAtUnix, incomplete: snap.Truncated, notes: snap.Errors,
	}, snap, nil
}

// Kinds of the environment's rows, as in EnvMatch.Source.
const (
	compareKindProcess = "process"
	compareKindFile    = "file"
)

// compareEnvironment matches the variables of processes by the process'
// name, since ids differ, and those of files by the path.
func (s *Service) compareEnvironment(ctx context.Context, red *inventory.Redactor, h *storage.Host) (*compareSide, error) {
	side, snap, err := s.environmentSide(ctx, h)
	if err != nil || snap == nil {
		return side, err
	}
	complete := environmentSources(snap)
	add := func(src inventory.CompareKey, vars map[string]string, whole bool) {
		for name, value := range vars {
			k := src
			k.Name = name
			shown, masked := maskedText(red, func() string { return red.Value(name, value) })
			side.Add(k, shown, masked, !whole)
		}
	}
	for _, p := range snap.Processes {
		k := inventory.CompareKey{Kind: compareKindProcess, Group: p.Name}
		add(k, p.Environment, complete[k])
	}
	for _, f := range snap.Files {
		add(inventory.CompareKey{Kind: compareKindFile, Group: f.Path}, f.Variables, true)
	}
	// The snapshot is large: the function must not hold on to it.
	truncated := snap.Truncated
	side.Covers = func(k inventory.CompareKey) bool {
		whole, seen := complete[inventory.CompareKey{Kind: k.Kind, Group: k.Group}]
		if seen || k.Kind == compareKindProcess {
			// Variables of a process that does not run are not missing.
			return whole
		}
		// The file is not there, unless it could not be read.
		return !truncated && (h.CurrentUser == "root" || !inHome(k.Group))
	}
	return side, nil
}

// environmentSources says of each process name and path in the snapshot
// whether all its variables are. The keys have no name.
func environmentSources(snap *inventory.Snapshot) map[inventory.CompareKey]bool {
	complete := map[inventory.CompareKey]bool{}
	for _, p := range snap.Processes {
		k := inventory.CompareKey{Kind: compareKindProcess, Group: p.Name}
		known, seen := complete[k]
		complete[k] = (known || !seen) && !snap.Truncated && !p.EnvironmentTruncated && p.OmittedVariables == 0 && p.EnvironmentError == ""
	}
	for _, f := range snap.Files {
		complete[inventory.CompareKey{Kind: compareKindFile, Group: f.Path}] = !f.Truncated && f.OmittedVariables == 0
	}
	return complete
}

// inHome reports whether an agent that is not root may be unable to read
// path.
func inHome(path string) bool {
	return strings.HasPrefix(path, "/home/") || strings.HasPrefix(path, "/root/")
}

// maskedText runs mask and reports whether red masked anything in it.
func maskedText(red *inventory.Redactor, mask func() string) (string, bool) {
	before := red.Masked()
	out := mask()
	return out, red.Masked() > before
}

func kernelThread(p *inventory.EnvProcess) bool {
	return len(p.Cmdline) == 0 && (p.PID == 2 || p.PPID == 2)
}

func processUser(p *inventory.EnvProcess) string {
	if p.User == "" {
		return "uid " + strconv.Itoa(p.UID)
	}
	return p.User
}

// compareProcesses has a row per process name, with the users and
// command lines it runs as. Kernel threads are left out: how many there
// are depends on the hardware.
func (s *Service) compareProcesses(ctx context.Context, red *inventory.Redactor, h *storage.Host) (*compareSide, error) {
	side, snap, err := s.environmentSide(ctx, h)
	if err != nil || snap == nil {
		return side, err
	}
	for _, p := range snap.Processes {
		if kernelThread(&p) {
			continue
		}
		command, masked := maskedText(red, func() string { return strings.Join(red.Cmdline(p.Cmdline), " ") })
		if command == "" {
			command = p.Executable
		}
		side.Add(inventory.CompareKey{Name: p.Name}, strings.TrimSpace(processUser(&p)+": "+command), masked, snap.Truncated || p.CmdlineTruncated)
	}
	truncated := snap.Truncated
	side.Covers = func(inventory.CompareKey) bool { return !truncated }
	return side, nil
}

// compareSSH has the settings sshd uses, for an ordinary user and for
// root, and its version.
func (s *Service) compareSSH(ctx context.Context, red *inventory.Redactor, h *storage.Host) (*compareSide, error) {
	audit, _, err := s.loadSSHAudit(ctx, h.ID)
	if err != nil || audit == nil {
		return &compareSide{}, err
	}
	conf := &audit.Config
	side := &compareSide{at: audit.CollectedAtUnix}
	groups := map[string]*sshaudit.Effective{"any user": &conf.Effective, "root": &conf.EffectiveRoot}
	exact := true
	for group, eff := range groups {
		for _, set := range eff.Settings {
			value, masked := maskedText(red, func() string {
				maskSSHSetting(red, set.Keyword, &set.Value)
				return set.Value
			})
			assumed := eff.Source == sshaudit.SourceDerived && set.Origin == "default"
			side.Add(inventory.CompareKey{Group: group, Name: set.Keyword}, value, masked, assumed)
			side.Collected = true
		}
		exact = exact && eff.Source == sshaudit.SourceSSHD
	}
	if v := conf.SSHD.Version; v != nil && *v != "" {
		side.Add(inventory.CompareKey{Name: "sshd version"}, *v, false, false)
		side.Collected = true
	}
	if note := sshCompareNote(conf, side.Collected, exact); note != "" {
		side.notes, side.incomplete = []string{note}, side.Collected
	}
	exact = exact && !conf.Truncated
	side.Covers = func(k inventory.CompareKey) bool { return k.Group != "" && exact }
	return side, nil
}

// sshCompareNote says what is missing in the settings of an audit.
func sshCompareNote(conf *sshaudit.Config, settings, exact bool) string {
	switch {
	case !settings && conf.SSHD.Installed != nil && !*conf.SSHD.Installed:
		return "sshd is not installed"
	case !settings:
		return "the audit has no sshd settings"
	case conf.Truncated:
		return "the sshd configuration was not collected in full"
	case !exact:
		return "sshd did not print its settings: they are worked out from the configuration files, without the algorithms"
	}
	return ""
}

// hostList returns the list last read from the host and when that was,
// nil when it never was.
func (s *Service) hostList(ctx context.Context, kind, hostID string) (*inventory.HostList, int64, error) {
	stored, err := s.db.HostLists().Get(ctx, kind, hostID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, 0, nil
	}
	list := &inventory.HostList{}
	if err == nil {
		err = json.Unmarshal(stored.Payload, list)
	}
	if err != nil {
		return nil, 0, &Error{Kind: apierror.CodeInternal, Msg: "load " + kind, Err: err}
	}
	return list, stored.CollectedAtUnix, nil
}

func hostListCutNote(list *inventory.HostList, kind string) string {
	return fmt.Sprintf("only %d of %d %s were read", len(list.Items), list.Total, kind)
}

// compareHostList loads a list that was read on request (#473).
func compareHostList(kind string) func(*Service, context.Context, *inventory.Redactor, *storage.Host) (*compareSide, error) {
	return func(s *Service, ctx context.Context, _ *inventory.Redactor, h *storage.Host) (*compareSide, error) {
		list, at, err := s.hostList(ctx, kind, h.ID)
		if err != nil || list == nil {
			return &compareSide{}, err
		}
		side := &compareSide{CompareSide: inventory.CompareSide{Collected: true}, at: at, source: list.Source}
		for _, it := range list.Items {
			side.Add(inventory.CompareKey{Order: it.Order, Name: it.Name}, it.Value, false, false)
		}
		if list.Total > len(list.Items) {
			side.incomplete = true
			side.notes = []string{hostListCutNote(list, kind)}
			side.Covers = notCovered
		}
		return side, nil
	}
}
