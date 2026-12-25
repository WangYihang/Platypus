package operations

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/schedule"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// Channels that alerts are sent to. All of it needs alerts:manage.
// Its settings, such as a URL, often are credentials, so they are never
// returned or audited: the target stands for them.

// MaxAlertChannels is how many channels a project may have.
const MaxAlertChannels = 20

const maxAlertChannelName = 100

// AlertChannelView is a channel as the API shows it. Times are Unix
// milliseconds, absent when unset.
type AlertChannelView struct {
	ID string `json:"id"`
	// ProjectID is absent for a channel of the server.
	ProjectID string `json:"project_id,omitempty"`
	Name      string `json:"name"`
	Kind      string `json:"kind" enums:"json,slack,feishu,telegram,wecom,dingtalk,email,ntfy,gotify,bark,discord"`
	// Target says where it sends to: the host of a URL, a chat id,
	// or the recipients of mails.
	Target  string `json:"target"`
	Enabled bool   `json:"enabled"`
	// Language is that of its messages. Those of json are always in English.
	Language string `json:"language" enums:"en-US,zh-CN"`
	// TimeZone is that of the times in its messages and of its weekly
	// summary, a name of the IANA database.
	TimeZone string `json:"time_zone"`
	// HostEvents: it is told of hosts that go online or offline.
	HostEvents bool `json:"host_events"`
	// Events are the other events it is told of.
	Events []string `json:"events" enums:"host.pending,host.approved,bulk_task.ended,terminal.opened,plugin.installed,plugin.upgraded,enrollment_token.created,inspection.ended"`
	// HostTemplate has its words for the message about one host, absent for the
	// built-in ones.
	HostTemplate *storage.HostTemplate `json:"host_template,omitempty"`
	// WeeklySummary is when it is told what the project needs, in the time zone of
	// the channel; absent for never.
	WeeklySummary *storage.Schedule `json:"weekly_summary,omitempty"`
	// Settings are the names of the settings that are stored. Their values
	// are never returned.
	Settings []string `json:"settings"`
	LastOKMs int64    `json:"last_ok_at_ms,omitempty"`
	// LastError is why the last message did not arrive, absent once one
	// arrived again.
	LastError     string `json:"last_error,omitempty"`
	LastErrorAtMs int64  `json:"last_error_at_ms,omitempty"`
	CreatedAtMs   int64  `json:"created_at_ms"`
	UpdatedAtMs   int64  `json:"updated_at_ms"`
	UpdatedBy     string `json:"updated_by,omitempty"`
	UpdatedByName string `json:"updated_by_name,omitempty"`
	// LeastSeverity is from which severity on a channel of the server gets
	// alerts, absent for none.
	LeastSeverity string `json:"least_severity,omitempty" enums:"critical,high,medium,low,info"`
	// SameAddress are channels that send to the same address, in the answer to
	// a change only: of the server for one of a project, else all others.
	SameAddress []SameAddress `json:"same_address,omitempty"`
}

// AlertChannelsPage is one page of channels.
type AlertChannelsPage struct {
	Channels   []AlertChannelView `json:"channels"`
	NextCursor string             `json:"next_cursor,omitempty"`
	// ServerChannels are those of the server that also tell of the project;
	// absent in the list of the server's.
	ServerChannels []ServerChannelView `json:"server_channels,omitempty"`
	// ServerBot: the server has a bot of its own that is told of the hosts
	// of all projects.
	ServerBot bool `json:"server_bot"`
	// TimeZone is that of a new channel that names none, absent when nobody
	// chose one for the server; then it is UTC.
	TimeZone string `json:"time_zone,omitempty"`
	// Unavailable are the kinds this server cannot send to, with the reason.
	Unavailable map[string]string `json:"unavailable"`
}

// AlertChannelDelivery is a message to a channel and how much it told.
type AlertChannelDelivery struct {
	ID          string `json:"id"`
	State       string `json:"state" enums:"pending,sent,failed"`
	Attempts    int    `json:"attempts"`
	CreatedAtMs int64  `json:"created_at_ms"`
	// NextAttemptAtMs is when a pending one is sent, at the earliest.
	NextAttemptAtMs int64  `json:"next_attempt_at_ms,omitempty"`
	Error           string `json:"error,omitempty"`
	FinishedAtMs    int64  `json:"finished_at_ms,omitempty"`
	// Opened, Resolved, Taken and Released count alerts, without those deleted
	// since. Released ones were given back.
	Opened       int `json:"opened"`
	Resolved     int `json:"resolved"`
	Taken        int `json:"taken"`
	Released     int `json:"released"`
	HostsOnline  int `json:"hosts_online"`
	HostsOffline int `json:"hosts_offline"`
	Events       int `json:"events"`
	// WeeklySummary: it is the weekly summary, which counts none of these.
	WeeklySummary bool `json:"weekly_summary"`
}

