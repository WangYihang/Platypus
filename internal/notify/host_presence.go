package notify

import (
	"context"
	"sort"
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
)

// HostPresenceMonitor watches approved hosts' last_seen_at and emits
// one notification per online/offline transition. The first poll only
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
}

// NewHostPresenceMonitor builds the monitor for notifier using cfg's
// Web UI base URL and optional message templates.
func NewHostPresenceMonitor(db *storage.DB, notifier Notifier, cfg HostPresenceConfig) (*HostPresenceMonitor, error) {
	templates, err := parsePresenceTemplates(cfg.TitleTemplate, cfg.BodyTemplate)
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

	type transition struct {
		host   storage.HostPresence
		online bool
	}
	if err := m.holdMuted(ctx, now, next); err != nil {
		return err
	}
	var transitions []transition
	for id, h := range cur {
		was := m.online[id]
		is := next[id]
		if was != is {
			transitions = append(transitions, transition{host: h, online: is})
		}
	}
	sort.Slice(transitions, func(i, j int) bool {
		if transitions[i].host.ProjectSlug != transitions[j].host.ProjectSlug {
			return transitions[i].host.ProjectSlug < transitions[j].host.ProjectSlug
		}
		return transitions[i].host.ID < transitions[j].host.ID
	})
	for _, tr := range transitions {
		n, err := m.templates.render(tr.host, tr.online, now, m.webURL)
		if err != nil {
			log.L.Warn("host_presence_render_failed",
				"host_id", tr.host.ID,
				"project_id", tr.host.ProjectID,
				"error", err.Error(),
			)
			continue
		}
		if err := m.notifier.Notify(ctx, n); err != nil {
			log.L.Warn("host_presence_notification_failed",
				"event", n.Event,
				"host_id", tr.host.ID,
				"project_id", tr.host.ProjectID,
				"error", err.Error(),
			)
		}
	}
	m.online = next
	return nil
}

func hostSeenOnline(lastSeen, now time.Time, window time.Duration) bool {
	return now.Sub(lastSeen) < window
}
