package agent

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"os"
	"os/user"
	"runtime"
	"slices"
	"strings"
	"time"

	cpuinfo "github.com/shirou/gopsutil/v4/cpu"
	diskinfo "github.com/shirou/gopsutil/v4/disk"
	hostinfo "github.com/shirou/gopsutil/v4/host"
	loadinfo "github.com/shirou/gopsutil/v4/load"
	meminfo "github.com/shirou/gopsutil/v4/mem"
	procinfo "github.com/shirou/gopsutil/v4/process"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/neighbours"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
	"github.com/WangYihang/Platypus/pkg/version"
)

// StampBuild writes this agent's build into resp. It is on every reply,
// because the server learns from it that an upgrade took place.
func StampBuild(resp *v2pb.SysInfoResponse) {
	resp.BuildVersion, resp.BuildCommit, resp.BuildDate = version.Version, version.Commit, version.Date
	resp.ProtocolVersion = link.ProtocolVersion
}

// CollectSysInfo describes the host: system, hardware, current load, network
// and users. What cannot be read stays empty, as on a host with a masked
// /proc. It is sent at enrollment and on request.
func CollectSysInfo(ctx context.Context) *v2pb.SysInfoResponse {
	resp, hostStat := collectHostFacts(ctx)

	// Hardware / chassis / machine classification. Pulled after the
	// gopsutil host probe so we can reuse its VirtualizationSystem
	// field without a second read.
	mach := collectMachineSnapshot(ctx, hostStat)
	resp.MachineType = mach.MachineType
	resp.ContainerRuntime = mach.ContainerRuntime
	resp.ChassisType = mach.ChassisType
	resp.ProductVendor = mach.ProductVendor
	resp.ProductName = mach.ProductName
	resp.BiosVendor = mach.BIOSVendor
	resp.BiosVersion = mach.BIOSVersion

	// GPU enumeration is opt-in via ghw; nvidia-smi runtime stats
	// are added best-effort on top. Deliberately *not* blocking on
	// the 1s nvidia-smi timeout — collectGPUs already caps it.
	resp.Gpus = collectGPUs(ctx)

	return resp
}

// collectHostFacts is CollectSysInfo without the hardware, which takes
// seconds to ask Windows for; the server gives a refresh five in all.
func collectHostFacts(ctx context.Context) (*v2pb.SysInfoResponse, *hostinfo.InfoStat) {
	resp := &v2pb.SysInfoResponse{
		Os:     runtime.GOOS,
		Arch:   runtime.GOARCH,
		NumCpu: uint32(runtime.NumCPU()),
		// Deprecated in favour of Interfaces, but still populated:
		// a new agent can be talking to an older server that only
		// reads this map. Drop it when the oldest supported server
		// understands Interfaces.
		NetworkInterfaces: map[string]string{}, //nolint:staticcheck // SA1019: wire compat with older servers
		SampledAtUnix:     time.Now().Unix(),
	}
	StampBuild(resp)

	hostStat := collectIdentity(ctx, resp)
	collectCPU(ctx, resp)
	fillMemoryUsage(ctx, resp)
	if sw, err := meminfo.SwapMemoryWithContext(ctx); err == nil && sw != nil {
		resp.SwapTotal = sw.Total
		resp.SwapUsed = sw.Used
	}
	if la, err := loadinfo.AvgWithContext(ctx); err == nil && la != nil {
		resp.Load1 = la.Load1
		resp.Load5 = la.Load5
		resp.Load15 = la.Load15
	}

	collectDisks(ctx, resp)
	collectInterfaces(resp)

	if procs, err := procinfo.ProcessesWithContext(ctx); err == nil {
		// Override gopsutil host.Info Procs when we got a cleaner read.
		resp.ProcessCount = uint32(len(procs))
	}
	collectUsers(ctx, resp)

	resp.DefaultGateway = detectDefaultGateway()

	return resp, hostStat
}