// AlertChannelDeliveriesPage is one page of a channel's messages.
type AlertChannelDeliveriesPage struct {
	Deliveries []AlertChannelDelivery `json:"deliveries"`
	NextCursor string                 `json:"next_cursor,omitempty"`
}

// ListAlertChannelDeliveriesRequest lists a channel's messages, the latest
// first.
type ListAlertChannelDeliveriesRequest struct {
	Project string
	ID      string
	ListPage
}

func (r *ListAlertChannelDeliveriesRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertChannel, ID: r.ID}}
}

// AlertDeliveryView is what a channel was told about an alert, or will
// be.
type AlertDeliveryView struct {
	// ID is absent while it waits to join a message.
	ID          string `json:"id,omitempty"`
	ChannelID   string `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	// OfServer is whether the channel is one of the server. Its error is left
	// out, as it may say where it sends to.
	OfServer bool   `json:"of_server,omitempty"`
	Event    string `json:"event" enums:"opened,resolved,taken,released"`
	State    string `json:"state" enums:"pending,sent,failed"`
	Attempts int    `json:"attempts"`
	// NextAttemptAtMs is when a pending one is sent, at the earliest.
	NextAttemptAtMs int64  `json:"next_attempt_at_ms,omitempty"`
	Error           string `json:"error,omitempty"`
	FinishedAtMs    int64  `json:"finished_at_ms,omitempty"`
}

// ListAlertChannelsRequest lists a project's channels, the oldest first.
type ListAlertChannelsRequest struct {
	Project string
	ListPage
}

func (r *ListAlertChannelsRequest) scope() Scope { return Scope{Project: r.Project} }

// AlertChannelFields are what a user chooses of a channel. In a change,
// absent fields stay.
type AlertChannelFields struct {
	Name    *string `json:"name,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
	// Language is that of the messages, en-US for a new channel that names
	// none. json has no other: it is for programs.
	Language *string `json:"language,omitempty" enums:"en-US,zh-CN"`
	// TimeZone is that of the times in the messages and of the weekly summary,
	// a name of the IANA database such as Europe/Berlin. A new channel that
	// names none has that of the server.
	TimeZone *string `json:"time_zone,omitempty"`
	// LeastSeverity is only for channels of the server, which no rule names:
	// they get all alerts from this severity on, "" for none.
	LeastSeverity *string `json:"least_severity,omitempty" enums:"critical,high,medium,low,info"`
	// HostEvents has the channel told of hosts that go online or offline, with
	// what is known of them. To turn it on also needs hosts:read and
	// inventory:read.
	HostEvents *bool `json:"host_events,omitempty"`
	// Events are the other events the channel is told of, [] for none. To
	// add one also needs activity:read, and enrollment_token.created
	// hosts:enroll.
	Events *[]string `json:"events,omitempty" enums:"host.pending,host.approved,bulk_task.ended,terminal.opened,plugin.installed,plugin.upgraded,enrollment_token.created,inspection.ended"`
	// HostTemplate has the words of messages about one or two hosts that went
	// online or offline, in place of the built-in ones; {} for those. Title and
	// text are templates as in Go, with fields, if, and, or, not, eq and ne; the
	// preview has the fields. json has none.
	HostTemplate *storage.HostTemplate `json:"host_template,omitempty"`
	// WeeklySummary has the channel told once a week of disks that are
	// nearly full, security updates, alerts and hosts that are gone; every is
	// week, {} for never. It has no time_zone: that of the channel counts. To turn it on also needs hosts:read and
	// inventory:read.
	WeeklySummary *storage.Schedule `json:"weekly_summary,omitempty"`
	// Settings depend on the kind. All but telegram and email have url;
	// json, feishu and dingtalk may have signing_key: the key of the HMAC,
	// and the bot's signing secret. json may have host_details, "true" for
	// messages with the addresses, tags and system of their hosts, which also
	// needs hosts:read. All may have people and note, and all but json addresses:
	// "true" for messages about a host with the names of the people who worked
	// on it, its note and its IP addresses; people needs activity:read, the
	// others hosts:read. In json they add to host_details. telegram has bot_token, chat_id and
	// optionally topic_id, ntfy topic and optionally token, gotify token,
	// bark device_key, and email recipients, separated by commas. email may
	// have weekly_report, "true" for a weekly summary with a PDF that names
	// all hosts concerned; it needs what weekly_summary needs. In a change ""
	// removes one, and those that are absent stay.
	Settings map[string]string `json:"settings,omitempty"`
}

