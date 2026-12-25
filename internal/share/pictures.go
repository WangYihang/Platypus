package share

import "time"

// What is shared as pictures, where each may need the one before: a guest begins
// with a full one, and who is behind waits for the next (docs/design/share-terminal.md).

const (
	// maxPictures is what a slow guest of pictures may leave unread.
	maxPictures = 4 << 20
	// calm is how long a guest keeps up until being behind counts as the first time.
	calm = time.Minute
	// pointEvery is how often the others see where a pointer is.
	pointEvery = 100 * time.Millisecond
	// fullEvery: one full picture is for all who came meanwhile.
	fullEvery = time.Second
)

// fullAfter is how long a guest waits for a full picture before the stream is
// asked again: each costs the owner's line.
func fullAfter(times int) time.Duration {
	waits := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}
	if times < len(waits) {
		return waits[times]
	}
	return time.Minute
}

// Watching says whether anybody looks on.
func (s *Share) Watching() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.guests) > 0
}

// Pictures goes to the guests who have what is before it, and a full one to all.
func (s *Share) Pictures(p []byte, full bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.guests {
		if !g.from && !full {
			continue
		}
		g.from = g.pushPicture(p)
		if !g.from {
			s.fallBehind(g)
		}
	}
}

// Lost: a picture is missing, for all.
func (s *Share) Lost() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.guests {
		if g.from {
			g.from = false
			s.fallBehind(g)
		}
	}
}

func (s *Share) fallBehind(g *Guest) {
	if time.Since(g.fell) > calm {
		g.falls = 0
	}
	g.fell = time.Now()
	wait := fullAfter(g.falls)
	g.falls++
	if !g.draws {
		g.draws = true
		time.AfterFunc(wait, func() { s.askFull(g) })
	}
}

// askFull asks for full pictures until g has one.
func (s *Share) askFull(g *Guest) {
	for times := 0; ; {
		s.mu.Lock()
		if g.from || s.guest(g.id) != g {
			g.draws = false
			s.mu.Unlock()
			return
		}
		wait := fullEvery - time.Since(s.askedFull)
		ask := wait <= 0
		if ask {
			s.askedFull = time.Now()
		}
		s.mu.Unlock()
		if ask {
			s.Begin(g)
			wait = fullAfter(times)
			times++
		}
		time.Sleep(wait)
	}
}

// point is where somebody's pointer is.
type point struct {
	x, y  int
	told  time.Time
	later bool // a timer will tell
}

// Point tells the others where the pointer of the owner is, or of the guest who
// may type.
func (s *Share) Point(byGuest bool, x, y int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &s.points[0]
	if byGuest {
		p = &s.points[1]
	}
	p.x, p.y = x, y
	if p.later || len(s.guests) == 0 {
		return
	}
	if wait := pointEvery - time.Since(p.told); wait > 0 {
		p.later = true
		time.AfterFunc(wait, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			p.later = false
			s.tellPoint(p, byGuest)
		})
		return
	}
	s.tellPoint(p, byGuest)
}

func (s *Share) tellPoint(p *point, byGuest bool) {
	p.told = time.Now()
	m := map[string]any{"type": "pointer", "x": p.x, "y": p.y}
	var by *Guest
	if byGuest {
		if s.typing == nil {
			return // since then
		}
		by = s.typing.guest
		m["name"] = by.person.Name()
		if s.owner != nil {
			s.owner.push(text(m))
		}
	}
	for _, g := range s.guests {
		if g != by {
			g.push(text(m))
		}
	}
}
