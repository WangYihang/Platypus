package alerts

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	sendInterval = 5 * time.Second
	// sendAtOnce is how many webhooks are sent to at the same time.
	sendAtOnce = 8
	// maxListed is how many alerts a message lists. It gives the number of
	// all of them.
	maxListed = 50
)

// WebhookFormats lists the formats of webhook messages.
var WebhookFormats = []string{storage.WebhookGeneric, storage.WebhookSlack, storage.WebhookFeishu}

// Headers of a message in the generic format. The signature is
// "sha256=" and the hex HMAC-SHA256, keyed by the signing key, of the
// timestamp (Unix seconds), a dot and the body.
const (
	HeaderDelivery  = "X-Platypus-Delivery"
	HeaderTimestamp = "X-Platypus-Timestamp"
	HeaderSignature = "X-Platypus-Signature"
)

// Webhooks sends alerts to the webhooks of their rules. Run is for the
// leader replica; two at once do no harm (AlertsRepo.ClaimDelivery).
type Webhooks struct {
	// OnChange, when set, is told of a project after a message of it was
	// sent or failed. Set it before Run.
	OnChange func(projectID string)

	db     *storage.DB
	client *notify.WebhookClient
	webURL string
	logger *slog.Logger
	now    func() time.Time
}

// NewWebhooks builds the sender. webURL is the address of the web UI,
// for links.
func NewWebhooks(db *storage.DB, client *notify.WebhookClient, webURL string, logger *slog.Logger) *Webhooks {
	if logger == nil {
		logger = slog.Default()
	}
	return &Webhooks{
		db: db, client: client, webURL: strings.TrimRight(webURL, "/"),
		logger: logger.With(slog.String("component", "alert-webhooks")), now: time.Now,
	}
}

// CheckURL is notify.WebhookClient.CheckURL.
func (w *Webhooks) CheckURL(ctx context.Context, url string) (host string, err error) {
	return w.client.CheckURL(ctx, url)
}

