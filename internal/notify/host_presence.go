package notify

import (
	"context"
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
)

// HostPresenceMonitor watches approved hosts' last_seen_at and emits
// one notification per online/offline transition, or one for many hosts of
// a project. The first poll only
// establishes a baseline so restarting the server doesn't replay the
// fleet's current state.
type HostPresenceMonitor struct {
	db        *storage.DB
	notifier  Notifier
	webURL    string
	templates *presenceTemplates
	interval  time.Duration
	window    time.Duration
	now       func() time.Time
	online    map[string]bool
	toldAt    time.Time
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

// Run polls until ctx ends.
func (m *HostPresenceMonitor) Run(ctx context.Context) {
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

// holdMuted keeps muted hosts in the state that was told last, so that they
// are compared with it after the mute.
func (m *HostPresenceMonitor) holdMuted(ctx context.Context, now time.Time, next map[string]bool) error {
	muted, err := m.db.Alerts().MutedHosts(ctx, now)
	for id := range muted {
		if _, ok := next[id]; ok {
			next[id] = m.online[id]
		}
	}
	return err
}

func (m *HostPresenceMonitor) poll(ctx context.Context) error {
	hosts, err := m.db.Hosts().ListApprovedPresence(ctx)
	if err != nil {
		return err
	}
	now := m.now().UTC()
	cur := make(map[string]storage.HostPresence, len(hosts))
	next := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		cur[h.ID] = h
		next[h.ID] = hostSeenOnline(h.LastSeenAt, now, m.window)
	}
	if m.online == nil {
		m.online = next
		return nil
	}

	if err := m.holdMuted(ctx, now, next); err != nil {
		return err
	}
	var changed []transition
	for id, h := range cur {
		if m.online[id] != next[id] {
			changed = append(changed, transition{host: h, online: next[id]})
		}
	}
	if len(changed) > 0 {
		if now.Sub(m.toldAt) < presenceSpacing {
			return nil // they are found again with the next poll
		}
		m.toldAt = now
		m.tell(ctx, changed, now)
	}
	m.online = next
	return nil
}

func hostSeenOnline(lastSeen, now time.Time, window time.Duration) bool {
	return now.Sub(lastSeen) < window
}
