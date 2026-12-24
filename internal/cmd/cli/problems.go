package cli

import (
	"cmp"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type problemCmd struct {
	List problemListCmd `cmd:"" help:"List the problems that nobody marked as expected, the worst first."`
}

type problemListCmd struct {
	Host     string   `complete:"host" placeholder:"HOST" help:"Only those of this host, by name or ID."`
	Tag      tag      `placeholder:"KEY=VALUE" help:"Only hosts with this tag; KEY alone for any value."`
	Severity []string `complete:"critical,high,medium,low,info" placeholder:"SEVERITY" help:"${severity}"`
	Kind     []string `complete:"hardware,services,backups" placeholder:"KIND" help:"Only these, separated by commas: hardware, services, backups."`
	jsonFlag
	connection
}

func (c *problemListCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	host, err := hostID(rc, client, c.Host)
	if err != nil {
		return err
	}
	rows, err := pages(func(cursor string) (*api.Problems, error) {
		return client.API().ListProblems(rc, project, &api.ListProblemsQuery{
			HostID: host, Tag: string(c.Tag), Severity: c.Severity, Kind: c.Kind, Limit: pageSize, Cursor: cursor,
		})
	}, func(p *api.Problems) []api.Problem { return p.Problems })
	if err != nil {
		return err
	}
	return show(rc, rows, "No problems.", []string{"SEVERITY", "HOST", "WHAT", "PROBLEM", "SINCE"},
		func(p api.Problem) []string {
			return []string{p.Severity, cmp.Or(p.Hostname, "every host"), cmp.Or(p.Name, p.Item), p.Title, when(time.Unix(p.FirstSeenUnix, 0))}
		})
}
