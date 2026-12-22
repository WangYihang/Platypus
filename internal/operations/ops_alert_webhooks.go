package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Webhooks that alerts are sent to (#467). All of it needs alerts:manage.
// The URL of a webhook often is its credential, so neither it nor the
// signing key is ever returned or audited: the host stands for it.

// MaxAlertWebhooks is how many webhooks a project may have.
const MaxAlertWebhooks = 20

const maxAlertWebhookName = 100

// AlertWebhookView is a webhook as the API shows it. Times are Unix
// milliseconds, absent when unset.
type AlertWebhookView struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Format    string `json:"format" enums:"generic,slack,feishu"`
	// Host is the part of the URL that is shown.
	Host    string `json:"host"`
	Enabled bool   `json:"enabled"`
	// Signed: its messages are signed.
	Signed   bool  `json:"signed"`
	LastOKMs int64 `json:"last_ok_at_ms,omitempty"`
	// LastError is why the last message did not arrive, absent once one
	// arrived again.
	LastError     string `json:"last_error,omitempty"`
	LastErrorAtMs int64  `json:"last_error_at_ms,omitempty"`
	CreatedAtMs   int64  `json:"created_at_ms"`
	UpdatedAtMs   int64  `json:"updated_at_ms"`
	UpdatedBy     string `json:"updated_by,omitempty"`
	UpdatedByName string `json:"updated_by_name,omitempty"`
}

// AlertWebhooksPage is one page of webhooks.
type AlertWebhooksPage struct {
	Webhooks   []AlertWebhookView `json:"webhooks"`
	NextCursor string             `json:"next_cursor,omitempty"`
}

// AlertDeliveryView is what a webhook was told about an alert, or will
// be.
type AlertDeliveryView struct {
	// ID is absent while it waits to join a message.
	ID          string `json:"id,omitempty"`
	WebhookID   string `json:"webhook_id"`
	WebhookName string `json:"webhook_name"`
	Event       string `json:"event" enums:"opened,resolved"`
	State       string `json:"state" enums:"pending,sent,failed"`
	Attempts    int    `json:"attempts"`
	// NextAttemptAtMs is when a pending one is sent, at the earliest.
	NextAttemptAtMs int64  `json:"next_attempt_at_ms,omitempty"`
	Error           string `json:"error,omitempty"`
	FinishedAtMs    int64  `json:"finished_at_ms,omitempty"`
}

// ListAlertWebhooksRequest lists a project's webhooks, the oldest first.
type ListAlertWebhooksRequest struct {
	Project string
	ListPage
}

func (r *ListAlertWebhooksRequest) scope() Scope { return Scope{Project: r.Project} }

