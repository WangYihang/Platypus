package alerts

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	sendInterval = 5 * time.Second
	// sendAtOnce is how many channels are sent to at the same time.
	sendAtOnce = 8
	// maxListed is how many lines a text has, and how many alerts, and
	// hosts, a JSON message. Both give the number of all of them.
	maxListed = 50
	// maxRead is how many alerts, and hosts, are read to put the same into
	// one line.
	maxRead = 5_000
)

// Channels sends alerts to the channels of their rules. Run is for the
// leader replica; two at once do no harm (AlertsRepo.ClaimDelivery).
type Channels struct {
	// OnChange, when set, is told of a project after a message of it was
	// sent or failed. Set it before Run.
	OnChange func(projectID string)
	// Proxies are the proxies to send through. Set it before Run.
	Proxies notify.Proxies
	// ServerBot is the URL of the server-wide bot, which is told of the
	// hosts of all projects, "" without one.
	ServerBot string
	// TelegramAPI is a Bot API server the operator chose instead of
	// DefaultTelegramAPI, "" for none.
	TelegramAPI string
	// SMTP is the mail server, nil without one: then there is no email.
	SMTP *notify.SMTP
	// MailsPerHour is how many mails a project may send.
	MailsPerHour int
	// DefaultZone is the time zone of a new channel that names none, or "".
	DefaultZone func() string
	// AlertDays is how many days alerts that are over are kept, 0 for ever.
	AlertDays func() int

	db     *storage.DB
	client *notify.WebhookClient
	report sync.Mutex // one PDF at a time, for the memory
	known  factsCache
	// factsWithin is the constant but in tests.
	factsWithin time.Duration
	webURL      string
	logger      *slog.Logger
	now         func() time.Time
}

// NewChannels builds the sender. webURL is the address of the web UI,
// for links.
func NewChannels(db *storage.DB, client *notify.WebhookClient, webURL string, logger *slog.Logger) *Channels {
	if logger == nil {
		logger = slog.Default()
	}
	return &Channels{
		db: db, client: client, MailsPerHour: DefaultMailsPerHour, AlertDays: func() int { return 0 }, DefaultZone: func() string { return "" }, webURL: strings.TrimRight(webURL, "/"),
		logger: logger.With(slog.String("component", "alert-channels")), now: time.Now, factsWithin: factsWithin,
	}
}

func (w *Channels) clientFor(kind string) *notify.WebhookClient {
	return w.client.Through(w.Proxies.For(kind), kind)
}

// IsServerBot reports whether ch, with the settings in changed, sends to
// where the server-wide bot does.
func (w *Channels) IsServerBot(ctx context.Context, ch *storage.AlertChannel, changed storage.ChannelSettings) (bool, error) {
	if w.ServerBot == "" {
		return false, nil
	}
	to := changed[settingURL]
	if to == "" && ch.ID != "" {
		stored, err := w.db.Alerts().ChannelSettings(ctx, ch.ID)
		if err != nil && !errors.Is(err, storage.ErrChannelSettings) {
			return false, err
		}
		to = stored[settingURL]
	}
	a, errA := url.Parse(strings.TrimSpace(w.ServerBot))
	b, errB := url.Parse(to)
	return errA == nil && errB == nil && strings.EqualFold(a.Host, b.Host) && strings.Trim(a.Path, "/") == strings.Trim(b.Path, "/"), nil
}

// Run sends until ctx is cancelled.
func (w *Channels) Run(ctx context.Context) {
	ticker := time.NewTicker(sendInterval)
	defer ticker.Stop()
	for {
		if err := w.Send(ctx); err != nil && ctx.Err() == nil {
			w.logger.Warn("channels not sent", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Send sends at most one message to every channel that has something due.
func (w *Channels) Send(ctx context.Context) error {
	if err := w.addSummaries(ctx); err != nil {
		return err
	}
	due, err := w.db.Alerts().DueChannels(ctx, w.now())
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
				w.logger.Warn("channel not sent", slog.String("channel_id", id), slog.String("error", err.Error()))
			}
		})
	}
	wg.Wait()
	return nil
}

