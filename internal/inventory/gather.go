package inventory

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// gatherLimits bound one collection. Whatever they leave out is named in
// Coverage.IncompleteReasons.
type gatherLimits struct {
	// warnings is how many are kept, of maxWarningBytes together.
	warnings int
	// bytes bounds the items as the collector sent them.
	bytes int
	pages int
	// budget is when no further page is asked for, which leaves the last
	// one its time under Timeout.
	budget time.Duration
	// pageMS is the time for one page, 0 for what the plugin usually gets.
	pageMS uint32
}

var defaultGatherLimits = gatherLimits{warnings: 2000, bytes: 32 << 20, pages: 400, budget: 75 * time.Second}

const (
	gatherPageMaxItems = 1000
	maxWarningBytes    = 4 << 20
	seenOverhead       = 64 // of an entry of gathered.seen, about
)

// gathered is what the pages of a collector had.
type gathered struct {
	cover  *hostaudit.Coverage
	limits gatherLimits
	// what the items are called in the reasons.
	what string
	// add takes an item that is no warning, by its "item". last names the
	// last one kept, for a collection that stops early.
	add  func(item string, raw json.RawMessage) error
	last string
	// turn, if not nil, says which page comes after one, in place of the plugin.
	turn func(next string, done bool) (string, bool)
	// slow, if not nil, says which page comes after one that took all its time.
	// Without it, that ends the collection with nothing.
	slow func() (string, bool)
	// answered: a page came. Until then tookLong is why none did.
	answered bool
	tookLong error
	// seen are the items so far: what changes between two pages may come
	// again.
	seen         map[string]bool
	seenBytes    int
	bytes        int
	warningBytes int
	// dropped counts what a limit left out, by reason.
	dropped map[string]int
}

type gatherPage struct {
	Items      []json.RawMessage `json:"items"`
	NextCursor string            `json:"next_cursor"`
	Done       bool              `json:"done"`
	Truncated  bool              `json:"truncated"`
}

func (g *gathered) read(raw json.RawMessage) (*gatherPage, error) {
	pg := &gatherPage{}
	if err := json.Unmarshal(raw, pg); err != nil {
		return nil, err
	}
	return pg, g.addPage(pg)
}

func (g *gathered) addPage(pg *gatherPage) error {
	if pg.Truncated {
		g.dropped["the collector left out "+g.what+" that do not fit a page, see the warnings"] = 0
	}
	for _, raw := range pg.Items {
		if g.seen[string(raw)] {
			continue
		}
		g.seen[string(raw)] = true
		g.seenBytes += len(raw) + seenOverhead
		if err := g.addItem(raw); err != nil {
			return err
		}
	}
	return nil
}

