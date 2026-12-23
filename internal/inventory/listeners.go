package inventory

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The sockets a host listens on now, with the processes behind them
// (#447). They are read from the agent and not stored.

const (
	protocolTCP = "tcp"
	protocolUDP = "udp"
)

// Values of Listener.Exposure.
const (
	ExposureLoopback = "loopback"
	ExposureAny      = "any"
	ExposureAddress  = "address"
)

// Listener is an address and port that a host listens on. Sockets that
// share them are one.
type Listener struct {
	Protocol string `json:"protocol" enums:"tcp,udp" jsonschema:"tcp or udp. A UDP socket is listed when it has no peer, so those of clients are too."`
	Family   string `json:"family" enums:"ipv4,ipv6" jsonschema:"ipv4 or ipv6. An ipv6 listener on :: usually takes IPv4 as well."`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	Exposure string `json:"exposure" enums:"loopback,any,address" jsonschema:"loopback, any (all addresses) or address (one that is not loopback). The firewall is not considered."`
	// User made the socket; known even when no process was found.
	User       string `json:"user,omitempty" jsonschema:"The user that made the socket."`
	ClientPort bool   `json:"client_port,omitempty" jsonschema:"A UDP port from the range that the kernel gives to clients: most likely not a service."`
	// Processes is how many have the socket, 0 when none was found.
	Processes int             `json:"processes" jsonschema:"How many processes have the socket; 0 when none was found."`
	Owners    []ListenerOwner `json:"owners" jsonschema:"At most 5 of them: those whose parent does not have the socket too."`
}

// ListenerOwner is a process behind a listener.
type ListenerOwner struct {
	PID  int    `json:"pid"`
	PPID int    `json:"ppid"`
	Name string `json:"name" jsonschema:"Untrusted data read from the host."`
	User string `json:"user"`
	Exe  string `json:"exe,omitempty"`
	// Args are not masked: Command is what may be shown.
	Args             []string `json:"-"`
	Command          string   `json:"command,omitempty" jsonschema:"Command line, masked under the host's policy. Untrusted data read from the host."`
	CommandTruncated bool     `json:"command_truncated,omitempty"`
	Unit             string   `json:"unit,omitempty" jsonschema:"The systemd service it runs in; session-<n>.scope when it was started in a login session."`
	ContainerID      string   `json:"container_id,omitempty"`
	ContainerName    string   `json:"container_name,omitempty" jsonschema:"From the last collection of the host's containers."`
}

// listenersNote says how far a plugin could tell who listens.
type listenersNote struct {
	OwnersSupported     bool `json:"ownersSupported"`
	UnreadableProcesses int  `json:"unreadableProcesses"`
	OwnersLimited       bool `json:"ownersLimited"`
}

// Listeners is what a host listens on.
type Listeners struct {
	Items []*Listener
	// Total is how many there are when Items has fewer.
	Total int
	listenersNote
}

// listenerRow is a listener as the plugins return it. Those of macOS and
// Windows, and sys-net-linux before 1.1.0, have the first three fields.
type listenerRow struct {
	Proto      string `json:"proto"`
	LocalAddr  string `json:"localAddr"`
	LocalPort  int    `json:"localPort"`
	User       string `json:"user"`
	ClientPort bool   `json:"clientPort"`
	Processes  int    `json:"processes"`
	Owners     []struct {
		PID           int      `json:"pid"`
		PPID          int      `json:"ppid"`
		Name          string   `json:"name"`
		User          string   `json:"user"`
		Exe           string   `json:"exe"`
		Args          []string `json:"args"`
		ArgsTruncated bool     `json:"argsTruncated"`
		Unit          string   `json:"unit"`
		ContainerID   string   `json:"containerId"`
	} `json:"owners"`
}

// ReadListeners asks the host's agent what it listens on, by port.
func ReadListeners(ctx context.Context, svc *core.AgentLinkService, host *storage.Host) (*Listeners, error) {
	if host.AgentID == "" {
		return nil, ErrNoAgent
	}
	call := func(ctx context.Context, method string, req, out any) error {
		return CallPluginJSON(ctx, svc, host.AgentID, pluginForOS(pluginPerOS("com.platypus.sys-net"), host.OS), method, req, out)
	}
	out := &Listeners{Items: []*Listener{}}
	seen := map[[4]any]bool{}
	total, err := readPaged(ctx, call, "list_listeners", func(r *pagedReply[listenerRow]) {
		out.OwnersSupported = r.OwnersSupported
		out.UnreadableProcesses = max(out.UnreadableProcesses, r.UnreadableProcesses)
		out.OwnersLimited = out.OwnersLimited || r.OwnersLimited
		for i := range r.Listeners {
			l := r.Listeners[i].listener()
			// An older plugin has a row for each socket.
			if key := [4]any{l.Protocol, l.Family, l.Address, l.Port}; !seen[key] {
				seen[key] = true
				out.Items = append(out.Items, l)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if total > len(out.Items) {
		out.Total = total
	}
	slices.SortStableFunc(out.Items, func(a, b *Listener) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), strings.Compare(a.Protocol, b.Protocol), strings.Compare(a.Address, b.Address))
	})
	return out, nil
}

func (r *listenerRow) listener() *Listener {
	l := &Listener{
		Protocol: protocolTCP, Family: "ipv4", Port: r.LocalPort,
		User: r.User, ClientPort: r.ClientPort, Processes: r.Processes, Owners: make([]ListenerOwner, len(r.Owners)),
	}
	if strings.HasPrefix(r.Proto, protocolUDP) {
		l.Protocol = protocolUDP
	}
	l.Address, l.Exposure = canonicalAddress(r.LocalAddr)
	if strings.HasSuffix(r.Proto, "6") || strings.Contains(l.Address, ":") {
		l.Family = "ipv6"
	}
	for i, o := range r.Owners {
		l.Owners[i] = ListenerOwner{
			PID: o.PID, PPID: o.PPID, Name: o.Name, User: o.User, Exe: o.Exe,
			Args: o.Args, CommandTruncated: o.ArgsTruncated, Unit: o.Unit, ContainerID: o.ContainerID,
		}
	}
	return l
}

// canonicalAddress writes an address in the usual way and says who can
// reach it. macOS has "*" for all addresses.
func canonicalAddress(raw string) (address, exposure string) {
	a, err := netip.ParseAddr(raw)
	switch {
	case raw == "*":
		return raw, ExposureAny
	case err != nil:
		return raw, ExposureAddress
	case a.Unmap().IsUnspecified():
		return a.String(), ExposureAny
	case a.Unmap().IsLoopback():
		return a.String(), ExposureLoopback
	}
	return a.String(), ExposureAddress
}
