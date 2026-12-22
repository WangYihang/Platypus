package core

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// noteAt records a displaced link of agent a and reports the warning.
func noteAt(r *displacedLinks, now time.Time, young bool) bool {
	return r.add(LinkDisplaced{AgentID: "a", LinkSessionID: now.String(), Young: young}, now)
}

func TestDisplacedLinks_CompetingAgentsWarnOnce(t *testing.T) {
	var r displacedLinks
	now := time.Now()
	for i := 1; i <= 20; i++ {
		now = now.Add(3 * time.Second)
		if warn := noteAt(&r, now, true); warn != (i == displacedAlarm) {
			t.Errorf("displaced link %d: warn %v", i, warn)
		}
		if got := r.competing("a", now); got != (i >= displacedAlarm) {
			t.Errorf("displaced link %d: competing %v", i, got)
		}
	}
	if r.competing("b", now) {
		t.Error("another agent is competing")
	}
	// It ends by itself, and the warning comes back if it starts again.
	now = now.Add(displacedWindow + time.Second)
	if r.competing("a", now) {
		t.Error("still competing after the window")
	}
	now = now.Add(displacedWarnEvery)
	warned := 0
	for range displacedAlarm {
		now = now.Add(time.Second)
		if noteAt(&r, now, true) {
			warned++
		}
	}
	if warned != 1 {
		t.Errorf("warned %d times when it started again", warned)
	}
}

// One agent on a bad network: every link dies and the agent, having
// noticed first, displaces it. That is never a second agent.
func TestDisplacedLinks_DeadLinksAreNoAlarm(t *testing.T) {
	var r displacedLinks
	now := time.Now()
	for i := range 50 {
		now = now.Add(35 * time.Second)
		if noteAt(&r, now, false) || r.competing("a", now) {
			t.Fatalf("alarm after %d dead links", i+1)
		}
	}
	for range displacedAlarm - 1 {
		noteAt(&r, now, true)
	}
	if r.competing("a", now) {
		t.Error("alarm below the threshold")
	}
}

type displacedPresence struct{ got []LinkDisplaced }

func (*displacedPresence) Registered(string, string, LinkPeer) {}
func (*displacedPresence) Unregistered(string, string)         {}
func (p *displacedPresence) LinkDisplaced(d LinkDisplaced)     { p.got = append(p.got, d) }

func TestAgentLinkService_Displaced(t *testing.T) {
	s, p := NewAgentLinkService(), &displacedPresence{}
	s.SetCluster(p, nil)
	first, _ := s.Register("a", &link.Session{})
	if s.WasDisplaced("a", first) {
		t.Fatal("displaced before anything happened")
	}
	second, _ := s.Register("a", &link.Session{})
	if !s.WasDisplaced("a", first) || s.WasDisplaced("a", second) || s.DuplicateAgent("a") {
		t.Fatal("want the first link displaced, and no alarm")
	}
	if len(p.got) != 1 || p.got[0] != (LinkDisplaced{AgentID: "a", LinkSessionID: first, Young: true}) {
		t.Fatalf("relayed %+v", p.got)
	}
	// The links displaced on other replicas count too, and are not
	// relayed again.
	for _, id := range []string{"x", "y", "z"} {
		s.NoteDisplaced(LinkDisplaced{AgentID: "a", LinkSessionID: id, Young: true})
	}
	if !s.DuplicateAgent("a") || !s.WasDisplaced("a", "z") || len(p.got) != 1 {
		t.Fatalf("duplicate %v, relayed %d", s.DuplicateAgent("a"), len(p.got))
	}
}