// CreateAlertChannelRequest adds a channel.
type CreateAlertChannelRequest struct {
	Project string
	Kind    string
	AlertChannelFields
}

func (r *CreateAlertChannelRequest) scope() Scope { return Scope{Project: r.Project} }

// UpdateAlertChannelRequest changes a channel.
type UpdateAlertChannelRequest struct {
	Project string
	ID      string
	AlertChannelFields
}

func (r *UpdateAlertChannelRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertChannel, ID: r.ID}}
}

// AlertChannelRequest names a channel of a project.
type AlertChannelRequest struct {
	Project string
	ID      string
}

func (r *AlertChannelRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertChannel, ID: r.ID}}
}

// DeletedAlertChannel is the answer to deleting a channel.
type DeletedAlertChannel struct {
	Deleted bool `json:"deleted"`
}

// AlertChannelTest is how a test message went.
type AlertChannelTest struct {
	OK bool `json:"ok"`
	// Error is why it did not arrive.
	Error string `json:"error,omitempty"`
}

// RetryAlertDeliveryRequest has a failed message sent again.
type RetryAlertDeliveryRequest struct {
	Project string
	ID      string
}

func (r *RetryAlertDeliveryRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertDelivery, ID: r.ID}}
}

// RetriedAlertDelivery is the answer to a retry: the message is sent
// within seconds.
type RetriedAlertDelivery struct {
	Pending bool `json:"pending"`
}

func (s *Service) registerAlertChannels() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryAdmin, Action: action, Target: TargetProject}
	}
	s.ListAlertChannels = define(s, Spec{Name: "list_alert_channels", Action: authz.AlertsManage}, s.listAlertChannels)
	s.ListAlertChannelDeliveries = define(s, Spec{Name: "list_alert_channel_deliveries", Action: authz.AlertsManage}, s.listAlertChannelDeliveries)
	s.CreateAlertChannel = define(s, Spec{
		Name: "create_alert_channel", Action: authz.AlertsManage, SideEffect: Additive, Audit: audit("alert_channel.create"),
	}, s.createAlertChannel)
	s.UpdateAlertChannel = define(s, Spec{
		Name: "update_alert_channel", Action: authz.AlertsManage, SideEffect: Destructive, Audit: audit("alert_channel.update"),
	}, s.updateAlertChannel)
	s.DeleteAlertChannel = define(s, Spec{
		Name: "delete_alert_channel", Action: authz.AlertsManage, SideEffect: Destructive, Audit: audit("alert_channel.delete"),
	}, s.deleteAlertChannel)
	s.TestAlertChannel = define(s, Spec{
		Name: "test_alert_channel", Action: authz.AlertsManage, SideEffect: Additive, Audit: audit("alert_channel.test"),
	}, s.testAlertChannel)
	s.PreviewHostMessage = define(s, Spec{Name: "preview_host_message", Action: authz.AlertsManage}, s.previewHostMessage)
	s.RetryAlertDelivery = define(s, Spec{
		Name: "retry_alert_delivery", Action: authz.AlertsManage, SideEffect: Additive, Audit: audit("alert_delivery.retry"),
	}, s.retryAlertDelivery)
}

func (f *AlertChannelFields) empty() bool {
	return f.Name == nil && f.Enabled == nil && f.Language == nil && f.TimeZone == nil && f.LeastSeverity == nil && f.HostEvents == nil && f.Events == nil &&
		f.HostTemplate == nil && f.WeeklySummary == nil && len(f.Settings) == 0
}

func unknownChannel() error {
	return Errorf(apierror.CodeInvalidArgument, "channel_ids: the project has no such channel")
}

