package notify

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

const (
	// presenceTogether is from how many hosts of a project on there is one
	// message for all of them, and presenceNamed how many it names.
	presenceTogether = 3
	presenceNamed    = 3
)

// transition is a host that went online or offline.
type transition struct {
	host   storage.HostPresence
	online bool
}

// tell sends what changed, project by project and what is offline first.
func (m *HostPresenceMonitor) tell(ctx context.Context, changed []transition, now time.Time) {
	order := func(a, b transition) int {
		return cmp.Or(cmp.Compare(a.host.ProjectSlug, b.host.ProjectSlug), cmp.Compare(a.host.ProjectID, b.host.ProjectID), compareOnline(a, b))
	}
	slices.SortFunc(changed, func(a, b transition) int {
		return cmp.Or(order(a, b), cmp.Compare(hostPresenceName(a.host), hostPresenceName(b.host)), cmp.Compare(a.host.ID, b.host.ID))
	})
	for len(changed) > 0 {
		n := 1
		for n < len(changed) && order(changed[0], changed[n]) == 0 {
			n++
		}
		same := changed[:n]
		changed = changed[n:]
		// Templates are for one host.
		if n >= presenceTogether && !m.templates.own {
			m.send(ctx, presenceSummary(m.templates.language, same, now, m.webURL), same[0].host)
			continue
		}
		for _, tr := range same {
			note, err := m.templates.render(tr.host, tr.online, now, m.webURL)
			if err != nil {
				log.L.Warn("host_presence_render_failed", "host_id", tr.host.ID, "project_id", tr.host.ProjectID, "error", err.Error())
				continue
			}
			m.send(ctx, note, tr.host)
		}
	}
}

func compareOnline(a, b transition) int {
	switch {
	case a.online == b.online:
		return 0
	case b.online:
		return -1
	}
	return 1
}

// send sends n, which is about h or, for many hosts, h and others.
func (m *HostPresenceMonitor) send(ctx context.Context, n Notification, h storage.HostPresence) {
	if err := m.notifier.Notify(ctx, n); err != nil {
		log.L.Warn("host_presence_notification_failed", "event", n.Event, "host_id", h.ID, "project_id", h.ProjectID, "error", err.Error())
	}
}

// presenceSummary is one message about hosts of a project.
func presenceSummary(l translate.Language, same []transition, now time.Time, webURL string) Notification {
	first := same[0]
	n := Notification{Event: EventHostOffline, Title: hostsOffline.In(l, len(same)), Plain: true, LinkText: viewHosts.In(l), At: now.UTC()}
	if first.online {
		n.Event, n.Title = EventHostOnline, hostsOnline.In(l, len(same))
	}
	var names []string
	for _, tr := range same[:min(len(same), presenceNamed)] {
		names = append(names, hostPresenceName(tr.host))
	}
	hosts := strings.Join(names, betweenHosts.In(l))
	if len(same) > len(names) {
		hosts = hostsAndOthers.In(l, hosts, len(same), len(same)-len(names))
	}
	n.Body = hostsBody.In(l, hosts, hostPresenceProject(first.host), formatNotifyTime(now))
	if webURL != "" && first.host.ProjectSlug != "" {
		n.URL = webURL + "/projects/" + url.PathEscape(first.host.ProjectSlug) + "/hosts"
	}
	return n
}
