// Package notify delivers server-side events to external channels.
//
// A Notifier is one destination (Feishu webhook now; Slack/DingTalk/
// WeCom/generic webhook later). HostPresenceMonitor watches approved
// hosts' online/offline transitions and fans each event out to the
// configured Notifier only on the elected leader, so a multi-replica
// deployment sends one message per transition.
package notify

import (
	"context"
	"time"
)

// Notification is the channel-neutral payload handed to a Notifier.
// Notifiers format it for their destination; the event name stays
// stable so future channels can filter or decorate it themselves.
type Notification struct {
	// Event is a stable machine name: "host.online" or "host.offline".
	Event string
	// Title is a short human-readable headline.
	Title string
	// Body is plain text, one fact per line.
	Body string
	// URL is an optional click-through link (for example the Web UI
	// page of the host that changed state).
	URL string
	// LinkText labels URL; empty for "view host".
	LinkText string
	// Plain keeps a Notifier from reading markup in Body.
	Plain bool
	// At is when the transition was observed (UTC).
	At time.Time
}

// Notifier delivers one Notification to an external destination.
// Implementations must honour ctx, avoid logging secrets, and return
// an error when the destination rejects the request so the caller can
// log it. Notifiers should be safe for concurrent use.
type Notifier interface {
	Notify(ctx context.Context, n Notification) error
}
