package alerts

import (
	"context"
	"errors"
	"log/slog"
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
	// OldBot are the settings of the removed Feishu bot that this server
	// still has.
	OldBot []string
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
	// WebURL is the address of the web UI, for links.
	WebURL func() string
	// factsWithin is the constant but in tests.
	factsWithin time.Duration
	logger      *slog.Logger
	now         func() time.Time
}

// NewChannels builds the sender. webURL is the address of the web UI,
// for links; where that may change, set WebURL.
func NewChannels(db *storage.DB, client *notify.WebhookClient, webURL string, logger *slog.Logger) *Channels {
	if logger == nil {
		logger = slog.Default()
	}
	webURL = strings.TrimRight(webURL, "/")
	return &Channels{
		db: db, client: client, MailsPerHour: DefaultMailsPerHour, AlertDays: func() int { return 0 }, DefaultZone: func() string { return "" }, WebURL: func() string { return webURL },
		logger: logger.With(slog.String("component", "alert-channels")), now: time.Now, factsWithin: factsWithin,
	}
}

func (w *Channels) clientFor(kind string) *notify.WebhookClient {
	return w.client.Through(w.Proxies.For(kind), kind)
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

// goodbyesAtOnce is how many last messages go out with the others. More wait for
// the next time, as their addresses may be ones that never answer.
const goodbyesAtOnce = 4

// Send sends at most one message to every channel that has something due.
func (w *Channels) Send(ctx context.Context) error {
	if err := w.addSummaries(ctx); err != nil {
		return err
	}
	due, err := w.db.Alerts().DueChannels(ctx, w.now())
	if err != nil {
		return err
	}
	goodbyes, err := w.db.Alerts().DueGoodbyes(ctx, w.now())
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, sendAtOnce)
	send := func(what, name string, one func() error) {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := one(); err != nil && ctx.Err() == nil {
				w.logger.Warn(what+" not sent", slog.String(strings.ReplaceAll(what, " ", "_"), name), slog.String("error", err.Error()))
			}
		})
	}
	for _, id := range due {
		send("channel", id, func() error { return w.sendNext(ctx, id) })
	}
	for _, g := range goodbyes[:min(len(goodbyes), goodbyesAtOnce)] {
		send("last message of the channel", g.Name, func() error { return w.sayGoodbye(ctx, g) })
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
		return w.holdMails(ctx, ch, limit)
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
	for _, id := range append((message{listed: listed}).projectIDs(), ch.ProjectID) {
		w.changed(id)
	}
	return nil
}

func (w *Channels) changed(projectID string) {
	if w.OnChange != nil && projectID != "" {
		w.OnChange(projectID)
	}
}

// Test sends a message that says what ch receives, and stores how it went. The
// error says why it did not arrive.
func (w *Channels) Test(ctx context.Context, ch *storage.AlertChannel, by Tester) error {
	rules, err := w.db.Alerts().ChannelRules(ctx, ch.ID)
	if err != nil {
		return err
	}
	if mails := w.mails(ch); mails != nil {
		err := w.db.Alerts().ReserveTestMails(ctx, *mails, w.now())
		if limit, ok := errors.AsType[*storage.MailLimitError](err); ok {
			return &notify.SendError{Reason: w.mailLimitReached(limit)}
		}
		if err != nil {
			return err
		}
	}
	sent := w.post(ctx, ch, message{test: &channelTest{by, ch, rules}})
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
	settings, err := w.db.Alerts().ChannelSettings(ctx, ch.ID)
	return w.postTo(ctx, ch, settings, err, m)
}

// postTo is post with the settings of ch, or why they cannot be read.
func (w *Channels) postTo(ctx context.Context, ch *storage.AlertChannel, settings storage.ChannelSettings, err error, m message) error {
	kind, ok := channelKinds[ch.Kind]
	if !ok {
		return &notify.SendError{Reason: "this server cannot send to channels of the kind " + ch.Kind}
	}
	if err != nil {
		w.logger.Warn("channel unreadable", slog.String("channel_id", ch.ID), slog.String("error", err.Error()))
		return &notify.SendError{Reason: "the stored settings cannot be read with this server's key" + string(AdviceSettings)}
	}
	if err := w.place(ctx, ch, &m); err != nil {
		return &notify.SendError{Reason: "the project could not be read", Retry: true}
	}
	m.now, m.channel, m.language, m.zone = w.now(), ch.Name, ch.Language, zoneOf(ch)
	m.forPrograms = ch.Kind == ChannelJSON
	m.aboutAccount(settings)
	if len(m.hosts) > 0 && ch.Kind != ChannelJSON {
		w.aboutHosts(ctx, ch, settings, &m)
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
