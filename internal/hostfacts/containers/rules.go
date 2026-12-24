package containers

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A
// host's findings follow at its next collection.
const RulesVersion = 1

// CheckPrefix precedes a flag in SecurityFinding.CheckID.
const CheckPrefix = "containers."

// Category is the findings' SecurityFinding.Category.
const Category = "containers"

const (
	critical = storage.SeverityCritical
	high     = storage.SeverityHigh
	medium   = storage.SeverityMedium
	low      = storage.SeverityLow
)

// createAgain warns that the options of a container are set when it is created.
const createAgain = " The container has to be created again for this: data that is not in a volume is lost."

var ruleset = hostaudit.Ruleset{Prefix: CheckPrefix, Category: Category, Rules: []hostaudit.Rule{
	{
		ID:          "docker_api_without_tls",
		Title:       "The Docker API can be reached over the network without client certificates",
		Description: "Docker listens on a TCP address without checking who connects. Whoever reaches it can start a container with the host's files and so becomes root on the host.",
		Remediation: "Remove the tcp:// address from the hosts in /etc/docker/daemon.json or from the service's -H options, or set tlsverify with a certificate authority of your own. If other machines need Docker, use an SSH context.",
	},
	{
		ID:          "privileged",
		Title:       "A container runs privileged",
		Description: "A privileged container has all capabilities and all devices of the host, and no seccomp or AppArmor confinement. Root in it is root on the host.",
		Remediation: "Start it without --privileged (privileged: true) and add only the capabilities and devices it needs." + createAgain,
	},
	{
		ID:          "runtime_socket",
		Title:       "A container can control the container runtime",
		Description: "The socket of Docker, Podman, containerd or CRI-O is mounted in the container. Whoever may write to it can start a privileged container and become root on the host. Mounting it read-only does not prevent that.",
		Remediation: "Remove the mount. If the container only needs to read, put a proxy in between that allows just those requests." + createAgain,
	},
	{
		ID:          "sensitive_mount",
		Title:       "A container has a sensitive directory of the host",
		Description: "The container can change, or read, files of the host with which it can take over the host or learn its secrets, such as /etc, /root or the whole file system.",
		Remediation: "Mount only the files it needs, read-only, or use a volume." + createAgain,
	},
	{
		ID:          "dangerous_capability",
		Title:       "A container has a capability that leads out of it",
		Description: "The added capability allows more than the container's own business: SYS_ADMIN and ALL come close to a privileged container, SYS_MODULE loads kernel modules, SYS_RAWIO reaches devices, SYS_PTRACE and DAC_READ_SEARCH reach processes and files outside in some setups.",
		Remediation: "Remove the capability from cap_add, or replace it by a narrower one." + createAgain,
	},
	{
		ID:          "host_pid",
		Title:       "A container sees the processes of the host",
		Description: "It shares the PID namespace of the host: it sees every process with its command line and, as root, can signal it.",
		Remediation: "Remove --pid=host (hostPID: true) unless the container monitors the host." + createAgain,
	},
	{
		ID:          "host_network",
		Title:       "A container uses the network of the host",
		Description: "It shares the network namespace of the host: it reaches services that listen on localhost only, and its own ports are open on the host without being published.",
		Remediation: "Use a network of its own and publish the ports it needs." + createAgain,
	},
	{
		ID:          "confinement_off",
		Title:       "A container runs without its confinement",
		Description: "Seccomp, AppArmor, SELinux or the masking of /proc is switched off for it. They keep a compromised container from much of the kernel's attack surface.",
		Remediation: "Remove the option (seccomp=unconfined, apparmor=unconfined, label=disable, systempaths=unconfined), or use a profile that allows just what is missing." + createAgain,
	},
	{
		ID:          "host_device",
		Title:       "A container has a device of the host",
		Description: "A device of the host is passed to the container. With a disk or the memory it can read and change what is there, whatever the file permissions.",
		Remediation: "Remove the device if the container does not need it." + createAgain,
	},
	{
		ID:          "host_ipc",
		Title:       "A container shares memory with the host",
		Description: "It shares the IPC namespace of the host, so it can reach shared memory of the host's processes.",
		Remediation: "Remove --ipc=host (hostIPC: true) unless it is needed." + createAgain,
	},
	{
		ID:          "net_admin",
		Title:       "A container may configure its network",
		Description: "NET_ADMIN lets it change addresses, routes and firewall rules, on the host itself if it also uses the host's network. VPN and network containers need it.",
		Remediation: "Remove NET_ADMIN from cap_add if the container does not need it." + createAgain,
	},
}}