// collectIdentity adds what names the host and its system. It returns the
// gopsutil host probe, nil when that failed.
func collectIdentity(ctx context.Context, resp *v2pb.SysInfoResponse) *hostinfo.InfoStat {
	if hn, err := os.Hostname(); err == nil {
		resp.Hostname = hn
	}
	if tz, _ := time.Now().Zone(); tz != "" {
		resp.Timezone = tz
	}
	if u, err := user.Current(); err == nil {
		resp.CurrentUser = u.Username
	}

	info, err := hostinfo.InfoWithContext(ctx)
	if err != nil || info == nil {
		return nil
	}
	if info.Hostname != "" {
		resp.Hostname = info.Hostname
	}
	resp.KernelVersion = info.KernelVersion
	resp.Platform = info.Platform
	resp.PlatformFamily = info.PlatformFamily
	resp.PlatformVersion = info.PlatformVersion
	resp.Virtualization = info.VirtualizationSystem
	resp.BootTimeUnix = info.BootTime
	resp.UptimeSeconds = info.Uptime
	resp.ProcessCount = uint32(info.Procs)
	if info.HostID != "" {
		resp.MachineId = info.HostID
	}
	return info
}

func collectCPU(ctx context.Context, resp *v2pb.SysInfoResponse) {
	if cpus, err := cpuinfo.InfoWithContext(ctx); err == nil && len(cpus) > 0 {
		resp.CpuModel = cpus[0].ModelName
		resp.CpuMhz = cpus[0].Mhz
	}
	if n, err := cpuinfo.CountsWithContext(ctx, false); err == nil {
		resp.NumCpuPhysical = uint32(n)
	}
	resp.CpuPercent = sampleCPUPercent(ctx)
}

func collectUsers(ctx context.Context, resp *v2pb.SysInfoResponse) {
	users, err := hostinfo.UsersWithContext(ctx)
	if err != nil {
		return
	}
	for _, u := range users {
		resp.Users = append(resp.Users, &v2pb.UserSession{
			User:      u.User,
			Terminal:  u.Terminal,
			Host:      u.Host,
			StartedAt: int64(u.Started),
		})
	}
}

// collectDisks fills both the aggregate (disk_total / disk_used) and
// per-partition detail.
func collectDisks(ctx context.Context, resp *v2pb.SysInfoResponse) {
	for _, d := range fileSystems(ctx, func(string) bool { return false }) {
		resp.DiskTotal += d.usage.Total
		resp.DiskUsed += d.usage.Used
		resp.Disks = append(resp.Disks, &v2pb.DiskPartition{
			Device:     d.part.Device,
			Mountpoint: d.part.Mountpoint,
			// Windows says it of the partition only.
			Fstype:     cmp.Or(d.usage.Fstype, d.part.Fstype),
			TotalBytes: d.usage.Total,
			UsedBytes:  d.usage.Used,
			Label:      volumeLabel(d.part.Mountpoint),

			UsedPercent: float32(d.usage.UsedPercent),
		})
	}
}

type fileSystem struct {
	part  diskinfo.PartitionStat
	usage *diskinfo.UsageStat
}