func alertDeliveryView(d storage.AlertDelivery) AlertDeliveryView {
	v := AlertDeliveryView{
		ID: d.ID, ChannelID: d.ChannelID, ChannelName: d.ChannelName, OfServer: d.OfServer, Event: d.Event, State: d.State, Attempts: d.Attempts,
		Error: d.Error, FinishedAtMs: d.FinishedAt,
	}
	if d.State == storage.DeliveryPending {
		v.NextAttemptAtMs = d.NextAttemptAt
	}
	if d.OfServer {
		v.Error = ""
	}
	return v
}

func (s *Service) alertChannelView(ctx context.Context, w *storage.AlertChannel, names map[string]string) AlertChannelView {
	v := AlertChannelView{
		ID: w.ID, ProjectID: w.ProjectID, Name: w.Name, Kind: w.Kind, Target: w.Target, Enabled: w.Enabled, Language: string(w.Language), TimeZone: w.TimeZone, HostEvents: w.HostEvents, LeastSeverity: w.LeastSeverity,
		Settings: append([]string{}, w.Settings...), Events: append([]string{}, w.Events...),
		LastOKMs: w.LastOKAt, LastError: w.LastError, LastErrorAtMs: w.LastErrorAt, CreatedAtMs: w.CreatedAt,
		UpdatedAtMs: w.UpdatedAt, UpdatedBy: w.UpdatedBy, UpdatedByName: s.username(ctx, w.UpdatedBy, names),
	}
	if w.Summary != (storage.Schedule{}) {
		summary := w.Summary
		summary.TimeZone = ""
		v.WeeklySummary = &summary
	}
	if w.HostTemplate != (storage.HostTemplate{}) {
		v.HostTemplate = &w.HostTemplate
	}
	return v
}

func (s *Service) listAlertChannels(ctx context.Context, c *Call, req *ListAlertChannelsRequest) (*AlertChannelsPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	rows, next, err := s.db.Alerts().ChannelsPage(ctx, c.Resource.ProjectID, page)
	if err != nil {
		return nil, listError("list channels", err)
	}
	names := map[string]string{}
	out := &AlertChannelsPage{Channels: make([]AlertChannelView, len(rows)), NextCursor: next, Unavailable: map[string]string{}}
	if s.channels != nil {
		out.ServerBot, out.TimeZone, out.Unavailable = s.channels.ServerBot != "", s.channels.DefaultZone(), s.channels.Unavailable()
	}
	for i, w := range rows {
		out.Channels[i] = s.alertChannelView(ctx, w, names)
	}
	if c.Resource.ProjectID != "" {
		out.ServerChannels, err = s.serverChannels(ctx)
	}
	return out, err
}

func (s *Service) listAlertChannelDeliveries(ctx context.Context, c *Call, req *ListAlertChannelDeliveriesRequest) (*AlertChannelDeliveriesPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	rows, next, err := s.db.Alerts().ChannelDeliveries(ctx, c.Object.(*storage.AlertChannel).ID, page)
	if err != nil {
		return nil, listError("list the messages of a channel", err)
	}
	out := &AlertChannelDeliveriesPage{Deliveries: make([]AlertChannelDelivery, len(rows)), NextCursor: next}
	for i, d := range rows {
		v := alertDeliveryView(d.AlertDelivery)
		out.Deliveries[i] = AlertChannelDelivery{
			ID: v.ID, State: v.State, Attempts: v.Attempts, CreatedAtMs: d.CreatedAt, NextAttemptAtMs: v.NextAttemptAtMs, Error: v.Error,
			FinishedAtMs: v.FinishedAtMs, Opened: d.Opened, Resolved: d.Resolved, Taken: d.Taken, Released: d.Released, HostsOnline: d.Hosts.Online, HostsOffline: d.Hosts.Offline,
			Events: d.Events, WeeklySummary: d.Summary,
		}
	}
	return out, nil
}

func applyLanguage(f *AlertChannelFields, w *storage.AlertChannel) error {
	if f.Language == nil {
		return nil
	}
	l, known := translate.Parse(*f.Language)
	if !known {
		return Errorf(apierror.CodeInvalidArgument, "language must be %s or %s", translate.English, translate.Chinese)
	}
	if w.Kind == alerts.ChannelJSON && l != translate.English {
		return Errorf(apierror.CodeInvalidArgument, "language: the messages of json channels are for programs and always in English")
	}
	w.Language = l
	return nil
}

