package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/olahol/melody.v1"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// hostOnlineWindow is how recently a host must have been seen to count
// as online. Matches the frontend's ONLINE_WINDOW_MS and the agent
// link's 20s heartbeat with room for a missed tick.
const hostOnlineWindow = 60 * time.Second

// hostListBootNonce makes ETags from an earlier server process (or a
// restored database whose revisions repeat) never match.
var hostListBootNonce = func() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}()

func hostOnline(lastSeen, now time.Time) bool {
	return now.Sub(lastSeen) < hostOnlineWindow
}

// hostListETag fingerprints everything GET /projects/:pid/hosts shows:
// the project's host-list revision (any host row change and any latest
// scan change) and which of its hosts are online now. A heartbeat that
// keeps a host online moves neither, so an idle fleet polls 304s.
func hostListETag(rev int64, seen []storage.HostSeen, now time.Time) string {
	online := make([]string, 0, len(seen))
	for _, s := range seen {
		if hostOnline(s.LastSeenAt, now) {
			online = append(online, s.ID)
		}
	}
	sort.Strings(online)
	h := sha256.New()
	h.Write([]byte(hostListBootNonce + "|" + strconv.FormatInt(rev, 10) + "|" + strings.Join(online, ",")))
	return `"hl-` + hex.EncodeToString(h.Sum(nil)[:12]) + `"`
}

// etagMatches reports whether an If-None-Match header names etag
// (weak or strong, or "*").
func etagMatches(ifNoneMatch, etag string) bool {
	for _, tag := range strings.Split(ifNoneMatch, ",") {
		tag = strings.TrimPrefix(strings.TrimSpace(tag), "W/")
		if tag == etag || tag == "*" {
			return true
		}
	}
	return false
}

// HostListNotifyEvent is the /notify event type pushed when a project's
// host list (as the hosts endpoint renders it) changes. Its data is
// {"project_id": ...}; clients refetch the list, which revalidates by
// ETag.
const HostListNotifyEvent = "hosts.changed"

// HostListNotifier pushes HostListNotifyEvent over the /notify socket
// whenever a project's host-list ETag changes: a host row or latest
// scan changed, or a host came online or went offline. It recomputes
// every project's ETag each interval with two queries, and only while
// a browser is connected. An event for a project goes only to
// connections whose user may read that project's host list.
type HostListNotifier struct {
	db       *storage.DB
	interval time.Duration
	now      func() time.Time
	// listeners counts connected /notify clients; publish sends one
	// event. Both are the /notify socket's unless a test swaps them.
	listeners func() int
	publish   func(projectID string)
	last      map[string]string
}

// ProjectReadCheck decides whether a principal may read a project;
// RBAC.CanReadProject in production.
type ProjectReadCheck func(ctx context.Context, p *Principal, projectID string) bool

// NewHostListNotifier binds the notifier to the database and the
// /notify socket; canRead scopes each event to the users who may
// read its project.
func NewHostListNotifier(db *storage.DB, ws *melody.Melody, canRead ProjectReadCheck) *HostListNotifier {
	return &HostListNotifier{
		db: db, interval: 3 * time.Second, now: time.Now,
		listeners: ws.Len,
		publish: func(pid string) {
			publishToProjectReaders(ws, canRead, HostListNotifyEvent, pid)
		},
	}
}

// publishToProjectReaders sends {"type": event, "data": {"project_id":
// pid}} to the /notify sessions whose principal canRead pid. Sessions
// without a principal (legacy token) get nothing. Decisions are cached
// per principal for this one event, since one user often has several
// tabs open.
func publishToProjectReaders(ws *melody.Melody, canRead ProjectReadCheck, event, pid string) {
	msg, err := json.Marshal(Event{Type: event, Data: map[string]string{"project_id": pid}})
	if err != nil {
		return
	}
	decided := map[*Principal]bool{}
	_ = ws.BroadcastFilter(msg, func(s *melody.Session) bool {
		p := notifySessionPrincipal(s)
		if p == nil {
			return false
		}
		ok, seen := decided[p]
		if !seen {
			ok = canRead(context.Background(), p, pid)
			decided[p] = ok
		}
		return ok
	})
}

// Run ticks until ctx is done.
func (n *HostListNotifier) Run(ctx context.Context) {
	t := time.NewTicker(n.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n.listeners() == 0 {
				// Nobody listening; start afresh when someone connects.
				n.last = nil
				continue
			}
			if err := n.tick(ctx); err != nil {
				log.L.Debug("hosts notifier: tick failed", "error", err.Error())
			}
		}
	}
}

// tick broadcasts one event per project whose ETag moved since the
// previous tick. The first tick only records the baseline.
func (n *HostListNotifier) tick(ctx context.Context) error {
	revs, seen, err := n.db.Hosts().AllHostListRevisions(ctx)
	if err != nil {
		return err
	}
	byProject := map[string][]storage.HostSeen{}
	for _, s := range seen {
		byProject[s.ProjectID] = append(byProject[s.ProjectID], s)
	}
	for pid := range revs {
		if _, ok := byProject[pid]; !ok {
			byProject[pid] = nil
		}
	}
	now := n.now()
	cur := make(map[string]string, len(byProject))
	for pid, s := range byProject {
		cur[pid] = hostListETag(revs[pid], s, now)
	}
	if n.last != nil {
		for pid, tag := range cur {
			if n.last[pid] != tag {
				n.publish(pid)
			}
		}
	}
	n.last = cur
	return nil
}
