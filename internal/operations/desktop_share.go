package operations

import (
	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/rfb"
	"github.com/WangYihang/Platypus/internal/share"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Guests is how others get to an open desktop (docs/design/share-terminal.md).
type Guests struct {
	Hub *share.Hub
	// End ends the desktop for somebody else with this name.
	End func(by string)
	// Tell gives the browser the ID that the desktop is shared by.
	Tell func(id string)
}

// aboutDesktop is what a guest is told first.
type aboutDesktop struct {
	Type      string `json:"type"`
	Owner     string `json:"owner"`
	HostID    string `json:"host_id"`
	Host      string `json:"host"`
	Protocol  string `json:"protocol"`
	Port      uint16 `json:"port"`
	Clipboard bool   `json:"clipboard"`
	Unicode   bool   `json:"unicode"` // the clipboard takes more than Latin characters
	Recorded  bool   `json:"recorded"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// sharedDesktop is the share.Stream of a desktop.
type sharedDesktop struct {
	desktopSession
	rec    *recording.DesktopSession // may be nil
	guests *share.Share
}

// openToGuests has s read along, for rec and for guests. It returns what ends that.
func (d *Desktop) openToGuests(s desktopSession, rec *recording.DesktopSession, screen rfb.Screen, to Guests) (over func()) {
	sd := &sharedDesktop{desktopSession: s, rec: rec}
	sd.guests = to.Hub.Open(share.Config{
		ID: d.WorkID, SignIn: d.caller.TokenID, Stream: sd, InPictures: true, End: to.End, Toggled: d.shared, Answers: d.Answers,
		AgentID: d.agentID, Drop: &v2pb.DropPlaceRequest{On: &v2pb.DropPlaceRequest_Desktop{
			Desktop: &v2pb.DropDesktop{Protocol: d.protocol, Port: uint32(d.port), ClientName: d.client},
		}},
		About: func() any {
			return aboutDesktop{
				Type: "about", Owner: d.caller.Username, HostID: d.Host.ID, Host: d.Host.Hostname, Protocol: d.protocol, Port: d.port,
				Clipboard: d.clipboard && d.protocol == DesktopVNC, Unicode: s.Unicode(), Recorded: d.recorded, Width: screen.Width, Height: screen.Height,
			}
		},
	})
	feed := rfb.NewFeed(sd.guests)
	var file rfb.Recorder
	if rec != nil {
		file = rec
	}
	s.Record(rfb.Share(file, feed, func(x, y int) { sd.guests.Point(false, x, y) }))
	to.Tell(d.WorkID)
	return func() {
		sd.guests.Close()
		feed.Close()
	}
}

// shared writes that the owner began to share the desktop, or stopped.
func (d *Desktop) shared(on bool) {
	action := "desktop.unshare"
	if on {
		action = "desktop.share"
	}
	activity.Record(sessionRow(d.Host, &d.caller, action, map[string]any{"desktop": d.WorkID}))
}

// Begin implements share.Stream. An error ends the desktop by itself.
func (s *sharedDesktop) Begin(*share.Guest) { _ = s.AskFull() }

// Input implements share.Stream.
func (s *sharedDesktop) Input(_ string, p []byte) error { return s.Guest(p) }

// Typing implements share.Turns.
func (s *sharedDesktop) Typing(name string, may bool) {
	if may && s.rec != nil {
		s.rec.GuestBegins(name)
	}
	_ = s.LetGuest(may, s) // as in Begin
	if !may && s.rec != nil {
		s.rec.GuestEnds()
	}
}

// Key implements rfb.Input, for the guest who may act.
func (s *sharedDesktop) Key(down bool, keysym, scancode uint32, text string) {
	if s.rec != nil {
		s.rec.Guest().Key(down, keysym, scancode, text)
	}
}

// Pointer implements rfb.Input.
func (s *sharedDesktop) Pointer(x, y, buttons int) {
	if s.rec != nil {
		s.rec.Guest().Pointer(x, y, buttons)
	}
	s.guests.Point(true, x, y)
}

// Paste implements rfb.Input.
func (s *sharedDesktop) Paste(text []byte) {
	if s.rec != nil {
		s.rec.Guest().Paste(text)
	}
}
