package operations

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/checks"
)

// Who may not manage the alerts of a project is told that a channel of one
// fails, but not which and why.
func TestServerChecksHideChannels(t *testing.T) {
	f := newFixture(t)
	f.svc.checks = &checks.List{}
	f.svc.checks.Add("alerts", func(context.Context) ([]checks.Check, error) {
		return []checks.Check{{
			Name: "channel", About: "On-call", Project: "A", State: checks.Problem, Link: "/projects/a/alerts/channels",
			Reason: checks.Text{Code: "channel_failing"}, Fix: &checks.Text{Code: "channel_failing"},
		}}, nil
	})
	for caller, about := range map[string]string{"global-admin": "On-call", "viewer": ""} {
		out, err := f.svc.getServerChecks(t.Context(), &Call{Caller: f.callers[caller]}, nil)
		if err != nil {
			t.Fatal(err)
		}
		c := out.Checks[0]
		if out.Problems != 1 || c.State != checks.Problem || c.About != about || (c.Link == "") != (about == "") || (c.Reason.Code == "channel_hidden") != (about == "") {
			t.Errorf("%s: %+v", caller, out)
		}
	}
}