func (g *gathered) addItem(raw json.RawMessage) error {
	var head struct {
		Item string `json:"item"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return err
	}
	if head.Item != "warning" {
		return g.add(head.Item, raw)
	}
	if len(g.cover.Warnings) >= g.limits.warnings {
		g.drop(fmt.Sprintf("warnings left out, over %d", g.limits.warnings))
		return nil
	}
	if g.warningBytes+len(raw) > maxWarningBytes {
		g.drop(fmt.Sprintf("warnings left out, over %d MiB", maxWarningBytes>>20))
		return nil
	}
	g.warningBytes += len(raw)
	return appendItem(raw, &g.cover.Warnings)
}

// drop counts one that reason left out.
func (g *gathered) drop(reason string) { g.dropped[reason]++ }

// unknown notes an item of a newer collector.
func (g *gathered) unknown(item string) {
	g.dropped["the collector returned "+item+" items, which this server does not know"] = 0
}

// fits says whether an item is within the bytes, and counts it.
func (g *gathered) fits(raw json.RawMessage) bool {
	if g.bytes+len(raw) > g.limits.bytes {
		g.drop(fmt.Sprintf("%s left out, over %d MiB on the host", g.what, g.limits.bytes>>20))
		return false
	}
	g.bytes += len(raw)
	return true
}

// keep adds an item to a list that has at most limit, and says whether it
// did. what the list has is for the reason.
func keep[T any](g *gathered, raw json.RawMessage, to *[]*T, limit int, what string) (bool, error) {
	if len(*to) >= limit {
		g.drop(fmt.Sprintf("%s left out, over %d on the host", what, limit))
		return false, nil
	}
	if !g.fits(raw) {
		return false, nil
	}
	return true, appendItem(raw, to)
}

// pageTimeoutMS is the time for one page. Windows can need more to go through
// what it knows about updates, and answers in a single one. A page of containers
// takes up to three commands, each of 10 seconds at most, and more when one
// container cannot be read.
func pageTimeoutMS(pluginID string) uint32 {
	switch pluginID {
	case PackageAuditWindowsPluginID:
		return 90_000
	case ContainersPluginID:
		return 40_000
	}
	return pluginCallTimeoutMS
}

// gather asks the plugin's method for all pages. each, if not nil, gets
// every answer as it is.
func (g *gathered) gather(
	ctx context.Context, svc *core.AgentLinkService, agentID, pluginID, method string, each func(json.RawMessage) error,
) error {
	g.seen, g.dropped = map[string]bool{}, map[string]int{}
	// Items that a limit leaves out are remembered too.
	tooMuch := ""
	pageMS := cmp.Or(g.limits.pageMS, pageTimeoutMS(pluginID))
	stopped, err := walkPages("", g.limits.pages, g.limits.budget, func(cursor string) (string, bool, error) {
		var raw json.RawMessage
		req := map[string]any{"cursor": cursor, "max_items": gatherPageMaxItems, "max_bytes": pageMaxBytes}
		began := time.Now()
		if err := callPluginJSON(ctx, svc, agentID, pluginID, method, pageMS, req, &raw); err != nil {
			late := ctx.Err() == nil && time.Since(began) >= time.Duration(pageMS)*time.Millisecond
			return g.unanswered(oldPlugin(pluginID, err), late)
		}
		g.tookLong, g.answered = nil, true
		pg, err := g.take(raw, method, each)
		if err != nil {
			return "", false, err
		}
		if g.seenBytes > 2*g.limits.bytes && !pg.Done {
			tooMuch = fmt.Sprintf("stopped at more than %d MiB", 2*g.limits.bytes>>20)
			return "", true, nil
		}
		if g.turn != nil {
			next, done := g.turn(pg.NextCursor, pg.Done)
			return next, done, nil
		}
		return pg.NextCursor, pg.Done, nil
	})
	if err = cmp.Or(err, g.tookLong); err != nil {
		return err
	}
	g.sumUp(cmp.Or(stopped, tooMuch))
	return nil
}

// unanswered says what comes after a page that did not. late is one that took
// all its time.
func (g *gathered) unanswered(err error, late bool) (string, bool, error) {
	if !late || g.slow == nil {
		return "", false, err
	}
	if !g.answered {
		g.tookLong = err
	}
	next, done := g.slow()
	return next, done, nil
}

func (g *gathered) take(raw json.RawMessage, method string, each func(json.RawMessage) error) (*gatherPage, error) {
	pg, err := g.read(raw)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", method, err)
	}
	if each != nil {
		err = each(raw)
	}
	return pg, err
}

// sumUp says what is missing: what comes after the last page, if the
// collection stopped, and what the limits left out.
func (g *gathered) sumUp(stopped string) {
	if stopped != "" {
		after := "before the first of them"
		if g.last != "" {
			after = "after " + g.last
		}
		g.cover.Missing(fmt.Sprintf("%s: the %s that come %s are missing", stopped, g.what, after))
	}
	for _, reason := range slices.Sorted(maps.Keys(g.dropped)) {
		if n := g.dropped[reason]; n > 0 {
			reason = fmt.Sprintf("%d %s", n, reason)
		}
		g.cover.Missing(reason)
	}
}

// auditSnapshot is the row of a collection's head. undated is the same
// audit without its time: the content hash must not depend on it.
func auditSnapshot(host *storage.Host, collectedAt int64, audit, undated any) (*storage.HostSnapshot, error) {
	payload, err := json.Marshal(audit)
	if err != nil {
		return nil, fmt.Errorf("marshal audit: %w", err)
	}
	return &storage.HostSnapshot{
		HostID: host.ID, ProjectID: host.ProjectID, CollectedAtUnix: collectedAt, UpdatedAtUnix: time.Now().UTC().Unix(),
		Payload: payload, ContentHash: contentHash(undated),
	}, nil
}
