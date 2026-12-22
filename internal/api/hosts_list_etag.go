package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// hostOnlineWindow is how recently a host must have been seen to count
// as online. It leaves the agent link's 20s heartbeat room for a missed
// tick.
const hostOnlineWindow = operations.HostOnlineWindow

// hostListBootNonce makes ETags from an earlier server process (or a
// restored database whose revisions repeat) never match.
var hostListBootNonce = func() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}()

// seenOnline is operations.HostOnline for an approved host.
func seenOnline(s storage.HostSeen, now time.Time) bool {
	return !s.Unlinked && operations.SeenRecently(s.LastSeenAt, now)
}

// hostListETag fingerprints everything GET /projects/:pid/hosts shows:
// the project's host-list revision (any host row change and any latest
// scan change), which location database is loaded, which of its hosts are
// online now, and which of those have a latency. A heartbeat that keeps a
// host online moves none of them, so an idle fleet polls 304s; for the
// latencies themselves see hostLatencyTick.
func hostListETag(rev int64, seen []storage.HostSeen, now time.Time) string {
	online := make([]string, 0, len(seen))
	for _, s := range seen {
		if seenOnline(s, now) {
			online = append(online, s.ID+":"+strconv.FormatBool(s.HasLatency))
		}
	}
	sort.Strings(online)
	h := sha256.New()
	h.Write([]byte(hostListBootNonce + "|" + strconv.FormatInt(rev, 10) + "|" + strconv.FormatInt(ipinfo.Generation(), 10) + "|" + strings.Join(online, ",")))
	return `"hl-` + hex.EncodeToString(h.Sum(nil)[:12]) + `"`
}

// hostLatencyMaxAge is how far the latencies of a polled host list may be
// behind.
const hostLatencyMaxAge = 2 * time.Minute

// hostLatencyTick goes up every hostLatencyMaxAge while a host of the list
// shows a latency, else it is 0. Latencies change all the time: rather
// than with each change, the list's ETag changes with the tick, so a poll
// is a full response once per tick. Host list change events (/notify)
// leave it out.
func hostLatencyTick(seen []storage.HostSeen, now time.Time) int64 {
	for _, s := range seen {
		if s.HasLatency && seenOnline(s, now) {
			return now.UnixNano() / int64(hostLatencyMaxAge)
		}
	}
	return 0
}

// hostListUnchanged sends the ETag of a response read from project's
// host list and reports whether the client has it already, in which case
// it has answered 304 (or, on an error, that error). The ETag is the
// list's own (see hostListETag; tag edits move the revision, 000064)
// salted with the latency tick and with the path and query, so two
// different responses never share one, and a page of an unchanged list
// keeps its ETag until the next tick.
func (h *HostsHandler) hostListUnchanged(c *gin.Context, project string) (done bool) {
	rev, err := h.ops.HostsRevision.Do(c.Request.Context(), restCaller(c), &operations.HostsRevisionRequest{Project: project})
	if err != nil {
		writeOpJSONError(c, err)
		return true
	}
	now := time.Now()
	tick := strconv.FormatInt(hostLatencyTick(rev.Seen, now), 10)
	sum := sha256.Sum256([]byte(hostListETag(rev.Rev, rev.Seen, now) + "|" + tick + "|" + c.FullPath() + "?" + c.Request.URL.Query().Encode()))
	etag := `"hl-` + hex.EncodeToString(sum[:12]) + `"`
	c.Header("ETag", etag)
	c.Header("Cache-Control", "private, no-cache")
	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return true
	}
	return false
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
	// seen is the previous tick's recently seen host ids per project. A
	// host in this tick's set but not the previous set came online. An
	// agent that only reconnects never leaves it, so that is not
	// announced.
	seen map[string]map[string]bool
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
				n.seen = nil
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
	cur, curSeen := hostListState(revs, byProject, now)
	if n.last != nil {
		n.broadcastChanges(ctx, cur, curSeen, now)
	}
	n.last = cur
	n.seen = curSeen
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
	curSeen := make(map[string]map[string]bool, len(byProject))
	for pid, seen := range byProject {
		cur[pid] = hostListETag(revs[pid], seen, now)
		recent := make(map[string]bool)
		for _, h := range seen {
			if operations.SeenRecently(h.LastSeenAt, now) {
				recent[h.ID] = true
			}
		}
		curSeen[pid] = recent
	}
	return cur, curSeen
}

func (n *HostListNotifier) broadcastChanges(
	ctx context.Context,
	cur map[string]string,
	curSeen map[string]map[string]bool,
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
	pids := make([]string, 0, len(curSeen))
	for pid := range curSeen {
		pids = append(pids, pid)
	}
	// Sort project and host ids so event order is deterministic
	// (and tests don't flake).
	sort.Strings(pids)
	for _, pid := range pids {
		n.announceOnline(ctx, pid, curSeen[pid], now)
	}
}

func (n *HostListNotifier) announceOnline(
	ctx context.Context, pid string, seen map[string]bool, now time.Time,
) {
	prev := n.seen[pid]
	newIDs := make([]string, 0)
	for id := range seen {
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