// Run sends until ctx is cancelled.
func (w *Webhooks) Run(ctx context.Context) {
	ticker := time.NewTicker(sendInterval)
	defer ticker.Stop()
	for {
		if err := w.Send(ctx); err != nil && ctx.Err() == nil {
			w.logger.Warn("webhooks not sent", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Send sends at most one message to every webhook that has something due.
func (w *Webhooks) Send(ctx context.Context) error {
	due, err := w.db.Alerts().DueWebhooks(ctx, w.now())
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, sendAtOnce)
	for _, id := range due {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := w.sendNext(ctx, id); err != nil && ctx.Err() == nil {
				w.logger.Warn("webhook not sent", slog.String("webhook_id", id), slog.String("error", err.Error()))
			}
		})
	}
	wg.Wait()
	return nil
}

func (w *Webhooks) sendNext(ctx context.Context, webhookID string) error {
	repo := w.db.Alerts()
	hook, err := repo.Webhook(ctx, webhookID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	delivery, err := repo.ClaimDelivery(ctx, webhookID, w.now())
	if err != nil || delivery == "" {
		return err
	}
	listed, total, err := repo.DeliveryAlerts(ctx, delivery, maxListed)
	if err != nil {
		return err
	}
	status, err := w.post(ctx, hook, message{delivery: delivery, listed: listed, total: total})
	if ctx.Err() != nil {
		return nil // the server stops: the next leader tries again
	}
	res := storage.DeliveryResult{StatusCode: status}
	if err != nil {
		res.Error = err.Error()
		var failed *notify.WebhookError
		if errors.As(err, &failed) {
			res.StatusCode, res.Retry = failed.Status, failed.Retry
		}
	}
	if err := repo.FinishAttempt(ctx, webhookID, delivery, res, w.now()); err != nil {
		return err
	}
	if w.OnChange != nil {
		w.OnChange(hook.ProjectID)
	}
	return nil
}

// Test sends a message without alerts and stores how it went. The error
// says why it did not arrive.
func (w *Webhooks) Test(ctx context.Context, hook *storage.AlertWebhook) error {
	_, sent := w.post(ctx, hook, message{test: true})
	reason := ""
	if sent != nil {
		reason = sent.Error()
	}
	if err := w.db.Alerts().NoteWebhookResult(ctx, hook.ID, reason, w.now()); err != nil {
		return err
	}
	return sent
}

// post sends m. Its error may be shown: it holds neither the URL nor what
// the receiver said.
func (w *Webhooks) post(ctx context.Context, hook *storage.AlertWebhook, m message) (status int, err error) {
	secrets, err := w.db.Alerts().WebhookSecrets(ctx, hook.ID)
	if err != nil {
		w.logger.Warn("webhook unreadable", slog.String("webhook_id", hook.ID), slog.String("error", err.Error()))
		return 0, &notify.WebhookError{Reason: "the stored URL cannot be read with this server's key; enter it again"}
	}
	m.project, err = w.db.Projects().GetByID(ctx, hook.ProjectID)
	if err != nil {
		return 0, &notify.WebhookError{Reason: "the project could not be read", Retry: true}
	}
	m.web = w.webURL + "/projects/" + url.PathEscape(m.project.Slug) + "/alerts"
	m.now = w.now()
	header := http.Header{}
	var body []byte
	switch hook.Format {
	case storage.WebhookSlack:
		body, err = json.Marshal(map[string]string{"text": m.slack(hook.Host)})
	case storage.WebhookFeishu:
		body, err = notify.FeishuMessage(m.feishu(), secrets.SigningKey, m.now)
	default:
		body, err = json.Marshal(m.generic())
		if m.delivery != "" {
			header.Set(HeaderDelivery, m.delivery)
		}
		sign(header, secrets.SigningKey, m.now, body)
	}
	if err != nil {
		return 0, &notify.WebhookError{Reason: "the message could not be written"}
	}
	answer, err := w.client.Post(ctx, secrets.URL, header, body)
	if err != nil {
		return 0, err
	}
	if hook.Format == storage.WebhookFeishu {
		return http.StatusOK, feishuError(answer)
	}
	return http.StatusOK, nil
}

func sign(header http.Header, key string, now time.Time, body []byte) {
	ts := strconv.FormatInt(now.Unix(), 10)
	header.Set(HeaderTimestamp, ts)
	if key == "" {
		return
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	header.Set(HeaderSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
}

// feishuError reads the answer of a Feishu bot, which refuses a message
// with HTTP 200 and a code.
func feishuError(answer []byte) error {
	code, _, err := notify.FeishuResult(answer)
	if err != nil {
		return &notify.WebhookError{Reason: "the answer is not that of a Feishu bot", Status: http.StatusOK}
	}
	switch code {
	case 0:
		return nil
	case 11232: // too many messages
		return &notify.WebhookError{Reason: "Feishu's limit of messages is reached", Status: http.StatusOK, Retry: true}
	case 19021:
		return &notify.WebhookError{Reason: "Feishu refused the signature: check the signing key", Status: http.StatusOK}
	}
	return &notify.WebhookError{Reason: fmt.Sprintf("Feishu refused the message with code %d", code), Status: http.StatusOK}
}

// message is what one request tells.
type message struct {
	delivery string // "" for a test
	test     bool
	project  *storage.Project
	web      string // the alerts of the project in the web UI
	listed   []storage.NoticedAlert
	total    map[string]int
	now      time.Time
}

func (m message) count() int {
	n := 0
	for _, c := range m.total {
		n += c
	}
	return n
}

// title counts every alert of the message, listed or not.
func (m message) title() string {
	if m.test {
		return "Test message for " + m.project.Name
	}
	var parts []string
	if n := m.total[storage.AlertEventOpened]; n == 1 {
		parts = append(parts, "1 new alert")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d new alerts", n))
	}
	if n := m.total[storage.AlertEventResolved]; n == 1 {
		parts = append(parts, "1 alert is over")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d alerts are over", n))
	}
	if len(parts) == 0 {
		return "Alerts in " + m.project.Name + " that have been deleted since"
	}
	return strings.Join(parts, ", ") + " in " + m.project.Name
}

// Limits of the text in chat formats, in bytes: a Feishu request may have
// 20 KB, a Slack text is best kept short, and Discord, which takes the
// Slack format too, refuses more than 2,000 characters.
const (
	slackText   = 12_000
	discordText = 1_800
	feishuText  = 14_000
)

// text lists the alerts as lines, as many as limit has room for, and says
// how many it leaves out. clean makes a line safe for the format.
func (m message) text(limit int, clean func(string) string) string {
	if m.test {
		return "Alerts of the rules that use this webhook arrive here."
	}
	var b strings.Builder
	listed := 0
	for _, a := range m.listed {
		line := clean(alertLine(a, m.count() <= 5))
		if b.Len()+len(line) > limit {
			break
		}
		b.WriteString(line + "\n")
		listed++
	}
	if rest := m.count() - listed; rest > 0 {
		fmt.Fprintf(&b, "and %d more, %d in all\n", rest, m.count())
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func alertLine(a storage.NoticedAlert, detail bool) string {
	label := a.Severity
	if a.Event == storage.AlertEventResolved {
		label = "over"
	}
	line := fmt.Sprintf("[%s] %s: %s", label, a.Hostname, a.Title)
	switch {
	case a.Event == storage.AlertEventResolved && a.ResolvedReason != "":
		line += ". " + a.ResolvedReason
	case detail && a.Detail != "":
		line += ". " + a.Detail
	}
	return line
}

// slackClean keeps names that come from hosts from being read as markup
// or, by receivers that look like Slack, as a mention of everyone.
var slackClean = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "@", "@\u200b").Replace

func (m message) slack(host string) string {
	limit := slackText
	if host == "discord.com" || host == "discordapp.com" {
		limit = discordText
	}
	return slackClean(m.title()) + "\n" + m.text(limit, slackClean) + "\n" + m.web + "/list"
}

func (m message) feishu() notify.Notification {
	return notify.Notification{
		Title: m.title(), Body: m.text(feishuText, func(s string) string { return s }), Plain: true,
		URL: m.web + "/list", LinkText: "Open alerts",
	}
}

// webhookAlert is an alert in the generic format. Times are RFC 3339.
type webhookAlert struct {
	ID       string `json:"id"`
	Event    string `json:"event"`
	Rule     string `json:"rule"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	Host     struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"host"`
	Count          int64      `json:"count"`
	OpenedAt       time.Time  `json:"opened_at"`
	LastSeenAt     time.Time  `json:"last_seen_at"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
	ResolvedReason string     `json:"resolved_reason,omitempty"`
	URL            string     `json:"url"`
}

type webhookBody struct {
	Event      string    `json:"event"`
	DeliveryID string    `json:"delivery_id,omitempty"`
	SentAt     time.Time `json:"sent_at"`
	Text       string    `json:"text"`
	Project    struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"project"`
	URL string `json:"url"`
	// Total counts the alerts of the message, of which Alerts has the
	// first ones.
	Total    int            `json:"total"`
	Opened   int            `json:"opened"`
	Resolved int            `json:"resolved"`
	Alerts   []webhookAlert `json:"alerts"`
}

func (m message) generic() webhookBody {
	b := webhookBody{
		Event: "alerts", DeliveryID: m.delivery, SentAt: m.now.UTC().Truncate(time.Second), Text: m.title(), URL: m.web + "/list",
		Total: m.count(), Opened: m.total[storage.AlertEventOpened], Resolved: m.total[storage.AlertEventResolved],
		Alerts: make([]webhookAlert, len(m.listed)),
	}
	if m.test {
		b.Event = "test"
	}
	b.Project.ID, b.Project.Name = m.project.ID, m.project.Name
	for i, a := range m.listed {
		v := &b.Alerts[i]
		*v = webhookAlert{
			ID: a.ID, Event: a.Event, Rule: a.RuleName, Kind: a.Kind, Severity: a.Severity, Title: a.Title, Detail: a.Detail,
			Count: a.Count, OpenedAt: time.UnixMilli(a.OpenedAt).UTC(), LastSeenAt: time.UnixMilli(a.LastSeenAt).UTC(),
			URL: m.web + "/list?host_id=" + url.QueryEscape(a.HostID),
		}
		v.Host.ID, v.Host.Name = a.HostID, a.Hostname
		if a.State == storage.AlertResolved {
			at := time.UnixMilli(a.FinishedAt).UTC()
			v.ResolvedAt, v.ResolvedReason = &at, a.ResolvedReason
		}
	}
	return b
}

// CheckWebhookKey says what is wrong with a signing key for the format.
func CheckWebhookKey(format, key string) error {
	switch {
	case key == "":
		return nil
	case format == storage.WebhookSlack:
		return errors.New("messages in the Slack format are not signed")
	case utf8.RuneCountInString(key) > 256:
		return errors.New("the signing key is longer than 256 characters")
	}
	return nil
}
