package cli

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type hostCmd struct {
	List hostListCmd `cmd:"" help:"List the hosts of the project."`
	Show hostShowCmd `cmd:"" help:"Show one host."`
}

// tag is role=web, or role for any value. The server ignores what is neither,
// and would then give more hosts than meant.
type tag string

func (t tag) Validate() error {
	if key, value, hasValue := strings.Cut(string(t), "="); strings.TrimSpace(key) == "" || hasValue && value == "" {
		return usagef("the tag %q has no value; write role=web, or role for any value", string(t))
	}
	return nil
}

// tags are several; a host must have all.
type tags []string

func (t tags) Validate() error {
	for _, one := range t {
		if err := tag(one).Validate(); err != nil {
			return err
		}
	}
	return nil
}

type hostListCmd struct {
	Tag    tags     `placeholder:"KEY=VALUE" help:"Only hosts with this tag; KEY alone for any value. Repeatable: a host must have all."`
	Status []string `complete:"online,offline,pending,rejected" placeholder:"STATUS" help:"Only these: online, offline, pending or rejected."`
	Query  string   `short:"q" placeholder:"TEXT" help:"Only hosts with this text in their name, ID, address or system."`
	jsonFlag
	connection
}

func (c *hostListCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	rows, err := pages(func(cursor string) (*api.HostListResponse, error) {
		return client.API().ListHosts(rc, project, &api.ListHostsQuery{
			Tag: c.Tag, Status: c.Status, Q: c.Query, Limit: pageSize, Cursor: cursor,
		})
	}, func(p *api.HostListResponse) []api.HostResponse { return p.Hosts })
	if err != nil {
		return err
	}
	return show(rc, rows, "No hosts.", []string{"NAME", "STATUS", "SYSTEM", "ADDRESS", "TAGS"},
		func(h api.HostResponse) []string {
			return []string{hostName(&h), hostStatus(&h), hostSystem(&h), h.PrimaryIP, hostTags(&h)}
		})
}

func hostName(h *api.HostResponse) string { return cmp.Or(h.PrimaryAlias, h.Hostname, h.ID) }

func hostStatus(h *api.HostResponse) string {
	switch {
	case h.ApprovalStatus != "approved":
		return h.ApprovalStatus
	case h.Online:
		return "online"
	}
	return "offline"
}

func hostSystem(h *api.HostResponse) string {
	return strings.TrimSpace(cmp.Or(h.Platform, h.OS) + " " + h.PlatformVersion)
}

func hostTags(h *api.HostResponse) string {
	out := make([]string, len(h.Tags))
	for i, t := range h.Tags {
		out[i] = strings.TrimSuffix(t.Key+"="+t.Value, "=")
	}
	return strings.Join(out, " ")
}

type hostShowCmd struct {
	Host string `arg:"" complete:"host" help:"Name or ID of the host."`
	jsonFlag
	connection
}

func (c *hostShowCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	found, err := client.Host(rc, c.Host)
	if err != nil {
		return err
	}
	h, err := client.API().GetHost(rc, project, found.ID)
	if err != nil {
		return err
	}
	for key, value := range found.Tags { // only the list has them
		h.Tags = append(h.Tags, api.HostTagView{Key: key, Value: value})
	}
	slices.SortFunc(h.Tags, func(a, b api.HostTagView) int { return strings.Compare(a.Key, b.Key) })
	latency, memory := "", ""
	if h.LatencyMs > 0 {
		latency = strconv.FormatInt(h.LatencyMs, 10) + " ms"
	}
	if h.MemTotalBytes > 0 {
		memory = strconv.FormatFloat(float64(h.MemTotalBytes)/(1<<30), 'f', 1, 64) + " GiB"
	}
	return showFields(rc, h, [][]string{
		{"Name", hostName(h)}, {"Status", hostStatus(h)}, {"Hostname", h.Hostname}, {"System", hostSystem(h)},
		{"Kernel", h.KernelVersion}, {"Architecture", h.Arch}, {"CPU", h.CPUModel}, {"Memory", memory},
		{"Address", h.PrimaryIP}, {"Public address", cmp.Or(h.PublicIPv4, h.PublicIPv6)}, {"Tags", hostTags(h)},
		{"Agent", h.BuildVersion}, {"Agent runs as", h.CurrentUser}, {"Latency", latency},
		{"First seen", whenText(h.FirstSeenAt)}, {"Last seen", whenText(h.LastSeenAt)}, {"ID", h.ID}, {"Agent ID", h.AgentID},
	})
}
