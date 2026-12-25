package alerts

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// factsWithin is how long a message waits for what is known of a host.
	// What was not read by then is left out.
	factsWithin = 2 * time.Second
	// factsKept is how long the facts of an event serve further channels.
	factsKept = 10 * time.Minute
	// Older than this before the event, usage and lists are left out.
	usageFresh = 15 * time.Minute
	listFresh  = 48 * time.Hour
	// stepsBefore is how long before the last contact steps count, and
	// maxSteps how many a message has.
	stepsBefore = 30 * time.Minute
	maxSteps    = 3
	oomBefore   = time.Hour
	// highPercent is from where usage is bad.
	highPercent = 90
)

// hostFacts are what the server knows of a host that went online or
// offline at the time at. What is not known, or too old, is empty.
type hostFacts struct {
	storage.NoticedHost
	host     *storage.Host
	before   *storage.HostBefore // of an online host: before it went offline
	usage    *hostUsage
	oomKills int
	services []*storage.Problem
	open     []storage.OpenAlerts
	steps    []storage.HostStep
	tags     []storage.HostTag
	note     string
	running  int // containers
	readAt   time.Time
	updates  int // security updates
}

func (f *hostFacts) at() time.Time { return time.UnixMilli(f.At) }

// restarted: the host has another time of its boot than before. The time is
// computed from how long it runs, so it moves by some seconds.
func (f *hostFacts) restarted() bool {
	return f.before != nil && f.before.BootTimeUnix > 0 && f.host.BootTimeUnix-f.before.BootTimeUnix >= 60
}

// otherMemory: another kernel leaves some megabytes more or less, which does
// not count.
func (f *hostFacts) otherMemory() bool {
	was, is := float64(f.before.MemTotalBytes), float64(f.host.MemTotalBytes)
	return was > 0 && is > 0 && math.Abs(is-was) > was/20
}

// hostUsage is in percent, NaN for what is not known.
type hostUsage struct {
	at                          time.Time
	cpu, load, memory, swap     float64
	disks                       map[string]float64
	memoryUsed, memoryInstalled int64
}

// factsKey is an event: a host that changes again has other facts.
type factsKey struct {
	host   string
	online bool
	at     int64
}

// factsCache has the facts of the events of the last minutes, so that the
// channels that tell of the same event say the same and read it once.
type factsCache struct {
	mu   sync.Mutex
	kept map[factsKey]*keptFacts
}

type keptFacts struct {
	read  func() *hostFacts
	until time.Time
}

// facts returns what is known of h, nil when it could not be read.
func (w *Channels) facts(ctx context.Context, h storage.NoticedHost) *hostFacts {
	key, now := factsKey{h.ID, h.Online, h.At}, w.now()
	c := &w.known
	c.mu.Lock()
	for k, kept := range c.kept {
		if !now.Before(kept.until) {
			delete(c.kept, k)
		}
	}
	kept := c.kept[key]
	if kept == nil {
		kept = &keptFacts{until: now.Add(factsKept), read: sync.OnceValue(func() *hostFacts { return w.readFacts(ctx, h) })}
		if c.kept == nil {
			c.kept = map[factsKey]*keptFacts{}
		}
		c.kept[key] = kept
	}
	c.mu.Unlock()
	facts := kept.read()
	if facts == nil { // to be tried again
		c.mu.Lock()
		delete(c.kept, key)
		c.mu.Unlock()
	}
	return facts
}

// setFacts sets a group of facts that was read.
type setFacts func(*hostFacts)

func (w *Channels) readFacts(ctx context.Context, h storage.NoticedHost) *hostFacts {
	ctx, cancel := context.WithTimeout(ctx, w.factsWithin)
	defer cancel()
	hosts, err := w.db.Hosts().ByIDs(ctx, []string{h.ID})
	if err != nil || len(hosts) == 0 {
		w.factsFailed(h, "host", err)
		return nil
	}
	f := &hostFacts{NoticedHost: h, host: hosts[0]}
	groups := map[string]func(context.Context, *hostFacts) (setFacts, error){
		"before": w.readBefore, "usage": w.readUsage, "oom kills": w.readOomKills, "services": w.readServices, "alerts": w.readOpenAlerts,
		"tags": w.readTags, "note": w.readNote, "containers": w.readContainers, "updates": w.readUpdates,
	}
	read := make(chan setFacts, len(groups)) // never blocks a query that is late
	asked := *f
	for what, group := range groups {
		go func() {
			set, err := group(ctx, &asked)
			if err != nil {
				w.factsFailed(h, what, err)
				set = func(*hostFacts) {}
			}
			read <- set
		}()
	}
	for range groups {
		select {
		case set := <-read:
			set(f)
		case <-ctx.Done():
			return f
		}
	}
	return f
}

func (w *Channels) factsFailed(h storage.NoticedHost, what string, err error) {
	if err != nil {
		w.logger.Warn("message without a part", slog.String("host_id", h.ID), slog.String("part", what), slog.String("error", err.Error()))
	}
}

