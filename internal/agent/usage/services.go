package usage

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	// From busyPercent used, or waitPercent waited for, the services are
	// looked at.
	busyPercent = 90
	waitPercent = 20
	// topServices is how many are reported by processor and by memory.
	topServices = 5
	// ticks is USER_HZ, the unit of the times in /proc/<pid>/stat. Linux
	// fixes it for programs, whatever the kernel itself uses.
	ticks = 100
)

// service names what a process belongs to.
type service struct {
	name      string
	container bool
}

// process is what one process used since it started.
type process struct {
	service
	started string
	cpu     float64 // seconds
	memory  float64 // bytes that no other process shares
}

// serviceScan is what all processes had used at one moment.
type serviceScan struct {
	processes map[string]process // by PID
	// cpu is the time of all processors together, in seconds.
	cpu    float64
	memory float64
}

// watchServices notes whether the last readings show a busy host and then
// keeps a scan to compare the one at the end of the sample with.
func (m *Meter) watchServices(w *window) {
	w.busy = w.busy || w.mem.max >= busyPercent || w.busiest >= busyPercent ||
		w.stalls[pressureCPU] >= waitPercent || w.stalls[pressureMemory] >= waitPercent
	if w.busy && w.earlier == nil {
		w.earlier = m.services()
	}
}

// topServices names the services that used most, if the host was busy.
func (m *Meter) topServices(w *window) []*v2pb.ServiceUsage {
	if !w.busy {
		w.earlier = nil
		return nil
	}
	from := w.earlier
	w.earlier = m.services()
	return top(from, w.earlier)
}