// applyChannel checks and trims the fields and sets them on w.
func (s *Service) applyChannel(ctx context.Context, f *AlertChannelFields, w *storage.AlertChannel) error {
	if s.channels == nil {
		return Errorf(apierror.CodeNotConfigured, "channels are not available on this server")
	}
	if f.Name != nil {
		w.Name = strings.TrimSpace(*f.Name)
	}
	if w.Name == "" || utf8.RuneCountInString(w.Name) > maxAlertChannelName || strings.ContainsFunc(w.Name, unicode.IsControl) {
		return Errorf(apierror.CodeInvalidArgument, "name must be 1 to %d characters on one line", maxAlertChannelName)
	}
	if f.Enabled != nil {
		w.Enabled = *f.Enabled
	}
	if err := applyLanguage(f, w); err != nil {
		return err
	}
	if w.TimeZone = cmp.Or(w.TimeZone, s.channels.DefaultZone(), "UTC"); f.TimeZone != nil {
		w.TimeZone = *f.TimeZone
	}
	if err := schedule.CheckZone(w.TimeZone); err != nil {
		return Errorf(apierror.CodeInvalidArgument, "%v", err)
	}
	check := s.channels.CheckChange
	if w.ID == "" {
		check = s.channels.CheckNew
	}
	target, err := check(ctx, w.Kind, f.Settings)
	if err != nil {
		return Errorf(apierror.CodeInvalidArgument, "%v", err)
	}
	w.Target = cmp.Or(target, w.Target)
	return nil
}

// notTwice refuses to tell an address of hosts that the server's bot tells.
func (s *Service) notTwice(ctx context.Context, f *AlertChannelFields, w *storage.AlertChannel) error {
	if !w.HostEvents || !w.Enabled {
		return nil
	}
	twice, err := s.channels.IsServerBot(ctx, w, f.Settings)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "read channel", Err: err}
	}
	if twice {
		return Errorf(apierror.CodeInvalidArgument, "host_events: the server's own bot sends these to the same address already")
	}
	return nil
}

// auditChannel records what of a channel may be recorded. before is its
// target until now.
func auditChannel(c *Call, w *storage.AlertChannel, before string, f *AlertChannelFields) {
	if w.Kind == alerts.ChannelEmail {
		had, has := alerts.Recipients(before), alerts.Recipients(w.Target)
		c.setMeta("recipients_added", without(has, had))
		c.setMeta("recipients_removed", without(had, has))
	}
	c.setTarget("alert_channel", w.ID, w.Name)
	c.setMeta("kind", w.Kind)
	c.setMeta("target", w.Target)
	c.setMeta("enabled", w.Enabled)
	c.setMeta("language", string(w.Language))
	c.setMeta("time_zone", w.TimeZone)
	if w.ProjectID == "" {
		c.setMeta("least_severity", w.LeastSeverity)
	}
	c.setMeta("host_events", w.HostEvents)
	c.setMeta("events", w.Events)
	c.setMeta("host_template", w.HostTemplate != (storage.HostTemplate{}))
	c.setMeta("weekly_summary", w.Summary.Every != "")
	c.setMeta("settings_changed", slices.Sorted(maps.Keys(f.Settings)))
	for _, name := range []string{alerts.SettingHostDetails, alerts.SettingWeeklyReport, alerts.SettingAddresses, alerts.SettingPeople, alerts.SettingNote} {
		if v, ok := f.Settings[name]; ok {
			c.setMeta(name, v != "")
		}
	}
}

// without returns what of list is not in other.
func without(list, other []string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(v string) bool { return slices.Contains(other, v) })
}