// readBefore also reads the steps: those of a host that is back were done
// before it went.
func (w *Channels) readBefore(ctx context.Context, f *hostFacts) (setFacts, error) {
	gone := f.at()
	var before *storage.HostBefore
	if f.Online {
		var err error
		if before, err = w.db.Alerts().HostBefore(ctx, f.ID); err != nil || before == nil {
			return func(*hostFacts) {}, err
		}
		gone = before.LastSeenAt
	}
	steps, err := w.db.HostWork().Steps(ctx, f.host, gone.Add(-stepsBefore), gone.Add(time.Minute), maxSteps)
	return func(f *hostFacts) { f.before, f.steps = before, steps }, err
}

func (w *Channels) readUsage(ctx context.Context, f *hostFacts) (setFacts, error) {
	since := f.at().Add(-usageFresh)
	if f.Online { // not what it sent before it went
		since = f.at().Add(-onlineWindow)
	}
	latest, err := w.db.HostUsage().Latest(ctx, []string{f.ID}, since)
	if err != nil {
		return nil, err
	}
	u, ok := latest[f.ID]
	if !ok {
		return w.readSnapshot(ctx, f, since)
	}
	value := func(k storage.UsageKind) float64 {
		if v := u.Values[k]; v != nil {
			return v.Avg
		}
		return math.NaN()
	}
	out := &hostUsage{
		at: u.At, cpu: value(storage.UsageCPU), load: value(storage.UsageLoad), memory: value(storage.UsageMemory), swap: value(storage.UsageSwap),
		disks: u.Disks, memoryInstalled: f.host.MemTotalBytes,
	}
	if !math.IsNaN(out.memory) {
		out.memoryUsed = int64(out.memory / 100 * float64(out.memoryInstalled))
	}
	return func(f *hostFacts) { f.usage = out }, nil
}

// readSnapshot is for a host that just connected: it sends its usage with
// that, and the first minute later.
func (w *Channels) readSnapshot(ctx context.Context, f *hostFacts, since time.Time) (setFacts, error) {
	s, err := w.db.Hosts().MetricsSnapshot(ctx, f.ID)
	if errors.Is(err, storage.ErrNotFound) || err == nil && (s.SampledAtUnix < since.Unix() || s.MemTotalBytes <= 0) {
		return func(*hostFacts) {}, nil
	}
	if err != nil {
		return nil, err
	}
	u := &hostUsage{
		at: time.Unix(s.SampledAtUnix, 0), cpu: s.CPUPercent, load: math.NaN(), memory: 100 * float64(s.MemUsedBytes) / float64(s.MemTotalBytes), swap: math.NaN(),
		memoryUsed: s.MemUsedBytes, memoryInstalled: s.MemTotalBytes,
	}
	return func(f *hostFacts) { f.usage = u }, nil
}

func (w *Channels) readOomKills(ctx context.Context, f *hostFacts) (setFacts, error) {
	since := f.at().Add(-oomBefore)
	if f.Online {
		since = f.at().Add(-onlineWindow)
	}
	kills, err := w.db.OomKills().Since(ctx, []string{f.ID}, since)
	n := 0
	for _, k := range kills[f.ID] {
		n += max(1, int(k.Kills))
	}
	return func(f *hostFacts) { f.oomKills = n }, err
}

func (w *Channels) readServices(ctx context.Context, f *hostFacts) (setFacts, error) {
	since := f.at().Add(-listFresh)
	if f.Online {
		since = f.at().Add(-onlineWindow)
	}
	problems, err := w.db.Problems().OfHost(ctx, f.ID, storage.InventoryKindServices)
	var failed []*storage.Problem
	for _, p := range problems {
		if p.Expected == nil && p.SeenAt >= since.Unix() {
			failed = append(failed, p)
		}
	}
	return func(f *hostFacts) { f.services = failed }, err
}

func (w *Channels) readOpenAlerts(ctx context.Context, f *hostFacts) (setFacts, error) {
	open, err := w.db.Alerts().OpenOfHost(ctx, f.ID)
	return func(f *hostFacts) { f.open = open }, err
}

func (w *Channels) readTags(ctx context.Context, f *hostFacts) (setFacts, error) {
	tags, err := w.db.HostAnnotations().TagsByHosts(ctx, []string{f.ID})
	return func(f *hostFacts) { f.tags = tags[f.ID] }, err
}

func (w *Channels) readNote(ctx context.Context, f *hostFacts) (setFacts, error) {
	note, err := w.db.HostAnnotations().Note(ctx, f.ID)
	return func(f *hostFacts) { f.note = note.Note }, err
}

func (w *Channels) readContainers(ctx context.Context, f *hostFacts) (setFacts, error) {
	n, at, err := w.db.Containers().Running(ctx, f.ID, f.at().Add(-listFresh))
	return func(f *hostFacts) { f.running, f.readAt = n, at }, err
}

func (w *Channels) readUpdates(ctx context.Context, f *hostFacts) (setFacts, error) {
	audit, err := w.db.HostAudits(storage.InventoryKindPackageAudit).One(ctx, f.ID, packageaudit.TypeUpdates, f.at().Add(-listFresh))
	n := 0
	if audit != nil {
		if u := updatesOf(audit.Item); u != nil {
			n = *u.SecurityTotal
		}
	}
	return func(f *hostFacts) { f.updates = n }, err
}

// looping: the service is restarted again and again, others failed.
func looping(p *storage.Problem) bool { return p.Problem == hostservices.Looping }
