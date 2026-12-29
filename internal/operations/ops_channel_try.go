package operations

import (
	"context"
	"errors"
	"strings"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

func (s *Service) testAlertChannel(ctx context.Context, c *Call, _ *AlertChannelRequest) (*AlertChannelTest, error) {
	w := c.Object.(*storage.AlertChannel)
	c.setTarget("alert_channel", w.ID, w.Name)
	c.setMeta("target", w.Target)
	if s.channels == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "channels are not available on this server")
	}
	by, err := s.tester(ctx, c)
	if err != nil {
		return nil, err
	}
	err = s.channels.Test(ctx, w, by)
	var failed *notify.SendError
	if err != nil && !errors.As(err, &failed) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "test channel", Err: err}
	}
	s.alertsChanged(c)
	if failed != nil {
		c.setMeta("error", failed.Reason)
		return &AlertChannelTest{Error: failed.Reason}, nil
	}
	return &AlertChannelTest{OK: true}, nil
}

// tester is the caller as a test message names them: as in the other messages
// about what somebody did, the owner of a token, and nobody whose name is an
// address.
func (s *Service) tester(ctx context.Context, c *Call) (alerts.Tester, error) {
	by := alerts.Tester{Name: s.username(ctx, c.Caller.UserID, map[string]string{})}
	if strings.Contains(by.Name, "@") {
		by.Name = ""
	}
	if c.Resource.Server { // no rule names its channels
		return by, nil
	}
	var err error
	by.Kinds, err = s.visibleAlertKinds(ctx, c)
	return by, err
}
