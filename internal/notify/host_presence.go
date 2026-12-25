package notify

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// EventHostOnline / EventHostOffline are the stable event names
	// carried in Notification.Event.
	EventHostOnline  = "host.online"
	EventHostOffline = "host.offline"

	defaultHostPresenceInterval = 5 * time.Second
	// Matches internal/api.hostOnlineWindow and the frontend's
	// 60-second online lookback over last_seen_at.
	defaultHostOnlineWindow = 60 * time.Second
	// presenceSpacing is the least time between two rounds of messages, so
	// that hosts that go one after the other are told of together.
	presenceSpacing = 30 * time.Second
	// Settle is how long a new leader waits before it calls a host
	// offline. After an outage of the server every host looks offline
	// until its agent has reconnected, which it tries once a minute.
	Settle = 5 * time.Minute
)

// HostPresenceMonitor watches approved hosts' last_seen_at and emits
// one notification per online/offline transition, or one for many hosts of
// a project. What it told last is stored, so that a restart or another
// leader repeats nothing and forgets nothing.
type HostPresenceMonitor struct {
	db        *storage.DB
	notifier  Notifier
	webURL    string
	templates *presenceTemplates
	interval  time.Duration
	window    time.Duration
	now       func() time.Time
	toldAt    time.Time
	// offlineFrom is when hosts may first be called offline.
	offlineFrom time.Time
	started     bool
}

// NewHostPresenceMonitor builds the monitor for notifier using cfg's
// Web UI base URL and optional message templates.
func NewHostPresenceMonitor(db *storage.DB, notifier Notifier, cfg HostPresenceConfig) (*HostPresenceMonitor, error) {
	templates, err := parsePresenceTemplates(cfg.Language, cfg.TitleTemplate, cfg.BodyTemplate)
	if err != nil {
		return nil, err
	}
	return &HostPresenceMonitor{
		db:        db,
		notifier:  notifier,
		webURL:    strings.TrimRight(strings.TrimSpace(cfg.WebURL), "/"),
		templates: templates,
		interval:  defaultHostPresenceInterval,
		window:    defaultHostOnlineWindow,
		now:       time.Now,
	}, nil
}

// begin is called whenever this server becomes the leader.
func (m *HostPresenceMonitor) begin() { m.offlineFrom = m.now().Add(Settle) }

// Run polls until ctx ends.
func (m *HostPresenceMonitor) Run(ctx context.Context) {
	m.begin()
	if err := m.poll(ctx); err != nil && ctx.Err() == nil {
		log.L.Warn("host_presence_monitor_poll_failed", "error", err.Error())
	}
	t := time.NewTicker(m.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := m.poll(ctx); err != nil && ctx.Err() == nil {
				log.L.Warn("host_presence_monitor_poll_failed", "error", err.Error())
			}
		}
	}
}

// told is what was told last. A bot that never ran begins with the hosts as
// they are.
func (m *HostPresenceMonitor) told(ctx context.Context, now time.Time) (map[string]bool, error) {
	told, err := m.db.Alerts().BotPresence(ctx)
	if err != nil || len(told) > 0 || m.started {
		return told, err
	}
	if err := m.db.Alerts().StartBotPresence(ctx, now.Add(-m.window)); err != nil {
		return nil, err
	}
	return m.db.Alerts().BotPresence(ctx)
}

func (m *HostPresenceMonitor) poll(ctx context.Context) error {
	now := m.now().UTC()
	told, err := m.told(ctx, now)
	if err != nil {
		return err
	}
	m.started = true
	hosts, err := m.db.Hosts().ListApprovedPresence(ctx)
	if err != nil {
		return err
	}
	// What happens in a mute is compared with what was told before, after it.
	muted, err := m.db.Alerts().MutedHosts(ctx, now)
	if err != nil {
		return err
	}
	var changed []transition
	next := map[string]bool{}
	for _, h := range hosts {
		was := told[h.ID]
		delete(told, h.ID)
		online := hostSeenOnline(h.LastSeenAt, now, m.window)
		if online == was || muted[h.ID] || !online && now.Before(m.offlineFrom) {
			continue
		}
		changed = append(changed, transition{host: h, online: online})
		next[h.ID] = online
	}
	gone := slices.Collect(maps.Keys(told)) // archived, or not approved any more
	if len(changed) > 0 && now.Sub(m.toldAt) < presenceSpacing || len(changed)+len(gone) == 0 {
		return nil // what waits is found again with the next poll
	}
	// First, so that a database that cannot be written does not repeat messages.
	if err := m.db.Alerts().NoteBotPresence(ctx, next, gone); err != nil {
		return err
	}
	if len(changed) > 0 {
		m.toldAt = now
		m.tell(ctx, changed, now)
	}
	return nil
}

func hostSeenOnline(lastSeen, now time.Time, window time.Duration) bool {
	return now.Sub(lastSeen) < window
}