func (w *Channels) sendNext(ctx context.Context, channelID string) error {
	repo := w.db.Alerts()
	ch, err := repo.Channel(ctx, channelID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	delivery, err := repo.ClaimDelivery(ctx, channelID, channelKinds[ch.Kind].spacing, w.mails(ch), w.now())
	if limit, ok := errors.AsType[*storage.MailLimitError](err); ok {
		defer w.changed(ch.ProjectID)
		return w.holdMails(ctx, ch, limit.Until)
	}
	if err != nil || delivery == "" {
		return err
	}
	listed, total, err := repo.DeliveryAlerts(ctx, delivery, maxRead)
	if err != nil {
		return err
	}
	hosts, hostsAll, err := repo.DeliveryHosts(ctx, delivery, maxRead)
	if err != nil {
		return err
	}
	events, err := repo.DeliveryEvents(ctx, delivery)
	if err != nil {
		return err
	}
	summary, err := repo.DeliverySummary(ctx, delivery)
	if err != nil {
		return err
	}
	err = w.post(ctx, ch, message{delivery: delivery, summary: summary, listed: listed, total: total, hosts: hosts, hostsAll: hostsAll, events: events})
	if ctx.Err() != nil {
		return nil // the server stops: the next leader tries again
	}
	res := storage.DeliveryResult{}
	if err != nil {
		res.Error = err.Error()
		if failed, ok := errors.AsType[*notify.SendError](err); ok {
			res.Retry, res.Wait = failed.Retry, failed.Wait
		}
	}
	if err := repo.FinishAttempt(ctx, channelID, delivery, res, w.now()); err != nil {
		return err
	}
	if ch.ProjectID == "" {
		for _, id := range (message{listed: listed}).projectIDs() {
			w.changed(id)
		}
	}
	w.changed(ch.ProjectID)
	return nil
}

func (w *Channels) changed(projectID string) {
	if w.OnChange != nil && projectID != "" {
		w.OnChange(projectID)
	}
}

// Test sends a message without alerts and stores how it went. The error
// says why it did not arrive.
func (w *Channels) Test(ctx context.Context, ch *storage.AlertChannel) error {
	if mails := w.mails(ch); mails != nil {
		err := w.db.Alerts().ReserveMails(ctx, *mails, w.now())
		if limit, ok := errors.AsType[*storage.MailLimitError](err); ok {
			return &notify.SendError{Reason: w.mailLimitReached(limit.Until)}
		}
		if err != nil {
			return err
		}
	}
	sent := w.post(ctx, ch, message{test: true})
	reason := ""
	if sent != nil {
		reason = sent.Error()
	}
	if err := w.db.Alerts().NoteChannelResult(ctx, ch.ID, reason, w.now()); err != nil {
		return err
	}
	return sent
}

// post sends m. Its error may be shown: it holds neither the settings nor
// what the receiver said.
func (w *Channels) post(ctx context.Context, ch *storage.AlertChannel, m message) error {
	kind, ok := channelKinds[ch.Kind]
	if !ok {
		return &notify.SendError{Reason: "this server cannot send to channels of the kind " + ch.Kind}
	}
	settings, err := w.db.Alerts().ChannelSettings(ctx, ch.ID)
	if err != nil {
		w.logger.Warn("channel unreadable", slog.String("channel_id", ch.ID), slog.String("error", err.Error()))
		return &notify.SendError{Reason: "the stored settings cannot be read with this server's key; enter them again"}
	}
	if err := w.place(ctx, ch, &m); err != nil {
		return &notify.SendError{Reason: "the project could not be read", Retry: true}
	}
	m.now, m.channel, m.language, m.zone = w.now(), ch.Name, ch.Language, zoneOf(ch)
	if len(m.hosts) > 0 && ch.Kind != ChannelJSON {
		w.aboutHosts(ctx, settings, &m)
	}
	return kind.send(ctx, w, settings, m)
}

// zoneOf is the time zone of ch, UTC when this server does not know it.
func zoneOf(ch *storage.AlertChannel) *time.Location {
	zone, err := time.LoadLocation(ch.TimeZone)
	if err != nil {
		return time.UTC
	}
	return zone
}
