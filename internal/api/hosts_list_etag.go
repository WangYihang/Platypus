package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// hostOnlineWindow is how recently a host must have been seen to count
// as online. Matches the frontend's ONLINE_WINDOW_MS and the agent
// link's 20s heartbeat with room for a missed tick.
const hostOnlineWindow = operations.HostOnlineWindow

// hostListBootNonce makes ETags from an earlier server process (or a
// restored database whose revisions repeat) never match.
var hostListBootNonce = func() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}()

func hostOnline(lastSeen, now time.Time) bool {
	return operations.HostOnline(lastSeen, now)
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

// filteredHostListETag is the ETag of one page of the host list
// narrowed by tag filters: the list's own ETag (tag edits move the
// revision, 000064) salted with the filters and the page (limit and
// cursor, #518), so two different responses never share one. A page
// of an unchanged list keeps its ETag.
func filteredHostListETag(etag string, tags []string, page operations.ListPage) string {
	if len(tags) == 0 && page == (operations.ListPage{}) {
		return etag
	}
	h := sha256.New()
	h.Write([]byte(etag + "|tags|" + strings.Join(tags, "\x00") + "|page|" + page.Limit + "|" + page.Cursor))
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
// scan changed, or a host came online or went offline. It also pushes
// HostOnlineNotifyEvent (with the host's details) when an approved host
// transitions offline -> online. It recomputes every project's state
// each interval with two queries, and only while a browser is
// connected. An event for a project goes only to connections whose
// user may read that project's host list.
type HostListNotifier struct {
	feed     *operations.HostListFeed
	interval time.Duration
	now      func() time.Time
	// listeners counts connected /notify clients; publish sends one
	// event. Both are the /notify socket's unless a test swaps them.
	listeners func() int
	publish   func(projectID string)
	// publishOnline sends HostOnlineNotifyEvent for a host that just
	// transitioned offline -> online. Nil disables transition
	// notifications (handy in tests that only exercise ETag changes).
	publishOnline func(projectID string, host *storage.Host, at time.Time)
	last          map[string]string
	// online is the previous tick's online host ids per project. A
	// host in this tick's set but not the previous set came online.
	online map[string]map[string]bool
}

// ProjectReadCheck decides whether a principal holds permission
// action in a project, for the /notify events about it;
// NotifyVisibility in production.
type ProjectReadCheck func(ctx context.Context, p *Principal, projectID string, action authz.Action) bool

// NotifyVisibility is the production ProjectReadCheck: authz's
// visibility answer for one project (authz.CanSeeProject), with the
// principal's token scopes bound as on any REST call. A nil principal,
// or one bound to another project, sees nothing.
func NotifyVisibility(db *storage.DB) ProjectReadCheck {
	a := authz.New(db)
	return func(ctx context.Context, p *Principal, projectID string, action authz.Action) bool {
		if p == nil || (p.ProjectID != "" && p.ProjectID != projectID) {
			return false
		}
		ap := authzPrincipal(p)
		ap.BindScopes(true)
		return a.CanSeeProject(ctx, &ap, action, projectID)
	}
}

// NewHostListNotifier binds the notifier to the database and the
// /notify hub, which delivers each event only to the users who may
// read its project.
func NewHostListNotifier(db *storage.DB, hub *NotifyHub) *HostListNotifier {
	return &HostListNotifier{
		feed: operations.NewHostListFeed(db), interval: 3 * time.Second, now: time.Now,
		listeners: hub.Len,
		publish: func(pid string) {
			// Every replica runs this notifier against the shared
			// database, so its events stay on this replica (#425).
			hub.PublishLocal(ProjectScope(pid), HostListNotifyEvent, map[string]string{"project_id": pid})
		},
		publishOnline: func(pid string, host *storage.Host, at time.Time) {
			publishHostOnline(hub, pid, host, at)
		},
	}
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
				n.online = nil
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
	revs, seen, err := n.feed.Revisions(ctx)
	if err != nil {
		return err
	}
	byProject := groupHostSeenByProject(revs, seen)
	now := n.now()
	cur, curOnline := hostListState(revs, byProject, now)
	if n.last != nil {
		n.broadcastChanges(ctx, cur, curOnline, now)
	}
	n.last = cur
	n.online = curOnline
	return nil
}

func groupHostSeenByProject(
	revs map[string]int64, seen []storage.HostSeen,
) map[string][]storage.HostSeen {
	byProject := make(map[string][]storage.HostSeen, len(revs))
	for pid := range revs {
		byProject[pid] = nil
	}
	for _, s := range seen {
		byProject[s.ProjectID] = append(byProject[s.ProjectID], s)
	}
	return byProject
}

func hostListState(
	revs map[string]int64, byProject map[string][]storage.HostSeen, now time.Time,
) (map[string]string, map[string]map[string]bool) {
	cur := make(map[string]string, len(byProject))
	curOnline := make(map[string]map[string]bool, len(byProject))
	for pid, seen := range byProject {
		cur[pid] = hostListETag(revs[pid], seen, now)
		online := make(map[string]bool)
		for _, h := range seen {
			if hostOnline(h.LastSeenAt, now) {
				online[h.ID] = true
			}
		}
		curOnline[pid] = online
	}
	return cur, curOnline
}

func (n *HostListNotifier) broadcastChanges(
	ctx context.Context,
	cur map[string]string,
	curOnline map[string]map[string]bool,
	now time.Time,
) {
	for pid, tag := range cur {
		if n.last[pid] != tag {
			n.publish(pid)
		}
	}
	if n.publishOnline == nil {
		return
	}
	pids := make([]string, 0, len(curOnline))
	for pid := range curOnline {
		pids = append(pids, pid)
	}
	// Sort project and host ids so event order is deterministic
	// (and tests don't flake).
	sort.Strings(pids)
	for _, pid := range pids {
		n.announceOnline(ctx, pid, curOnline[pid], now)
	}
}

func (n *HostListNotifier) announceOnline(
	ctx context.Context, pid string, online map[string]bool, now time.Time,
) {
	prev := n.online[pid]
	newIDs := make([]string, 0)
	for id := range online {
		if !prev[id] {
			newIDs = append(newIDs, id)
		}
	}
	sort.Strings(newIDs)
	for _, id := range newIDs {
		host, err := n.feed.Host(ctx, id)
		if err != nil {
			log.L.Debug("hosts notifier: load online host failed", "host", id, "error", err.Error())
			continue
		}
		// Pending/rejected hosts are not actually usable yet (the link
		// handler refuses them) and can show a recent last_seen_at from
		// enrollment; only notify for approved, live hosts.
		if host.ApprovalStatus != storage.HostApprovalApproved || host.ArchivedAt != nil {
			continue
		}
		n.publishOnline(pid, host, now)
	}
}
