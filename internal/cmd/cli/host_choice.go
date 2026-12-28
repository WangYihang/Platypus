package cli

import (
	"context"
	"fmt"
	"slices"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// hostChoice is how a command for many hosts names them: one of the three.
type hostChoice struct {
	names []string
	tag   tags
	all   bool
}

// check has in how the way to name hosts, an argument or a flag.
func (h hostChoice) check(how string) error {
	chosen := 0
	for _, is := range []bool{len(h.names) > 0, len(h.tag) > 0, h.all} {
		if is {
			chosen++
		}
	}
	switch chosen {
	case 0:
		return usagef("no hosts: %s --tag or --all", how)
	case 1:
		return nil
	}
	return usagef("choose the hosts in one way: %s --tag or --all", how)
}

// selector is for the activity log.
func (h hostChoice) selector() *string {
	if len(h.names) > 0 {
		return nil
	}
	return new(platypus.Filter{Tags: h.tag, All: h.all}.String())
}

// where names the project and its server, so that nobody changes another
// place than they think.
func (c *connection) where(ctx context.Context, client *platypus.Client, project string) (string, error) {
	a, err := c.account()
	if err != nil {
		return "", err
	}
	all, err := client.API().ListProjects(ctx) // get_project takes a permission that login does not ask for
	if err != nil {
		return "", err
	}
	name := project
	if i := slices.IndexFunc(all.Projects, func(p api.ProjectResponse) bool { return p.ID == project }); i >= 0 {
		name = all.Projects[i].Name
	}
	return fmt.Sprintf("%s (%s)", name, hostOf(a.server)), nil
}

// agents are those of the hosts.
func (h hostChoice) agents(rc *runContext, client *platypus.Client, project string) ([]string, error) {
	var out []string
	for _, name := range h.names {
		host, err := client.Host(rc, name)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, host.AgentID) {
			out = append(out, host.AgentID)
		}
	}
	if len(h.names) > 0 {
		return out, nil
	}
	hosts, err := listHosts(rc, client, project, &api.ListHostsQuery{Tag: h.tag})
	if err != nil {
		return nil, err
	}
	for _, host := range hosts {
		if host.ApprovalStatus == "approved" && host.AgentID != "" {
			out = append(out, host.AgentID)
		}
	}
	if left := len(hosts) - len(out); left > 0 {
		rc.say("Without %s not approved.", count(left, "host"))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("host: %w: none matches", platypus.ErrNotFound)
	}
	return out, nil
}

func listHosts(ctx context.Context, client *platypus.Client, project string, q *api.ListHostsQuery) ([]api.HostResponse, error) {
	return pages(func(cursor string) (*api.HostListResponse, error) {
		q.Limit, q.Cursor = pageSize, cursor
		return client.API().ListHosts(ctx, project, q)
	}, func(p *api.HostListResponse) []api.HostResponse { return p.Hosts })
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