// Flags lists the rules about containers.
func Flags() []string {
	var out []string
	for _, r := range ruleset.Rules[1:] {
		out = append(out, r.ID)
	}
	return out
}

// hit is a rule that applies to a container, and why.
type hit struct{ rule, severity, why string }

// Evaluate sets the flags of the containers and returns the findings. The
// evidence never has a command: callers who may not see commands see it
// too.
func Evaluate(runtimes []Runtime, containers []*storage.Container) []*storage.AuditFinding {
	hits := hostaudit.Hits{}
	for _, r := range runtimes {
		for _, address := range r.OpenAPI {
			hits.Add("docker_api_without_tls", critical, hostaudit.ConfidenceHigh, "%s listens on %s", r.Runtime, address)
		}
	}
	for _, c := range containers {
		c.Flags = []storage.AuditFlag{}
		for _, h := range judge(c) {
			severity, note := h.severity, ""
			if Asleep(c.State) {
				severity, note = lower(severity), ", "+c.State
			}
			hits.Add(h.rule, severity, hostaudit.ConfidenceHigh, "%s %s: %s%s", c.Runtime, name(c), h.why, note)
			setFlag(c, h.rule, severity)
		}
	}
	return ruleset.Findings(hits)
}

func name(c *storage.Container) string {
	switch {
	case c.Name == "":
		return c.ID[:min(len(c.ID), 12)]
	case c.Pod != "":
		return c.Pod + "/" + c.Name
	}
	return c.Name
}

// lower is one severity less: a container that does not run is a risk
// once it is started.
func lower(severity string) string {
	return hostaudit.Severities[max(slices.Index(hostaudit.Severities, severity)-1, 0)]
}

// setFlag keeps a flag once, with its highest severity.
func setFlag(c *storage.Container, flag, severity string) {
	for i := range c.Flags {
		if f := &c.Flags[i]; f.Flag == flag {
			if slices.Index(hostaudit.Severities, severity) > slices.Index(hostaudit.Severities, f.Severity) {
				f.Severity = severity
			}
			return
		}
	}
	c.Flags = append(c.Flags, storage.AuditFlag{Flag: flag, Severity: severity})
}

func judge(c *storage.Container) []hit {
	var out []hit
	if c.Privileged {
		// It has all capabilities and devices, and no confinement.
		out = append(out, hit{"privileged", high, "privileged"})
	} else {
		out = append(out, judgeCapabilities(c)...)
		out = append(out, judgeConfinement(c)...)
		for _, d := range c.Devices {
			severity := low
			if diskOrMemory.MatchString(d) {
				severity = medium
			}
			out = append(out, hit{"host_device", severity, "device " + d})
		}
	}
	for _, m := range c.Mounts {
		out = append(out, judgeMount(m)...)
	}
	for _, ns := range c.HostNamespaces {
		switch ns {
		case "pid":
			out = append(out, hit{"host_pid", medium, "PID namespace of the host"})
		case "network":
			out = append(out, hit{"host_network", medium, "network of the host"})
		case "ipc":
			out = append(out, hit{"host_ipc", low, "IPC namespace of the host"})
		}
	}
	return out
}