// top returns the services that used most of the processors between two
// scans and those with most memory at the second.
func top(from, to *serviceScan) []*v2pb.ServiceUsage {
	if from == nil || to == nil {
		return nil
	}
	all := sumServices(from, to)
	var out []*v2pb.ServiceUsage
	for _, by := range []func(*v2pb.ServiceUsage) float32{(*v2pb.ServiceUsage).GetCpuPercent, (*v2pb.ServiceUsage).GetMemoryPercent} {
		slices.SortFunc(all, func(a, b *v2pb.ServiceUsage) int {
			return cmp.Or(cmp.Compare(by(b), by(a)), cmp.Compare(a.Name, b.Name))
		})
		for _, s := range all[:min(topServices, len(all))] {
			// Less than half a tenth is stored as 0.
			if by(s) >= 0.05 && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// sumServices adds up the processes of each service.
func sumServices(from, to *serviceScan) []*v2pb.ServiceUsage {
	type sum struct{ cpu, memory float64 }
	sums := map[service]sum{}
	for pid, p := range to.processes {
		if before, ok := from.processes[pid]; ok && before.started == p.started {
			p.cpu -= before.cpu
		}
		s := sums[p.service]
		sums[p.service] = sum{s.cpu + p.cpu, s.memory + p.memory}
	}
	out := make([]*v2pb.ServiceUsage, 0, len(sums))
	for of, s := range sums {
		out = append(out, &v2pb.ServiceUsage{
			Name: of.name, Container: of.container,
			CpuPercent: share(s.cpu, to.cpu-from.cpu), MemoryPercent: share(s.memory, to.memory),
		})
	}
	return out
}

// share is part of whole in percent. It is bounded: the parts and the
// whole are not read at the same moment.
func share(part, whole float64) float32 {
	if whole <= 0 {
		return 0
	}
	return float32(min(max(percent(part, whole), 0), 100))
}

// scanServices reads every process. One that ends meanwhile is left out.
func scanServices(proc string) *serviceScan {
	out := &serviceScan{processes: map[string]process{}, cpu: allProcessors(proc), memory: allMemory(proc)}
	dirs, err := os.ReadDir(proc)
	if err != nil {
		return nil
	}
	for _, d := range dirs {
		pid := d.Name()
		if pid[0] < '0' || pid[0] > '9' {
			continue
		}
		stat, err := os.ReadFile(filepath.Join(proc, pid, "stat")) //nolint:gosec // G304: a PID
		if err != nil {
			continue
		}
		name, p, ok := parseStat(string(stat))
		if !ok {
			continue
		}
		statm, _ := os.ReadFile(filepath.Join(proc, pid, "statm")) //nolint:gosec // G304: a PID
		p.memory = ownMemory(string(statm))
		cgroup, _ := os.ReadFile(filepath.Join(proc, pid, "cgroup")) //nolint:gosec // G304: a PID
		p.service = serviceOf(string(cgroup), name)
		out.processes[pid] = p
	}
	return out
}

// allProcessors sums up user to steal in the first line of /proc/stat.
// Guests are part of user.
func allProcessors(proc string) (seconds float64) {
	raw, _ := os.ReadFile(filepath.Join(proc, "stat")) //nolint:gosec // G304: a constant name
	line, _, _ := strings.Cut(string(raw), "\n")
	f := strings.Fields(line)
	for _, v := range f[min(1, len(f)):min(9, len(f))] {
		n, _ := strconv.ParseFloat(v, 64)
		seconds += n / ticks
	}
	return seconds
}

// allMemory is MemTotal, the first line of /proc/meminfo, in bytes.
func allMemory(proc string) float64 {
	raw, _ := os.ReadFile(filepath.Join(proc, "meminfo")) //nolint:gosec // G304: a constant name
	f := strings.Fields(string(raw))
	if len(f) < 2 || f[0] != "MemTotal:" {
		return 0
	}
	kb, _ := strconv.ParseFloat(f[1], 64)
	return kb * 1024
}

// parseStat reads "<pid> (<name>) <state> …". The name is the program's to
// choose and may hold anything, parentheses too.
func parseStat(raw string) (name string, p process, ok bool) {
	from, to := strings.IndexByte(raw, '('), strings.LastIndexByte(raw, ')')
	if from < 0 || to < from {
		return "", p, false
	}
	// f[0] is the third field, the state.
	f := strings.Fields(raw[to+1:])
	if len(f) < 20 {
		return "", p, false
	}
	user, err1 := strconv.ParseFloat(f[11], 64)
	system, err2 := strconv.ParseFloat(f[12], 64)
	return raw[from+1 : to], process{started: f[19], cpu: (user + system) / ticks}, err1 == nil && err2 == nil
}

// ownMemory is what is resident and not shared, in "<size> <resident>
// <shared> …" pages. Shared memory would count once per process.
func ownMemory(statm string) float64 {
	f := strings.Fields(statm)
	if len(f) < 3 {
		return 0
	}
	resident, _ := strconv.ParseFloat(f[1], 64)
	shared, _ := strconv.ParseFloat(f[2], 64)
	return max(resident-shared, 0) * float64(os.Getpagesize())
}

// containerID ends "<id>", "docker-<id>.scope", "cri-containerd-<id>.scope"
// and "…slice:cri-containerd:<id>".
var containerID = regexp.MustCompile(`(?:^|[-:])([0-9a-f]{64})(?:\.scope)?$`)

// ServiceOf returns the systemd unit or the container in the contents of
// /proc/<pid>/cgroup; the name is empty when there is none, or only a login.
func ServiceOf(cgroup string) (name string, container bool) {
	s := serviceOf(cgroup, "")
	return s.name, s.container
}

// serviceOf returns the container or else the innermost systemd unit in
// raw, /proc/<pid>/cgroup with "<n>:<controllers>:<path>" a line. Without
// one, or in a login session, which holds all sorts of programs, it is
// program.
func serviceOf(raw, program string) service {
	unit := ""
	for line := range strings.Lines(raw) {
		f := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(f) < 3 {
			continue
		}
		s := serviceIn(f[2])
		if s.container {
			return s
		}
		unit = cmp.Or(unit, s.name)
	}
	return service{name: cmp.Or(unit, program)}
}

// serviceIn is serviceOf for one path; the name is empty when it has none.
func serviceIn(path string) (s service) {
	for part := range strings.SplitSeq(path, "/") {
		if id := containerID.FindStringSubmatch(part); id != nil {
			s = service{name: id[1][:12], container: true}
			continue
		}
		login := strings.HasPrefix(part, "session-") || strings.HasPrefix(part, "user@") || part == "init.scope"
		if !s.container && !login && (strings.HasSuffix(part, ".service") || strings.HasSuffix(part, ".scope")) {
			s.name = part
		}
	}
	return s
}