// mayTell refuses a caller who may not read what a channel is to be told.
func (s *Service) mayTell(ctx context.Context, c *Call, needs authz.Action, what string) error {
	_, err := s.authz.Authorize(ctx, &c.Caller.Principal, needs, tellsOf(c))
	if _, ok := errors.AsType[*authz.Denied](err); err != nil && !ok {
		return &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	if err != nil {
		return Errorf(apierror.CodeForbidden, "missing %s, which %s needs", needs, what)
	}
	return nil
}

// applyEvents sets the events w is told of. Who adds one, or the details of
// hosts, has to be allowed to read where it comes from.
func (s *Service) applyEvents(ctx context.Context, c *Call, f *AlertChannelFields, w *storage.AlertChannel) error {
	for name, needs := range map[string]authz.Action{
		alerts.SettingHostDetails: authz.HostsRead, alerts.SettingAddresses: authz.HostsRead, alerts.SettingNote: authz.HostsRead,
		alerts.SettingPeople: authz.ActivityRead,
	} {
		if f.Settings[name] == "" || slices.Contains(w.Settings, name) {
			continue
		}
		if err := s.mayTell(ctx, c, needs, name); err != nil {
			return err
		}
	}
	if f.Events == nil {
		return nil
	}
	chosen := slices.Compact(slices.Sorted(slices.Values(*f.Events)))
	for _, event := range without(chosen, w.Events) {
		if !slices.Contains(storage.ChannelEvents, event) {
			return Errorf(apierror.CodeInvalidArgument, "events: no such event; there are %s", strings.Join(storage.ChannelEvents, ", "))
		}
		needs := authz.ActivityRead
		switch event {
		case storage.EventEnrollmentTokenCreated:
			needs = authz.HostsEnroll
		case storage.EventInspectionEnded: // it counts the results of every check
			needs = authz.InventoryRead
		}
		if err := s.mayTell(ctx, c, needs, "the event "+event); err != nil {
			return err
		}
	}
	w.Events = chosen
	return nil
}

// mayTellHosts refuses a caller who may not read what a weekly summary, or a
// message about a host, says.
func (s *Service) mayTellHosts(ctx context.Context, c *Call, what string) error {
	for _, needs := range []authz.Action{authz.HostsRead, authz.InventoryRead} {
		if err := s.mayTell(ctx, c, needs, what); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) wantSummary(ctx context.Context, c *Call, wanted storage.Schedule, w *storage.AlertChannel) error {
	if wanted.Every == storage.EveryDay {
		return Errorf(apierror.CodeInvalidArgument, "weekly_summary: every has to be week")
	}
	if wanted.TimeZone != "" {
		return Errorf(apierror.CodeInvalidArgument, "weekly_summary: it has the time_zone of the channel")
	}
	if w.Summary == (storage.Schedule{}) && wanted != w.Summary {
		if err := s.mayTellHosts(ctx, c, "weekly_summary"); err != nil {
			return err
		}
	}
	w.Summary = wanted
	return nil
}

// applySummary sets when w is told the weekly summary, and the next time.
func (s *Service) applySummary(ctx context.Context, c *Call, f *AlertChannelFields, w *storage.AlertChannel) error {
	if f.Settings[alerts.SettingWeeklyReport] != "" && !slices.Contains(w.Settings, alerts.SettingWeeklyReport) {
		if err := s.mayTellHosts(ctx, c, alerts.SettingWeeklyReport); err != nil {
			return err
		}
	}
	if f.WeeklySummary != nil {
		if err := s.wantSummary(ctx, c, *f.WeeklySummary, w); err != nil {
			return err
		}
	}
	if w.Summary.Every != "" {
		w.Summary.TimeZone = w.TimeZone
	}
	var err error
	if w.Summary, w.SummaryNextAt, err = nextRun(w.Summary, s.now()); err != nil {
		return err
	}
	if !w.Enabled {
		w.SummaryNextAt = 0
	}
	return nil
}

// applyTold sets what w is told of besides alerts.
func (s *Service) applyTold(ctx context.Context, c *Call, f *AlertChannelFields, w *storage.AlertChannel) error {
	if err := s.applyServerOnly(ctx, c, f, w); err != nil {
		return err
	}
	if f.HostEvents != nil {
		if *f.HostEvents && !w.HostEvents {
			if err := s.mayTellHosts(ctx, c, "host_events"); err != nil {
				return err
			}
		}
		w.HostEvents = *f.HostEvents
	}
	if err := s.applyEvents(ctx, c, f, w); err != nil {
		return err
	}
	if err := s.notTwice(ctx, f, w); err != nil {
		return err
	}
	if err := applyTemplate(f, w); err != nil {
		return err
	}
	return s.applySummary(ctx, c, f, w)
}

func channelStoreError(err error, msg string) error {
	switch {
	case errors.Is(err, storage.ErrTooManyAlertChannels):
		return Errorf(apierror.CodeConflict, "there are %d channels, which is the most there may be: delete one first", MaxAlertChannels)
	case errors.Is(err, storage.ErrChannelSettings):
		return Errorf(apierror.CodeConflict, "the stored settings cannot be read with this server's key: enter all of them again")
	case errors.Is(err, cryptobox.ErrKEKMissing):
		return &Error{Kind: apierror.CodeNotConfigured, Msg: "channels are stored encrypted; set " + cryptobox.EnvVar, Err: err}
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}

func (s *Service) createAlertChannel(ctx context.Context, c *Call, req *CreateAlertChannelRequest) (*AlertChannelView, error) {
	w := &storage.AlertChannel{ProjectID: c.Resource.ProjectID, Kind: req.Kind, Enabled: true, Language: translate.English}
	if err := s.applyChannel(ctx, &req.AlertChannelFields, w); err != nil {
		return nil, err
	}
	if err := s.applyTold(ctx, c, &req.AlertChannelFields, w); err != nil {
		return nil, err
	}
	if err := s.db.Alerts().CreateChannel(ctx, w, req.Settings, MaxAlertChannels, c.Caller.UserID, s.now()); err != nil {
		return nil, channelStoreError(err, "create channel")
	}
	auditChannel(c, w, "", &req.AlertChannelFields)
	return s.changedAlertChannel(ctx, c, w.ID)
}

// changedAlertChannel announces a channel that was stored and returns it.
func (s *Service) changedAlertChannel(ctx context.Context, c *Call, id string) (*AlertChannelView, error) {
	s.alertsChanged(c)
	w, err := s.db.Alerts().Channel(ctx, id)
	if err != nil {
		return nil, lookupError(err, ObjectAlertChannel, "read channel")
	}
	v := s.alertChannelView(ctx, w, map[string]string{})
	v.SameAddress, err = s.sameAddress(ctx, w)
	return &v, err
}

func (s *Service) updateAlertChannel(ctx context.Context, c *Call, req *UpdateAlertChannelRequest) (*AlertChannelView, error) {
	w := c.Object.(*storage.AlertChannel)
	c.setTarget("alert_channel", w.ID, w.Name)
	if req.empty() {
		return nil, Errorf(apierror.CodeInvalidArgument, "nothing to change")
	}
	before := w.Target
	if err := s.applyChannel(ctx, &req.AlertChannelFields, w); err != nil {
		return nil, err
	}
	if err := s.applyTold(ctx, c, &req.AlertChannelFields, w); err != nil {
		return nil, err
	}
	if err := s.db.Alerts().UpdateChannel(ctx, w, req.Settings, c.Caller.UserID, s.now()); err != nil {
		return nil, channelStoreError(err, "update channel")
	}
	auditChannel(c, w, before, &req.AlertChannelFields)
	return s.changedAlertChannel(ctx, c, w.ID)
}

func (s *Service) deleteAlertChannel(ctx context.Context, c *Call, _ *AlertChannelRequest) (*DeletedAlertChannel, error) {
	w := c.Object.(*storage.AlertChannel)
	c.setTarget("alert_channel", w.ID, w.Name)
	c.setMeta("target", w.Target)
	if err := s.db.Alerts().DeleteChannel(ctx, w.ID); err != nil {
		return nil, lookupError(err, ObjectAlertChannel, "delete channel")
	}
	s.alertsChanged(c)
	return &DeletedAlertChannel{Deleted: true}, nil
}

func (s *Service) testAlertChannel(ctx context.Context, c *Call, _ *AlertChannelRequest) (*AlertChannelTest, error) {
	w := c.Object.(*storage.AlertChannel)
	c.setTarget("alert_channel", w.ID, w.Name)
	c.setMeta("target", w.Target)
	if s.channels == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "channels are not available on this server")
	}
	err := s.channels.Test(ctx, w)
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

func (s *Service) retryAlertDelivery(ctx context.Context, c *Call, req *RetryAlertDeliveryRequest) (*RetriedAlertDelivery, error) {
	d := c.Object.(*storage.AlertDelivery)
	c.setTarget("alert_channel", d.ChannelID, d.ChannelName)
	c.setMeta("delivery_id", req.ID)
	err := s.db.Alerts().RetryDelivery(ctx, req.ID, s.now())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeConflict, "only a failed message can be sent again, and only while its channel is on")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "retry delivery", Err: err}
	}
	s.alertsChanged(c)
	return &RetriedAlertDelivery{Pending: true}, nil
}
