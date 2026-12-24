package platypus

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

const pageSize = 200 // the most that the server gives

// Host is one host, as it was when it was asked for.
type Host struct {
	ID      string
	AgentID string // what the operations of API under /agents/ want
	Name    string // its alias, or else its hostname
	OS      string
	Address string
	Online  bool
	// Tags by key; the value may be empty.
	Tags     map[string]string
	LastSeen time.Time

	client *Client
}

// Hosts are the hosts of the project that match f, ordered by name. After an
// error there is no more.
func (c *Client) Hosts(ctx context.Context, f Filter) iter.Seq2[*Host, error] {
	if err := f.check(); err != nil {
		return failed[Host](err)
	}
	return convert(c.listHosts(ctx, f), c.host)
}

func (c *Client) listHosts(ctx context.Context, f Filter) iter.Seq2[*api.HostResponse, error] {
	return list(ctx, c, func(project, cursor string) (*api.HostListResponse, error) {
		return c.api.ListHosts(ctx, project, &api.ListHostsQuery{
			Tag: f.Tags, Q: f.Text, Status: values(f.Status), Limit: pageSize, Cursor: cursor,
		})
	}, func(p *api.HostListResponse) []api.HostResponse { return p.Hosts })
}

func (c *Client) host(h *api.HostResponse) *Host {
	seen, _ := time.Parse(time.RFC3339, h.LastSeenAt)
	tags := map[string]string{}
	for _, t := range h.Tags {
		tags[t.Key] = t.Value
	}
	return &Host{
		ID: h.ID, AgentID: h.AgentID, Name: cmp.Or(h.PrimaryAlias, h.Hostname, h.ID),
		OS: h.OS, Address: h.PrimaryIP, Online: h.Online, Tags: tags, LastSeen: seen, client: c,
	}
}

// Host is the host with this alias, hostname or ID.
func (c *Client) Host(ctx context.Context, name string) (*Host, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("host %q: %w", name, ErrNotFound)
	}
	var found []*Host
	for h, err := range c.listHosts(ctx, Filter{Text: name}) {
		if err != nil {
			return nil, err
		}
		if h.ID == name || h.AgentID == name {
			return c.host(h), nil
		}
		if h.Hostname == name || h.PrimaryAlias == name {
			found = append(found, c.host(h))
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("host %q: %w", name, ErrNotFound)
	case 1:
		return found[0], nil
	}
	ids := make([]string, len(found))
	for i, h := range found {
		ids[i] = h.ID
	}
	return nil, fmt.Errorf("host %q: %w: use the ID of one of %s", name, ErrAmbiguous, strings.Join(ids, ", "))
}

// hostID is the ID of the host called name, or empty without a name.
func (c *Client) hostID(ctx context.Context, name string) (string, error) {
	if name == "" {
		return "", nil
	}
	h, err := c.Host(ctx, name)
	if err != nil {
		return "", err
	}
	return h.ID, nil
}