var diskOrMemory = regexp.MustCompile(`^/dev/?$|^/dev/(sd|hd|vd|xvd|nvme|mmcblk|dm-|md|mapper|disk|loop|mem$|kmem$|port$)`)

var capabilities = map[string]string{
	"ALL": high, "SYS_ADMIN": high, "SYS_MODULE": high, "SYS_RAWIO": high,
	"SYS_PTRACE": medium, "DAC_READ_SEARCH": medium, "BPF": medium, "PERFMON": medium, "SYS_BOOT": medium,
	"MAC_ADMIN": medium, "MAC_OVERRIDE": medium,
}

func judgeCapabilities(c *storage.Container) []hit {
	var out []hit
	for _, name := range c.CapAdd {
		if severity, ok := capabilities[name]; ok {
			out = append(out, hit{"dangerous_capability", severity, "capability " + name})
		} else if name == "NET_ADMIN" {
			out = append(out, hit{"net_admin", low, "capability NET_ADMIN"})
		}
	}
	return out
}

// judgeConfinement: what a user switched off. Kubernetes runs containers
// without seccomp unless told otherwise (seccomp=none), which is shown
// but would flag every one of them.
func judgeConfinement(c *storage.Container) []hit {
	var out []hit
	for _, opt := range c.Security {
		if strings.HasSuffix(opt, "=unconfined") || opt == "label=disable" || opt == "unmask=ALL" {
			out = append(out, hit{"confinement_off", medium, opt})
		}
	}
	return out
}

var (
	sockets = []string{
		"/run/docker.sock", "/run/podman/podman.sock", "/run/containerd/containerd.sock", "/run/crio/crio.sock",
		"/run/k3s/containerd/containerd.sock", "/run/cri-dockerd.sock",
	}
	// Writing to one of these is as good as being root on the host.
	systemDirs = []string{
		"/", "/etc", "/root", "/boot", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/var", "/var/lib", "/proc", "/sys", "/dev", "/home",
		"/var/lib/docker", "/var/lib/containerd", "/var/lib/containers", "/var/lib/kubelet",
	}
	// Writing below one of these may be.
	systemTrees = []string{"/etc/", "/root/", "/boot/", "/usr/", "/bin/", "/sbin/", "/lib/", "/lib64/", "/proc/", "/sys/"}
	// Reading one of these gives away secrets.
	secretPaths = []string{"/", "/etc", "/root", "/proc", "/home", "/etc/shadow", "/etc/gshadow", "/root/.ssh", "/etc/kubernetes/pki"}
	// Mounted by many images' instructions, to have the host's time and
	// names.
	harmless = []string{"/etc/localtime", "/etc/timezone", "/etc/hostname", "/etc/hosts", "/etc/resolv.conf", "/etc/machine-id"}
)

// judgeMount: only what comes from a path on the host.
func judgeMount(m storage.ContainerMount) []hit {
	if m.Kind != "bind" || !strings.HasPrefix(m.Source, "/") {
		return nil
	}
	source := path.Clean(m.Source)
	if rest, ok := strings.CutPrefix(source, "/var/run"); ok && (rest == "" || rest[0] == '/') {
		source = "/run" + rest
	}
	how := ", read-only"
	if m.Writable {
		how = ", writable"
	}
	why := "mounts " + m.Source + " of the host" + how
	below := func(tree string) bool { return strings.HasPrefix(source, tree) }
	switch {
	case slices.ContainsFunc(sockets, func(s string) bool { return s == source || source != "/" && strings.HasPrefix(s, source+"/") }):
		return []hit{{"runtime_socket", high, why}}
	case slices.Contains(harmless, source):
		return nil
	case m.Writable && slices.Contains(systemDirs, source):
		return []hit{{"sensitive_mount", high, why}}
	case m.Writable && slices.ContainsFunc(systemTrees, below), slices.Contains(secretPaths, source):
		return []hit{{"sensitive_mount", medium, why}}
	}
	return nil
}
