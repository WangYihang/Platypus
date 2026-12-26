package checks

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
)

const (
	// resultsFor is how long results are kept, for all who ask.
	resultsFor = 10 * time.Second
	// answerWithin is the time that a source has.
	answerWithin = 5 * time.Second
)

// List runs checks and keeps their results. Safe for concurrent use.
type List struct {
	// Together adds the rows of other replicas to those that are about this
	// one. Nil on a single server.
	Together func(ctx context.Context, own []Check) ([]Check, error)
	// Now is the clock, time.Now for nil.
	Now func() time.Time

	mu      sync.Mutex
	sources []source
	at      time.Time
	all     []Check
	own     []Check
	began   map[key]start
}

type source struct {
	name string
	own  bool
	run  Source
}

type key struct{ name, about, replica string }

type start struct {
	state State
	// at is nil when the state was there at the first look.
	at *time.Time
}

// Add adds what is the same for all replicas, so that each can tell. name is
// that of its row if it fails.
func (l *List) Add(name string, run Source) { l.add(source{name, false, run}) }

// AddOwn adds what each replica knows of itself only.
func (l *List) AddOwn(name string, run Source) { l.add(source{name, true, run}) }

func (l *List) add(s source) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sources = append(l.sources, s)
	l.at = time.Time{}
}

// Results returns all rows, the worst first. They are at most resultsFor old.
func (l *List) Results(ctx context.Context) []Check {
	all, _ := l.results(ctx)
	return all
}

// Watch looks every so often until ctx ends, so that it is known since when
// something is wrong, and hands on the rows that are about this replica.
func (l *List) Watch(ctx context.Context, every time.Duration, own func(context.Context, []Check)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		_, mine := l.results(ctx)
		if own != nil {
			own(ctx, mine)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (l *List) results(ctx context.Context) (all, own []Check) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now
	if l.Now != nil {
		now = l.Now
	}
	at := now().UTC()
	if !l.at.IsZero() && at.Sub(l.at) < resultsFor {
		return slices.Clone(l.all), slices.Clone(l.own)
	}
	// The answer is for others too, also when who asked has gone.
	ctx = context.WithoutCancel(ctx)
	shared, own := l.askAll(ctx, at)
	l.setSince(at, shared, own)
	together := own
	if l.Together != nil {
		var err error
		if together, err = l.Together(ctx, own); err != nil {
			log.L.Warn("server.checks_of_replicas_failed", "error", err.Error())
			together = append(slices.Clone(own), notAnswered("replicas"))
			together[len(together)-1].AsOf = at
		}
	}
	all = append(shared, together...)
	slices.SortStableFunc(all, func(a, b Check) int { return cmp.Compare(rank(a.State), rank(b.State)) })
	l.at, l.all, l.own = at, all, own
	return slices.Clone(all), slices.Clone(own)
}

// askAll asks all sources at once.
func (l *List) askAll(ctx context.Context, at time.Time) (shared, own []Check) {
	rows := make([][]Check, len(l.sources))
	var wg sync.WaitGroup
	for i, s := range l.sources {
		wg.Go(func() { rows[i] = ask(ctx, s) })
	}
	wg.Wait()
	for i, s := range l.sources {
		for j := range rows[i] {
			if rows[i][j].AsOf.IsZero() {
				rows[i][j].AsOf = at
			}
		}
		if s.own {
			own = append(own, rows[i]...)
		} else {
			shared = append(shared, rows[i]...)
		}
	}
	return shared, own
}

// ask runs s, which may hang whatever its context says.
func ask(ctx context.Context, s source) []Check {
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	done := make(chan []Check, 1)
	go func() {
		rows, err := s.run(ctx)
		if err != nil {
			log.L.Warn("server.check_failed", "check", s.name, "error", err.Error())
			rows = append(rows, notAnswered(s.name))
		}
		done <- rows
	}()
	select {
	case rows := <-done:
		return rows
	case <-ctx.Done():
		log.L.Warn("server.check_failed", "check", s.name, "error", "no answer in time")
		return []Check{notAnswered(s.name)}
	}
}

func notAnswered(name string) Check {
	return Check{Name: name, State: Unknown, Reason: Text{Code: "not_answered"}, Fix: &Text{Code: "see_log"}}
}

// setSince notes when a warning or a problem began. What was there at the first
// look after a start has no time: nobody knows it.
func (l *List) setSince(now time.Time, groups ...[]Check) {
	first := l.began == nil
	began := map[key]start{}
	for _, rows := range groups {
		for i := range rows {
			c := &rows[i]
			if !c.bad() || c.Since != nil {
				continue
			}
			k := key{c.Name, c.About, c.Replica}
			s, known := l.began[k]
			if !known || s.state != c.State {
				s = start{state: c.State}
				if !first {
					s.at = &now
				}
			}
			began[k], c.Since = s, s.at
		}
	}
	l.began = began
}

func (c Check) bad() bool { return c.State == Warning || c.State == Problem }

func rank(s State) int {
	switch s {
	case Problem:
		return 0
	case Warning:
		return 1
	case OK:
		return 3
	}
	return 2
}

// Count returns how many problems rows have, and how many are not known. A
// problem that another row is the cause of does not count again.
func Count(rows []Check) (problems, unknown int) {
	for _, c := range rows {
		switch {
		case c.State == OK:
		case !c.bad():
			unknown++
		case c.Cause == "" || !slices.ContainsFunc(rows, func(o Check) bool { return o.Name == c.Cause && o.Replica == c.Replica && o.bad() }):
			problems++
		}
	}
	return problems, unknown
}