// fileSystems lists the "real" file systems, each once, without those
// whose type skip matches. gopsutil returns every mount, including docker
// overlays and tmpfs; those inflate totals and clutter the UI so we filter
// by fstype.
func fileSystems(ctx context.Context, skip func(fstype string) bool) []fileSystem {
	// all=true is required for containerized agents: gopsutil's
	// filtered mode hides the container's overlay root mount.
	parts, err := diskinfo.PartitionsWithContext(ctx, true)
	if err != nil {
		return nil
	}
	overlayRoot := hasOverlayRoot(parts)
	seen := map[string]bool{}
	var out []fileSystem
	for _, p := range parts {
		if skip(p.Fstype) || !includePartition(p, overlayRoot) {
			continue
		}
		key := p.Device
		if key == "" {
			key = p.Mountpoint
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		usage, err := diskinfo.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || usage == nil {
			continue
		}
		out = append(out, fileSystem{part: p, usage: usage})
	}
	return out
}

func hasOverlayRoot(parts []diskinfo.PartitionStat) bool {
	for _, p := range parts {
		if p.Mountpoint == "/" && strings.EqualFold(p.Fstype, "overlay") {
			return true
		}
	}
	return false
}

func includePartition(p diskinfo.PartitionStat, overlayRoot bool) bool {
	if IsPseudoFS(p.Fstype) {
		return false
	}
	if strings.EqualFold(p.Fstype, "overlay") {
		return p.Mountpoint == "/"
	}
	return !overlayRoot
}

// IsPseudoFS hides pseudo / virtual filesystems that would otherwise
// pollute the disk report. Overlayfs is intentionally kept: inside a
// container it is the root filesystem, so hiding it would report no
// disk usage at all for containerized agents.
func IsPseudoFS(fs string) bool {
	switch strings.ToLower(fs) {
	case "tmpfs", "devtmpfs", "proc", "sysfs",
		"cgroup", "cgroup2", "pstore", "bpf", "debugfs", "tracefs",
		"fusectl", "securityfs", "autofs", "binfmt_misc", "configfs",
		"devpts", "mqueue", "hugetlbfs", "rpc_pipefs", "ramfs",
		"squashfs", "nsfs",
		// The BSDs and macOS; these say they are always full.
		"devfs", "fdescfs", "procfs", "linprocfs", "linsysfs", "ptyfs", "kernfs":
		return true
	}
	return false
}

// collectInterfaces adds the NICs and the address the host goes out by.
// The legacy `NetworkInterfaces` map stays populated for older server /
// UI builds that don't yet read the `interfaces` repeated field.
func collectInterfaces(resp *v2pb.SysInfoResponse) {
	resp.Interfaces = networkInterfaces()
	for _, i := range resp.Interfaces {
		if len(i.Addrs) > 0 {
			resp.NetworkInterfaces[i.Name] = strings.Join(i.Addrs, ",") //nolint:staticcheck // SA1019: wire compat, see CollectSysInfo
		}
	}
	if ip, mac := detectPrimary(); ip != "" {
		resp.PrimaryIp = ip
		resp.PrimaryMac = mac
	}
}

// networkInterfaces enumerates NICs via the stdlib (always available;
// no CGO).
func networkInterfaces() []*v2pb.NetworkInterface {
	ifs, _ := net.Interfaces()
	out := make([]*v2pb.NetworkInterface, len(ifs))
	for i, ifi := range ifs {
		addrs, _ := ifi.Addrs()
		cidrs := make([]string, 0, len(addrs))
		for _, a := range addrs {
			cidrs = append(cidrs, a.String())
		}
		isLoop := ifi.Flags&net.FlagLoopback != 0
		out[i] = &v2pb.NetworkInterface{
			Name:       ifi.Name,
			Mac:        ifi.HardwareAddr.String(),
			Addrs:      cidrs,
			Flags:      ifi.Flags.String(),
			Mtu:        uint64(max(ifi.MTU, 0)), // -1 on the loopback of Windows
			IsUp:       ifi.Flags&net.FlagUp != 0,
			IsLoopback: isLoop,
			Outside:    !isLoop && neighbours.Outside(ifi.Name),
		}
	}
	return out
}

// detectPrimary picks the interface the kernel would use for an
// outbound connection. We do a UDP "dial" to a non-routable target
// — no packets are sent, but the socket's local address is resolved
// against the routing table.
func detectPrimary() (ip string, mac string) {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "", ""
	}
	defer func() { _ = conn.Close() }()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local == nil {
		return "", ""
	}
	ip = local.IP.String()

	// Walk interfaces and match by assigned address to recover the MAC.
	ifs, err := net.Interfaces()
	if err != nil {
		return ip, ""
	}
	for _, ifi := range ifs {
		addrs, _ := ifi.Addrs()
		for _, a := range addrs {
			if in, ok := a.(*net.IPNet); ok && in.IP.Equal(local.IP) {
				return ip, ifi.HardwareAddr.String()
			}
		}
	}
	return ip, ""
}

// detectDefaultGateway is best-effort: on Linux we parse /proc/net/route;
// on other platforms we return "" rather than shelling out (which is
// brittle and would leak a child-process-visible command name).
func detectDefaultGateway() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n")[1:] {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		// Destination 00000000 = default route. Gateway is little-endian hex.
		if fields[1] != "00000000" {
			continue
		}
		gw := fields[2]
		if len(gw) != 8 {
			continue
		}
		var b [4]byte
		for i := range 4 {
			v := uint8(0)
			_, err := fmt.Sscanf(gw[i*2:i*2+2], "%x", &v)
			if err != nil {
				return ""
			}
			b[3-i] = v
		}
		return net.IPv4(b[0], b[1], b[2], b[3]).String()
	}
	return ""
}

