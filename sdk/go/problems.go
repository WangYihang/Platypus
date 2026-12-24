package platypus

import (
	"context"
	"iter"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// ProblemFilter chooses problems. A problem must match all that is set. Kind
// and Severity may be several with commas.
type ProblemFilter struct {
	Kind     string // hardware, services or backups
	Severity string // critical, high, medium, low or info
	Host     string // by name or ID
	Tag      string // of the host: role=web, or role for any value
}

// Problem is something that is broken on a host now.
type Problem struct {
	Kind     string
	Severity string
	// Host is empty for a problem of every host.
	Host, HostID string
	Title        string
	Detail       string
	Remedy       string // what to do
	Since        time.Time
}

func newProblem(p *api.Problem) *Problem {
	return &Problem{
		Kind: p.Kind, Severity: p.Severity, Host: p.Hostname, HostID: p.HostID, Title: p.Title,
		Detail: p.Detail, Remedy: p.Remediation, Since: time.Unix(p.FirstSeenUnix, 0),
	}
}

// Problems are those that match f and that nobody marked as expected, the
// worst first. After an error there is no more.
func (c *Client) Problems(ctx context.Context, f ProblemFilter) iter.Seq2[*Problem, error] {
	if f.Tag != "" {
		if err := (Filter{Tags: []string{f.Tag}}).check(); err != nil {
			return failed[Problem](err)
		}
	}
	return func(yield func(*Problem, error) bool) {
		host, err := c.hostID(ctx, f.Host)
		if err != nil {
			yield(nil, err)
			return
		}
		rows := list(ctx, c, func(project, cursor string) (*api.Problems, error) {
			return c.api.ListProblems(ctx, project, &api.ListProblemsQuery{
				HostID: host, Kind: values(f.Kind), Severity: values(f.Severity), Tag: f.Tag, Limit: pageSize, Cursor: cursor,
			})
		}, func(p *api.Problems) []api.Problem { return p.Problems })
		convert(rows, newProblem)(yield)
	}
}