// AlertWebhookFields are what a user chooses of a webhook. In a change,
// absent fields stay.
type AlertWebhookFields struct {
	Name    *string `json:"name,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
	URL     *string `json:"url,omitempty"`
	// SigningKey signs the messages: the key of the HMAC in the generic
	// format, the bot's signing secret in Feishu's. "" removes it.
	SigningKey *string `json:"signing_key,omitempty"`
}

// CreateAlertWebhookRequest adds a webhook.
type CreateAlertWebhookRequest struct {
	Project string
	Format  string
	AlertWebhookFields
}

func (r *CreateAlertWebhookRequest) scope() Scope { return Scope{Project: r.Project} }

// UpdateAlertWebhookRequest changes a webhook.
type UpdateAlertWebhookRequest struct {
	Project string
	ID      string
	AlertWebhookFields
}

func (r *UpdateAlertWebhookRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertWebhook, ID: r.ID}}
}

// AlertWebhookRequest names a webhook of a project.
type AlertWebhookRequest struct {
	Project string
	ID      string
}

func (r *AlertWebhookRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertWebhook, ID: r.ID}}
}

// DeletedAlertWebhook is the answer to deleting a webhook.
type DeletedAlertWebhook struct {
	Deleted bool `json:"deleted"`
}

// AlertWebhookTest is how a test message went.
type AlertWebhookTest struct {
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

func (s *Service) registerAlertWebhooks() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryAdmin, Action: action, Target: TargetProject}
	}
	s.ListAlertWebhooks = define(s, Spec{Name: "list_alert_webhooks", Action: authz.AlertsManage}, s.listAlertWebhooks)
	s.CreateAlertWebhook = define(s, Spec{
		Name: "create_alert_webhook", Action: authz.AlertsManage, SideEffect: Additive, Audit: audit("alert_webhook.create"),
	}, s.createAlertWebhook)
	s.UpdateAlertWebhook = define(s, Spec{
		Name: "update_alert_webhook", Action: authz.AlertsManage, SideEffect: Destructive, Audit: audit("alert_webhook.update"),
	}, s.updateAlertWebhook)
	s.DeleteAlertWebhook = define(s, Spec{
		Name: "delete_alert_webhook", Action: authz.AlertsManage, SideEffect: Destructive, Audit: audit("alert_webhook.delete"),
	}, s.deleteAlertWebhook)
	s.TestAlertWebhook = define(s, Spec{
		Name: "test_alert_webhook", Action: authz.AlertsManage, SideEffect: Additive, Audit: audit("alert_webhook.test"),
	}, s.testAlertWebhook)
	s.RetryAlertDelivery = define(s, Spec{
		Name: "retry_alert_delivery", Action: authz.AlertsManage, SideEffect: Additive, Audit: audit("alert_delivery.retry"),
	}, s.retryAlertDelivery)
}

func unknownWebhook() error {
	return Errorf(KindInvalidArgument, "webhook_ids: the project has no such webhook")
}

func alertDeliveryView(d storage.AlertDelivery) AlertDeliveryView {
	v := AlertDeliveryView{
		ID: d.ID, WebhookID: d.WebhookID, WebhookName: d.WebhookName, Event: d.Event, State: d.State, Attempts: d.Attempts,
		Error: d.Error, FinishedAtMs: d.FinishedAt,
	}
	if d.State == storage.DeliveryPending {
		v.NextAttemptAtMs = d.NextAttemptAt
	}
	return v
}

func (s *Service) alertWebhookView(ctx context.Context, w *storage.AlertWebhook, names map[string]string) AlertWebhookView {
	return AlertWebhookView{
		ID: w.ID, ProjectID: w.ProjectID, Name: w.Name, Format: w.Format, Host: w.Host, Enabled: w.Enabled, Signed: w.Signed,
		LastOKMs: w.LastOKAt, LastError: w.LastError, LastErrorAtMs: w.LastErrorAt, CreatedAtMs: w.CreatedAt,
		UpdatedAtMs: w.UpdatedAt, UpdatedBy: w.UpdatedBy, UpdatedByName: s.username(ctx, w.UpdatedBy, names),
	}
}

func (s *Service) listAlertWebhooks(ctx context.Context, c *Call, req *ListAlertWebhooksRequest) (*AlertWebhooksPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	rows, next, err := s.db.Alerts().WebhooksPage(ctx, c.Resource.ProjectID, page)
	if err != nil {
		return nil, listError("list webhooks", err)
	}
	names := map[string]string{}
	out := &AlertWebhooksPage{Webhooks: make([]AlertWebhookView, len(rows)), NextCursor: next}
	for i, w := range rows {
		out.Webhooks[i] = s.alertWebhookView(ctx, w, names)
	}
	return out, nil
}

// applyWebhook checks and trims the fields and sets them on w.
func (s *Service) applyWebhook(ctx context.Context, f *AlertWebhookFields, w *storage.AlertWebhook) error {
	if s.webhooks == nil {
		return Errorf(KindUnavailable, "webhooks are not available on this server")
	}
	if f.Name != nil {
		w.Name = strings.TrimSpace(*f.Name)
	}
	if w.Name == "" || utf8.RuneCountInString(w.Name) > maxAlertWebhookName || strings.ContainsFunc(w.Name, unicode.IsControl) {
		return Errorf(KindInvalidArgument, "name must be 1 to %d characters on one line", maxAlertWebhookName)
	}
	if f.Enabled != nil {
		w.Enabled = *f.Enabled
	}
	if f.SigningKey != nil {
		*f.SigningKey = strings.TrimSpace(*f.SigningKey)
		if err := alerts.CheckWebhookKey(w.Format, *f.SigningKey); err != nil {
			return Errorf(KindInvalidArgument, "signing_key: %v", err)
		}
	}
	if f.URL != nil {
		*f.URL = strings.TrimSpace(*f.URL)
		host, err := s.webhooks.CheckURL(ctx, *f.URL)
		if err != nil {
			return Errorf(KindInvalidArgument, "%v", err)
		}
		w.Host = host
	}
	return nil
}

// auditWebhook records what of a webhook may be recorded.
func auditWebhook(c *Call, w *storage.AlertWebhook, f *AlertWebhookFields) {
	c.setTarget("alert_webhook", w.ID, w.Name)
	c.setMeta("format", w.Format)
	c.setMeta("host", w.Host)
	c.setMeta("enabled", w.Enabled)
	c.setMeta("url_changed", f.URL != nil)
	c.setMeta("signing_key_changed", f.SigningKey != nil)
}

func webhookStoreError(err error, msg string) error {
	switch {
	case errors.Is(err, storage.ErrTooManyAlertWebhooks):
		return Errorf(KindConflict, "the project has %d webhooks, which is the most it may have: delete one first", MaxAlertWebhooks)
	case errors.Is(err, cryptobox.ErrKEKMissing):
		return &Error{Kind: KindUnavailable, Msg: "webhooks are stored encrypted; set " + cryptobox.EnvVar, Err: err}
	}
	return &Error{Kind: KindInternal, Msg: msg, Err: err}
}

func (s *Service) createAlertWebhook(ctx context.Context, c *Call, req *CreateAlertWebhookRequest) (*AlertWebhookView, error) {
	if !slices.Contains(alerts.WebhookFormats, req.Format) {
		return nil, Errorf(KindInvalidArgument, "format %q is not one of %s", req.Format, strings.Join(alerts.WebhookFormats, ", "))
	}
	if req.URL == nil {
		return nil, Errorf(KindInvalidArgument, "url is required")
	}
	w := &storage.AlertWebhook{ProjectID: c.Resource.ProjectID, Format: req.Format, Enabled: true}
	if err := s.applyWebhook(ctx, &req.AlertWebhookFields, w); err != nil {
		return nil, err
	}
	secrets := storage.WebhookSecrets{URL: *req.URL}
	if req.SigningKey != nil {
		secrets.SigningKey = *req.SigningKey
	}
	if err := s.db.Alerts().CreateWebhook(ctx, w, secrets, MaxAlertWebhooks, c.Caller.UserID, s.now()); err != nil {
		return nil, webhookStoreError(err, "create webhook")
	}
	auditWebhook(c, w, &req.AlertWebhookFields)
	return s.changedAlertWebhook(ctx, c, w.ID)
}

// changedAlertWebhook announces a webhook that was stored and returns it.
func (s *Service) changedAlertWebhook(ctx context.Context, c *Call, id string) (*AlertWebhookView, error) {
	s.alertsChanged(c)
	w, err := s.db.Alerts().Webhook(ctx, id)
	if err != nil {
		return nil, lookupError(err, ObjectAlertWebhook, "read webhook")
	}
	v := s.alertWebhookView(ctx, w, map[string]string{})
	return &v, nil
}

func (s *Service) updateAlertWebhook(ctx context.Context, c *Call, req *UpdateAlertWebhookRequest) (*AlertWebhookView, error) {
	w := c.Object.(*storage.AlertWebhook)
	c.setTarget("alert_webhook", w.ID, w.Name)
	if req.AlertWebhookFields == (AlertWebhookFields{}) {
		return nil, Errorf(KindInvalidArgument, "nothing to change")
	}
	if err := s.applyWebhook(ctx, &req.AlertWebhookFields, w); err != nil {
		return nil, err
	}
	if err := s.db.Alerts().UpdateWebhook(ctx, w, req.URL, req.SigningKey, c.Caller.UserID, s.now()); err != nil {
		return nil, webhookStoreError(err, "update webhook")
	}
	auditWebhook(c, w, &req.AlertWebhookFields)
	return s.changedAlertWebhook(ctx, c, w.ID)
}

func (s *Service) deleteAlertWebhook(ctx context.Context, c *Call, _ *AlertWebhookRequest) (*DeletedAlertWebhook, error) {
	w := c.Object.(*storage.AlertWebhook)
	c.setTarget("alert_webhook", w.ID, w.Name)
	c.setMeta("host", w.Host)
	if err := s.db.Alerts().DeleteWebhook(ctx, w.ID); err != nil {
		return nil, lookupError(err, ObjectAlertWebhook, "delete webhook")
	}
	s.alertsChanged(c)
	return &DeletedAlertWebhook{Deleted: true}, nil
}

func (s *Service) testAlertWebhook(ctx context.Context, c *Call, _ *AlertWebhookRequest) (*AlertWebhookTest, error) {
	w := c.Object.(*storage.AlertWebhook)
	c.setTarget("alert_webhook", w.ID, w.Name)
	c.setMeta("host", w.Host)
	if s.webhooks == nil {
		return nil, Errorf(KindUnavailable, "webhooks are not available on this server")
	}
	err := s.webhooks.Test(ctx, w)
	var failed *notify.WebhookError
	if err != nil && !errors.As(err, &failed) {
		return nil, &Error{Kind: KindInternal, Msg: "test webhook", Err: err}
	}
	s.alertsChanged(c)
	if failed != nil {
		c.setMeta("error", failed.Reason)
		return &AlertWebhookTest{Error: failed.Reason}, nil
	}
	return &AlertWebhookTest{OK: true}, nil
}

func (s *Service) retryAlertDelivery(ctx context.Context, c *Call, req *RetryAlertDeliveryRequest) (*RetriedAlertDelivery, error) {
	d := c.Object.(*storage.AlertDelivery)
	c.setTarget("alert_webhook", d.WebhookID, d.WebhookName)
	c.setMeta("delivery_id", req.ID)
	err := s.db.Alerts().RetryDelivery(ctx, req.ID, s.now())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(KindConflict, "only a failed message can be sent again, and only while its webhook is on")
	}
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "retry delivery", Err: err}
	}
	s.alertsChanged(c)
	return &RetriedAlertDelivery{Pending: true}, nil
}
