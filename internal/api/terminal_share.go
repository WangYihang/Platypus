package api

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/share"
)

// A terminal as something that is shared (docs/design/share-terminal.md).

const (
	// termOpcodeShare is JSON, both ways. The server says once {"id"}, by which
	// others open the terminal, and asks with {"screen": n} for what the
	// terminal shows after all output so far. The browser answers
	// {"screen": n, "data"}, with sequences that draw it.
	termOpcodeShare byte = '7'
	// screenWait is how long a guest waits for the owner's browser.
	screenWait = 3 * time.Second
	// maxScreen is far more than a large window full of colours.
	maxScreen = 256 << 10
	// noScreen is what the guest sees when there was no answer.
	noScreen = "\x1b[2m[the screen so far could not be read]\x1b[0m\r\n"
	// clearTerminal resets the guest's: they may have an older screen.
	clearTerminal = "\x1bc"
)

type shareMessage struct {
	ID     string `json:"id,omitempty"`
	Screen int    `json:"screen,omitempty"`
	Data   string `json:"data,omitempty"`
}

// sharedTerminal is the share.Stream of a terminal.
type sharedTerminal struct {
	*terminalBridge
	guests *share.Share

	mu    sync.Mutex
	last  int
	asked map[int]chan string
}

// aboutTerminal is what a guest is told first.
type aboutTerminal struct {
	Type      string `json:"type"`
	Owner     string `json:"owner"`
	HostID    string `json:"host_id"`
	Host      string `json:"host"`
	Container string `json:"container,omitempty"`
	// Recorded is that of termOpcodeRecording.
	Recorded string `json:"recorded"`
}

// openToGuests makes a terminal one that its owner can share. end ends it.
func openToGuests(hub *share.Hub, term *operations.Terminal, caller *operations.Caller, b *terminalBridge, recorded string, end context.CancelCauseFunc) *sharedTerminal {
	about := aboutTerminal{Type: "about", Owner: caller.Username, HostID: term.Host.ID, Host: term.Host.Hostname, Recorded: recorded}
	if term.Container != nil {
		about.Container = term.Container.Name
	}
	s := &sharedTerminal{terminalBridge: b, asked: map[int]chan string{}}
	s.guests = hub.Open(share.Config{
		ID: term.WorkID, SignIn: caller.TokenID, About: func() any { return about }, Stream: s,
		AgentID: term.Host.AgentID, Drop: term.Drop(),
		End:     func(by string) { end(operations.EndedBy(by)) },
		Toggled: term.Shared,
	})
	return s
}

func (s *sharedTerminal) tell(m shareMessage) error {
	b, _ := json.Marshal(m)
	return s.toWS(termOpcodeShare, b)
}

// Begin asks the owner's browser for its screen and gives it to g. No output
// passes between the question and the point from where g gets it.
func (s *sharedTerminal) Begin(g *share.Guest) {
	answer := make(chan string, 1)
	s.mu.Lock()
	s.last++
	n := s.last
	s.asked[n] = answer
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.asked, n)
		s.mu.Unlock()
	}()

	s.showing.Lock()
	g.From()
	err := s.tell(shareMessage{Screen: n})
	s.showing.Unlock()

	screen := noScreen
	if err == nil {
		select {
		case drawn := <-answer:
			screen = clearTerminal + drawn
		case <-time.After(screenWait):
		case <-s.ctx.Done():
		}
	}
	g.Start([]byte(screen))
}

// answer is what the owner's browser says. Only an open question takes one.
func (s *sharedTerminal) answer(payload []byte) {
	var m shareMessage
	if json.Unmarshal(payload, &m) != nil || len(m.Data) > maxScreen {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch := s.asked[m.Screen]; ch != nil {
		ch <- m.Data
		delete(s.asked, m.Screen)
	}
}

// Input is what a guest typed. A transfer is between the host and the owner's
// browser, so nobody else types into it.
func (s *sharedTerminal) Input(name string, p []byte) error {
	if s.transferring() {
		return nil
	}
	return s.input(name, p)
}
