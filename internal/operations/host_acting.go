package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What a person has done to a container or a service of a host. It goes on when
// they leave, once at a time for each, and get_inventory_status tells of it.

// Kinds of targets.
const (
	actOnContainer = "container"
	actOnService   = "service"
)

// Acting is what is being done to a container or a service of a host.
type Acting struct {
	Kind string `json:"kind" enums:"container,service"`
	// Target is the full ID of a container, or the name of a service.
	Target    string `json:"target" jsonschema:"The full ID of a container, or the name of a service."`
	Action    string `json:"action" enums:"start,stop,restart,enable,disable"`
	SinceUnix int64  `json:"since_unix"`
}

func actings(acts []storage.HostAct) []Acting {
	out := make([]Acting, len(acts))
	for i, a := range acts {
		kind, target, _ := strings.Cut(a.Target, ":")
		out[i] = Acting{Kind: kind, Target: target, Action: a.Action, SinceUnix: a.Since.Unix()}
	}
	return out
}

// act runs do to its end, also when who asked leaves. It is refused while
// something is done to the same target on one of the hosts. name is that of the
// target for people. do returns why it failed, on single hosts by their id.
func (s *Service) act(ctx context.Context, c *Call, hosts []*storage.Host, a acted, do func(context.Context) (map[string]error, error)) error {
	done, err := s.detached.take(ctx)
	if err != nil {
		return err
	}
	defer done()
	asked := ctx
	ctx = context.WithoutCancel(ctx)
	for _, h := range hosts {
		id, since, err := s.beginAct(ctx, c, h, a.kind+":"+a.target, a.action)
		if err != nil {
			return &Error{Kind: apierror.CodeInternal, Msg: "note the action", Err: err}
		}
		if id == "" {
			return Errorf(apierror.CodeConflict, "something is being done to this %s on %s since %s; wait for its end",
				a.kind, h.Hostname, since.UTC().Format(time.RFC3339))
		}
		defer s.endWork(ctx, id)
	}
	task := taskKindServiceAction
	if a.kind == actOnContainer {
		task = taskKindContainerAction
	}
	end, err := s.follow(asked, c, followed{kind: task, title: a.action + " " + a.name, hosts: hosts, limit: a.limit})
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "store the task", Err: err}
	}
	how := followedEnd{err: errors.New("it broke off")} // should do panic
	defer func() { end(how) }()
	how.hosts, how.err = do(ctx)
	return how.err
}

// acted is what act does to what, for limit at most.
type acted struct {
	kind, target, name, action string
	limit                      time.Duration
}

func (s *Service) beginAct(ctx context.Context, c *Call, h *storage.Host, target, action string) (string, time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, workDBTimeout)
	defer cancel()
	return s.db.HostWork().BeginAct(ctx, h, c.Caller.UserID, target, action, time.Now())
}

// maxActTarget is longer than any name of a service.
const maxActTarget = 512

// noted says whether an action on a service is one to tell of; the plugin
// refuses what it does not know.
func (a serviceAction) noted() bool {
	return a.Name != "" && len(a.Name) <= maxActTarget && slices.Contains([]string{"start", "stop", "restart", "enable", "disable"}, a.Action)
}
