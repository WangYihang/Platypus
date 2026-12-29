package operations

import (
	"context"
	"slices"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Channels of the whole server, which are told of all projects. They are run by
// the operations on the channels of a project, but for who may do it. All of it
// needs admin:settings.

// MaxServerChannels is how many channels the server may have.
const MaxServerChannels = storage.MostServerChannels

// ServerWide is a request for the channels of a project that is about those of
// the server instead. Its Project stays empty.
type ServerWide[Req any] struct{ Of Req }

func (*ServerWide[Req]) scope() Scope { return Scope{Server: true} }

// ServerChannelView is what a project sees of a channel of the server.
type ServerChannelView struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind" enums:"json,slack,feishu,telegram,wecom,dingtalk,email,ntfy,gotify,bark,discord"`
	LeastSeverity string   `json:"least_severity,omitempty" enums:"critical,high,medium,low,info"`
	HostEvents    bool     `json:"host_events"`
	Events        []string `json:"events" enums:"host.pending,host.approved,bulk_task.ended,terminal.opened,plugin.installed,plugin.upgraded,enrollment_token.created,inspection.ended,server.disk_low,account.new_admin,account.protection_removed,account.wide_token,account.new_network,account.failed_sign_ins"`
}

// SameAddress is another channel that sends to the same address.
type SameAddress struct {
	Name string `json:"name"`
	// Project is the name of its project, absent for one of the server.
	Project string `json:"project,omitempty"`
}

func (s *Service) registerServerChannels() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryServer, Action: action}
	}
	s.ListServerChannels = define(s, Spec{Name: "list_server_channels", Action: authz.AdminSettings, Reach: ReachNoHosts}, serverWide(s.listAlertChannels))
	s.CreateServerChannel = define(s, Spec{
		Name: "create_server_channel", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Additive, Audit: audit("server_channel.create"),
	}, serverWide(s.createAlertChannel))
	s.ListServerChannelDeliveries = define(s, Spec{Name: "list_server_channel_deliveries", Action: authz.AdminSettings, Reach: ReachNoHosts},
		ofServerChannel(s, func(r *ListAlertChannelDeliveriesRequest) string { return r.ID }, s.listAlertChannelDeliveries))
	s.UpdateServerChannel = define(s, Spec{
		Name: "update_server_channel", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Destructive, Audit: audit("server_channel.update"),
	}, ofServerChannel(s, func(r *UpdateAlertChannelRequest) string { return r.ID }, s.updateAlertChannel))
	s.DeleteServerChannel = define(s, Spec{
		Name: "delete_server_channel", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Destructive, Audit: audit("server_channel.delete"),
	}, ofServerChannel(s, channelID, s.deleteAlertChannel))
	s.TestServerChannel = define(s, Spec{
		Name: "test_server_channel", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Additive, Audit: audit("server_channel.test"),
	}, ofServerChannel(s, channelID, s.testAlertChannel))
	s.AnswerAccountEvents = define(s, Spec{
		Name: "answer_account_events", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Destructive, Audit: audit("server_channel.account_events"),
	}, s.answerAccountEvents)
	s.PreviewServerHostMessage = define(s, Spec{Name: "preview_server_host_message", Action: authz.AdminSettings, Reach: ReachNoHosts}, serverWide(s.previewHostMessage))
	s.RetryServerDelivery = define(s, Spec{
		Name: "retry_server_delivery", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Additive, Audit: audit("server_delivery.retry"),
	}, serverWide(func(ctx context.Context, c *Call, req *RetryAlertDeliveryRequest) (*RetriedAlertDelivery, error) {
		if err := s.serverObject(ctx, c, ObjectAlertDelivery, req.ID); err != nil {
			return nil, err
		}
		return s.retryAlertDelivery(ctx, c, req)
	}))
}

func channelID(r *AlertChannelRequest) string { return r.ID }

func serverWide[Req, Res any](run RunFunc[Req, Res]) RunFunc[ServerWide[Req], Res] {
	return func(ctx context.Context, c *Call, req *ServerWide[Req]) (*Res, error) { return run(ctx, c, &req.Of) }
}

// ofServerChannel is serverWide for a request about one channel.
func ofServerChannel[Req, Res any](s *Service, id func(*Req) string, run RunFunc[Req, Res]) RunFunc[ServerWide[Req], Res] {
	return serverWide(func(ctx context.Context, c *Call, req *Req) (*Res, error) {
		if err := s.serverObject(ctx, c, ObjectAlertChannel, id(req)); err != nil {
			return nil, err
		}
		return run(ctx, c, req)
	})
}

// serverObject sets c.Object to a channel of the server, or one of its
// messages. That of a project is not found.
func (s *Service) serverObject(ctx context.Context, c *Call, kind, id string) error {
	project, object, err := s.alertObjectByID(ctx, &ObjectRef{Kind: kind, ID: id})
	if err != nil {
		return err
	}
	if project != "" {
		return lookupError(storage.ErrNotFound, kind, "load "+kind)
	}
	c.Object = object
	return nil
}

// applyServerOnly sets what only a channel of the server has, and refuses what
// it has not.
func (s *Service) applyServerOnly(ctx context.Context, c *Call, f *AlertChannelFields, w *storage.AlertChannel) error {
	if w.ProjectID != "" {
		if f.LeastSeverity != nil {
			return Errorf(apierror.CodeInvalidArgument, "least_severity: the channel of a project gets the alerts of the rules that name it")
		}
		return nil
	}
	if f.WeeklySummary != nil && f.WeeklySummary.Every != "" || f.Settings[alerts.SettingWeeklyReport] != "" {
		return Errorf(apierror.CodeInvalidArgument, "weekly_summary: only the channels of projects have it")
	}
	if f.LeastSeverity == nil || *f.LeastSeverity == w.LeastSeverity {
		return nil
	}
	if *f.LeastSeverity != "" {
		if !slices.Contains(alerts.Severities, *f.LeastSeverity) {
			return Errorf(apierror.CodeInvalidArgument, "least_severity must be empty or one of %v", alerts.Severities)
		}
		if err := s.mayTell(ctx, c, "least_severity", authz.AlertsManage); err != nil {
			return err
		}
	}
	w.LeastSeverity = *f.LeastSeverity
	return nil
}

// serverChannels are what a project sees of the channels of the server.
func (s *Service) serverChannels(ctx context.Context) ([]ServerChannelView, error) {
	rows, _, err := s.db.Alerts().ChannelsPage(ctx, "", storage.PageOpts{Limit: MaxServerChannels})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the channels of the server", Err: err}
	}
	out := []ServerChannelView{}
	for _, w := range rows {
		if w.Enabled {
			out = append(out, ServerChannelView{w.Name, w.Kind, w.LeastSeverity, w.HostEvents, append([]string{}, w.Events...)})
		}
	}
	return out, nil
}

// sameAddress returns the channels that send to where w does: for one of a
// project those of the server, for one of the server all others. Both send, as
// they may tell of different things.
func (s *Service) sameAddress(ctx context.Context, w *storage.AlertChannel) ([]SameAddress, error) {
	same, err := s.channels.SameAddress(ctx, w)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "compare channels", Err: err}
	}
	var out []SameAddress
	for _, o := range same {
		v := SameAddress{Name: o.Name}
		if o.ProjectID != "" {
			p, err := s.db.Projects().GetByID(ctx, o.ProjectID)
			if err != nil {
				return nil, &Error{Kind: apierror.CodeInternal, Msg: "read project", Err: err}
			}
			v.Project = p.Name
		}
		out = append(out, v)
	}
	return out, nil
}
