package operations

import (
	"context"
	"slices"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// AnswerAccountEventsRequest answers once for the server whether its channels are
// told when accounts or rights change. An upgrade does not turn that on.
type AnswerAccountEventsRequest struct {
	On *bool `json:"on" binding:"required"`
}

func (*AnswerAccountEventsRequest) scope() Scope { return Scope{Server: true} }

// AnsweredAccountEvents says how many channels are told now and were not before.
type AnsweredAccountEvents struct {
	Changed int `json:"changed"`
}

func (s *Service) answerAccountEvents(ctx context.Context, c *Call, req *AnswerAccountEventsRequest) (*AnsweredAccountEvents, error) {
	if req.On == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "on is required")
	}
	on := *req.On
	c.setMeta("on", on)
	if on {
		if err := s.mayTell(ctx, c, "the events about accounts and rights", authz.ActivityRead); err != nil {
			return nil, err
		}
	}
	n, err := s.db.Alerts().AnswerAccountEvents(ctx, on, c.Caller.UserID, s.now())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "change the channels of the server", Err: err}
	}
	c.setMeta("channels", n)
	s.alertsChanged(c)
	return &AnsweredAccountEvents{Changed: n}, nil
}

// usualServerEvents are those of a new channel of the server that names none: few
// messages, about what nobody should miss. Who may not read the activity log
// gives a channel nothing of it.
func (s *Service) usualServerEvents(ctx context.Context, c *Call) ([]string, error) {
	missing, err := s.missing(ctx, c, []authz.Action{authz.ActivityRead})
	if err != nil || len(missing) > 0 {
		return []string{storage.EventServerDiskLow}, err
	}
	return append(slices.Clone(storage.AccountEvents), storage.EventServerDiskLow), nil
}
