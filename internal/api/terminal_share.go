package api

import (
	"encoding/json"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/share"
)

// A terminal as something that is shared (docs/design/share-terminal.md):
// hostShell is a share.Stream.

const (
	// termOpcodeShare is JSON from the server, once: {"id"}, by which others open
	// the terminal and its own user comes back to it.
	termOpcodeShare byte = '7'
	// clearTerminal resets the guest's: they may have an older screen.
	clearTerminal = "\x1bc"
)

type shareMessage struct {
	ID string `json:"id"`
}

func shareFrame(id string) string {
	b, _ := json.Marshal(shareMessage{ID: id})
	return string(termOpcodeShare) + string(b)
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

// openToGuests makes a terminal one that its owner can share, and others can
// find by its ID.
func (s *hostShell) openToGuests(recorded string, owner *operations.Caller) {
	term := s.term
	about := aboutTerminal{Type: "about", Owner: owner.Username, HostID: term.Host.ID, Host: term.Host.Hostname, Recorded: recorded}
	if term.Container != nil {
		about.Container = term.Container.Name
	}
	s.guests = s.hub.Open(share.Config{
		ID: term.WorkID, UserID: owner.UserID, SignIn: owner.TokenID, About: func() any { return about }, Stream: s,
		AgentID: term.Host.AgentID, Drop: term.Drop(),
		End:     func(by string) { s.endWith(operations.EndedBy(by)) },
		Toggled: term.Shared,
	})
	s.guests.Resize(s.seen.cols, s.seen.rows)
}

// Begin gives g the screen, and all output from there on.
func (s *hostShell) Begin(g *share.Guest) {
	s.showing.Lock()
	defer s.showing.Unlock()
	g.From()
	drawn := []byte(clearTerminal)
	if s.screen != nil {
		s.fitScreen()
		drawn = s.screen.Draw(false) // what scrolled out is not for others
	}
	g.Start(drawn)
}

// Input is what a guest typed. A transfer is between the host and the owner's
// browser, so nobody else types into it.
func (s *hostShell) Input(name string, p []byte) error {
	if s.transferring() {
		return nil
	}
	return s.input(name, p)
}