// FindPublicIPs is publicip.Finder.Find.
type FindPublicIPs func(context.Context, *v2pb.PublicAddressSources) []*v2pb.PublicAddress

// SysInfoOfHost adds what the sys-info plugin cannot tell from its sandbox:
// the public addresses, which the server uses for the location, and the
// network interfaces, by which it knows the host among the neighbours of
// others. Off Linux that is nearly everything, as the plugin reads /proc and
// /etc. The addresses are looked for meanwhile, as that waits for the network.
func SysInfoOfHost(find FindPublicIPs, next func(context.Context, *v2pb.SysInfoRequest) *v2pb.SysInfoResponse) func(context.Context, *v2pb.SysInfoRequest) *v2pb.SysInfoResponse {
	return func(ctx context.Context, req *v2pb.SysInfoRequest) *v2pb.SysInfoResponse {
		found := make(chan []*v2pb.PublicAddress, 1)
		go func() { found <- find(ctx, req.GetPublicAddress()) }()
		resp := next(ctx, req)
		if resp == nil {
			return nil
		}
		if runtime.GOOS != "linux" {
			facts, _ := collectHostFacts(ctx)
			resp = fillGaps(resp, facts)
		}
		if len(resp.Interfaces) == 0 {
			resp.Interfaces = networkInterfaces()
		}
		fillUsageSnapshot(ctx, resp)
		resp.Hardware = MachineHardware(ctx)
		fillPublicIPs(resp, <-found)
		return resp
	}
}

// fillPublicIPs adds the addresses that were found.
func fillPublicIPs(resp *v2pb.SysInfoResponse, found []*v2pb.PublicAddress) {
	resp.PublicAddresses = found
	for _, a := range slices.Backward(found) { // the first of a family stays
		if strings.Contains(a.GetIp(), ":") {
			resp.PublicIpv6 = a.GetIp()
		} else {
			resp.PublicIpv4 = a.GetIp()
		}
	}
	// For older servers.
	resp.PublicIp = cmp.Or(resp.PublicIp, resp.PublicIpv4, resp.PublicIpv6)
}

// fillGaps returns facts with everything that resp says on top.
func fillGaps(resp, facts *v2pb.SysInfoResponse) *v2pb.SysInfoResponse {
	proto.Merge(facts, resp)
	return facts
}

// fillUsageSnapshot adds a lightweight CPU/memory/disk usage sample
// when the wasm sys-info plugin leaves those fields empty. The values
// are snapshots for the notification/UI card, not a live metrics
// pipeline.
func fillUsageSnapshot(ctx context.Context, resp *v2pb.SysInfoResponse) {
	fillMemoryUsage(ctx, resp)
	if resp.CpuPercent <= 0 {
		resp.CpuPercent = sampleCPUPercent(ctx)
	}
	if resp.DiskTotal == 0 && len(resp.Disks) == 0 {
		collectDisks(ctx, resp)
	}
	if resp.SampledAtUnix == 0 {
		resp.SampledAtUnix = time.Now().Unix()
	}
}

func fillMemoryUsage(ctx context.Context, resp *v2pb.SysInfoResponse) {
	if resp.MemTotal != 0 && resp.MemUsed != 0 {
		return
	}
	vm, err := meminfo.VirtualMemoryWithContext(ctx)
	if err != nil || vm == nil {
		return
	}
	if resp.MemTotal == 0 {
		resp.MemTotal = vm.Total
	}
	if resp.MemUsed == 0 {
		resp.MemUsed = vm.Used
	}
	if resp.MemAvailable == 0 {
		resp.MemAvailable = vm.Available
	}
	if resp.MemFree == 0 {
		resp.MemFree = vm.Free
	}
}

// sampleCPUPercent takes a short sample so we don't block the caller for a
// full second on every snapshot; 200ms is enough to get a reasonable %.
func sampleCPUPercent(ctx context.Context) float64 {
	percents, err := cpuinfo.PercentWithContext(ctx, 200*time.Millisecond, false)
	if err != nil || len(percents) == 0 {
		return 0
	}
	return percents[0]
}
