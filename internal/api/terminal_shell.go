package api

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/screen"
	"github.com/WangYihang/Platypus/internal/share"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A shell belongs to the server, and a browser is what attaches to it and leaves
// again (docs/design/terminal-stays.md). One that is not kept ends with its
// first connection.

// Variables so that tests need not wait.
var (
	// keptUnattended is how long a shell goes on while nobody has it.
	keptUnattended = operations.KeptUnattended
	// unattendedRates are the bytes a second that it may print meanwhile, once
	// it printed more than after: its recording is complete, and must not fill
	// the disk. Before the first it has full speed. A long build stays below the
	// second.
	unattendedRates = []paceStep{{after: 256 << 20, rate: 1 << 20}, {after: 4 << 30, rate: 64 << 10}}
)

// titleEvery is how often the title of a window may be written.
const titleEvery = 5 * time.Second

type paceStep struct{ after, rate int64 }

// errClosedByUser ends a shell whose user closed its tab.
var errClosedByUser = errors.New("closed")

// hostShell is one shell on a host, whoever looks at it. Its bridge moves the
// output.
type hostShell struct {
	*terminalBridge
	term     *operations.Terminal
	kept     bool
	about    []string // what each browser is told first
	guests   *share.Share
	hub      *share.Hub
	drain    *drain.State
	watched  context.Context // ends with the access
	endWith  context.CancelCauseFunc
	over     chan struct{}
	how      terminalEnd    // once it is over
	screen   *screen.Screen // under showing; nil unless kept
	toAnswer chan []byte
	title    struct { // under showing; of the window
		noted   string
		at      time.Time
		waiting bool
	}

	attaching sync.Mutex // one browser at a time comes
	noting    sync.Mutex

	seen struct { // who is there
		sync.Mutex
		browser *termBrowser // nil: nobody
		page    string       // of the last
		since   time.Time    // nobody has been there
		back    chan struct{}
		printed int64 // since then
		alone   *time.Timer
		ended   bool

		cols, rows uint32
	}
}

// startShell opens the shell of term in this size, for b. Nothing of its output
// is read before live. If it does not start, b is told, and there is none.
func (d *terminalDeps) startShell(b *termBrowser, term *operations.Terminal, keep bool, cols, rows uint32) (s *hostShell, live func()) {
	// The context of the request ends with its connection, the shell need not.
	base := context.WithoutCancel(b.ctx)
	ctx, end := context.WithCancelCause(base)
	watched, stopWatch := term.WatchAccess(ctx)
	dr := drain.FromContext(base)
	s = &hostShell{
		term: term, kept: keep, hub: d.hub, drain: dr, watched: watched, endWith: end,
		over: make(chan struct{}), toAnswer: make(chan []byte, 64),
	}
	untrack := dr.Track()
	release := func() { stopWatch(); end(nil); untrack() }
	go func() {
		select {
		case <-dr.Begun(): // waiting for it would take the whole grace
			end(errServerStops)
		case <-ctx.Done():
		}
	}()

	stream, shell, err := openTerminalShell(watched, term, cols, rows)
	if err != nil {
		how, failure := s.ending(err)
		b.close(how)
		term.Closed("", failure)
		release()
		return nil, nil
	}
	// What started is in the recording and in the row of its end.
	term.Started(shell)
	rec, recorded := beginTerminalRecording(d.recordings, recording.BeginInput{
		AgentID: term.Host.AgentID, HostID: term.Host.ID, ProjectID: term.Host.ProjectID, UserID: b.caller.UserID, Username: b.caller.Username,
		HostUser: term.HostUser(), Title: term.RecordingTitle(), Shell: shell, Cols: cols, Rows: rows, StartedAt: time.Now().UTC(),
	}, term)
	s.about = []string{string(termOpcodeShell) + shell, string(termOpcodeRecording) + recorded}
	if user := term.HostUser(); user != "" {
		s.about = append(s.about, string(termOpcodeHostUser)+user)
	}
	s.about = append(s.about, shareFrame(term.WorkID))
	s.terminalBridge = newTerminalBridge(watched, stream, term, b.caller, d.transfers, rec)
	s.shell, s.toWS = s, s.toBrowser
	if keep {
		s.screen = screen.New(int(cols), int(rows), s.answer)
	}
	s.seen.cols, s.seen.rows = cols, rows
	s.openToGuests(recorded, b.caller)
	return s, func() {
		go s.answerPrograms()
		defer release()
		s.finish(log.Guard("terminal", func() error { return s.run(stream) }))
	}
}

// finish is after the end of the shell: it tells who is there, and who comes back.
func (s *hostShell) finish(err error) {
	defer close(s.over)
	how, failure := s.ending(err)
	s.how = how
	s.seen.Lock()
	b := s.seen.browser
	s.seen.browser, s.seen.ended = nil, true
	if s.seen.alone != nil {
		s.seen.alone.Stop()
	}
	s.seen.Unlock()
	s.stop(nil)
	_ = s.stream.Close()
	if s.kept {
		s.hub.Remember(s.term.WorkID, share.Ending{UserID: s.guests.UserID, Code: int(how.code), Reason: how.reason})
	}
	s.guests.Close()
	s.rec.Finish(context.Background(), "") // nil-safe
	s.showing.Lock()
	if s.screen != nil {
		_ = s.screen.Close()
	}
	s.showing.Unlock()
	if failure != nil {
		log.Debug("terminal %s: %v", s.term.Host.AgentID, failure)
	}
	s.term.Closed(how.reason, failure)
	if b != nil {
		b.close(how) // last: it waits for the browser
	}
}

// show gives output to the guests and to the screen of the server. The caller
// holds showing.
func (s *hostShell) show(p []byte) {
	s.guests.Output(p)
	if s.screen != nil {
		s.fitScreen()
		_, _ = s.screen.Write(p)
		s.noteTitle()
	}
}

// noteTitle writes a new title of the window for the list, at most one every
// titleEvery: some programs count in it. The caller holds showing.
func (s *hostShell) noteTitle() {
	if s.title.waiting || s.screen.Title() == s.title.noted {
		return
	}
	s.title.waiting = true
	time.AfterFunc(titleEvery-time.Since(s.title.at), func() {
		s.showing.Lock()
		s.title.noted, s.title.at, s.title.waiting = s.screen.Title(), time.Now(), false
		title := s.title.noted
		s.showing.Unlock()
		s.term.NoteTitle(title)
	})
}

func (s *hostShell) fitScreen() {
	s.seen.Lock()
	cols, rows := s.seen.cols, s.seen.rows
	s.seen.Unlock()
	s.screen.Resize(int(cols), int(rows))
}

// pace holds back the output of a shell that nobody has, once it is much.
func (s *hostShell) pace(n int) {
	s.seen.Lock()
	if s.seen.browser != nil || !s.kept {
		s.seen.Unlock()
		return
	}
	s.seen.printed += int64(n)
	printed, back := s.seen.printed, s.seen.back
	s.seen.Unlock()
	pause := unattendedPause(printed, n)
	if pause == 0 {
		return
	}
	wait := time.NewTimer(pause)
	defer wait.Stop()
	select {
	case <-wait.C:
	case <-back:
	case <-s.ctx.Done():
	}
}

// unattendedPause is how long to wait after n bytes, the last of printed.
func unattendedPause(printed int64, n int) time.Duration {
	var pause time.Duration
	for _, step := range unattendedRates {
		if printed > step.after {
			pause = time.Duration(n) * time.Second / time.Duration(step.rate)
		}
	}
	return pause
}

// toBrowser is what the shell sends to whoever is there. A browser that does not
// take it is not there any more.
func (s *hostShell) toBrowser(op byte, payload []byte) error {
	s.seen.Lock()
	b := s.seen.browser
	s.seen.Unlock()
	if b == nil {
		return errTerminalClosed
	}
	if err := b.write(op, payload); err != nil {
		s.detach(b)
		return errTerminalClosed
	}
	return nil
}

// attach gives the shell to b, with its screen unless it is the first. It
// is false when another page has it, or had it last, and b does not take it.
func (s *hostShell) attach(b *termBrowser, seat *operations.Seat, take bool, cols, rows uint32) bool {
	s.attaching.Lock()
	defer s.attaching.Unlock()
	s.seen.Lock()
	first, old := s.seen.page == "", s.seen.browser
	if !first && !take && s.seen.page != b.page {
		s.seen.Unlock()
		return false
	}
	s.seen.browser, s.seen.page = nil, b.page
	s.seen.Unlock()
	if old != nil {
		old.replacedBy(b)
	}
	if !first {
		s.endTransfer()
	}
	s.sit(b.caller)
	if seat != nil {
		s.term.Taken(seat)
	}
	s.guests.NewOwner(b.caller.TokenID)

	if !s.welcome(b, first, cols, rows) {
		s.nobody()
		return true
	}
	if !first {
		s.sendSize(cols, rows)
	}
	go s.note()
	return true
}

// welcome tells b what the shell is and shows. No output passes meanwhile, so
// that b goes on from there. It is false if b is gone, or the shell.
func (s *hostShell) welcome(b *termBrowser, first bool, cols, rows uint32) bool {
	s.showing.Lock()
	defer s.showing.Unlock()
	for _, frame := range s.about {
		if b.write(frame[0], []byte(frame[1:])) != nil {
			return false
		}
	}
	s.seen.Lock()
	s.seen.cols, s.seen.rows = cols, rows
	s.seen.Unlock()
	if !first && s.screen != nil {
		s.fitScreen()
		if b.write(termOpcodeScreen, s.screen.Draw(true)) != nil {
			return false
		}
	}
	s.seen.Lock()
	defer s.seen.Unlock()
	if s.seen.ended {
		go func() {
			<-s.over
			b.close(s.how)
		}()
		return false
	}
	s.seen.browser = b
	if s.seen.alone != nil {
		s.seen.alone.Stop()
	}
	if s.seen.back != nil {
		close(s.seen.back)
		s.seen.back = nil
	}
	return true
}

// detach: b is gone.
func (s *hostShell) detach(b *termBrowser) {
	s.seen.Lock()
	was := s.seen.browser == b
	if was {
		s.seen.browser = nil
	}
	s.seen.Unlock()
	if was {
		s.nobody()
	}
}

// nobody is there from now on.
func (s *hostShell) nobody() {
	s.seen.Lock()
	if s.seen.ended || s.seen.browser != nil {
		s.seen.Unlock()
		return
	}
	since := time.Now()
	s.seen.since, s.seen.printed = since, 0
	if s.seen.back == nil {
		s.seen.back = make(chan struct{})
	}
	if s.kept {
		s.seen.alone = time.AfterFunc(keptUnattended, func() {
			s.seen.Lock()
			alone := s.seen.browser == nil && s.seen.since.Equal(since)
			s.seen.Unlock()
			if alone {
				s.endWith(operations.ErrUnattended)
			}
		})
	}
	s.seen.Unlock()
	if !s.kept {
		s.endWith(nil)
		return
	}
	go s.settle()
}

// settle does what is left once nobody is there, unless somebody came since.
func (s *hostShell) settle() {
	s.attaching.Lock()
	defer s.attaching.Unlock()
	s.seen.Lock()
	there := s.seen.browser != nil
	s.seen.Unlock()
	if there {
		return
	}
	s.term.Left()
	s.endTransfer()
	s.guests.NewOwner("")
	s.note()
}

// note writes for the lists whether somebody is there.
func (s *hostShell) note() {
	s.noting.Lock()
	defer s.noting.Unlock()
	s.seen.Lock()
	var since time.Time
	if s.seen.browser == nil {
		since = s.seen.since
	}
	ended := s.seen.ended
	s.seen.Unlock()
	if !ended {
		s.term.NoteSeat(since)
	}
}

// resize follows the window of b.
func (s *hostShell) resize(b *termBrowser, cols, rows uint32) {
	s.seen.Lock()
	same := s.seen.browser != b || s.seen.cols == cols && s.seen.rows == rows
	if !same {
		s.seen.cols, s.seen.rows = cols, rows
	}
	s.seen.Unlock()
	if !same {
		s.sendSize(cols, rows)
	}
}

func (s *hostShell) sendSize(cols, rows uint32) {
	s.rec.WriteResize(cols, rows)
	s.guests.Resize(cols, rows)
	_ = s.send(&v2pb.ProcessFrame{
		Payload: &v2pb.ProcessFrame_Resize{Resize: &v2pb.WindowSize{Cols: cols, Rows: rows}},
	})
}

// answer is what the screen of the server says to a program that asks. While
// a browser is there, that one answers. It must not wait: the output does.
func (s *hostShell) answer(p []byte) {
	s.seen.Lock()
	there := s.seen.browser != nil
	s.seen.Unlock()
	if there {
		return
	}
	select {
	case s.toAnswer <- p:
	default:
	}
}

func (s *hostShell) answerPrograms() {
	for {
		select {
		case p := <-s.toAnswer:
			_ = s.typeIn(p)
		case <-s.over:
			return
		}
	}
}

// serve reads what the user does at b, until b is gone.
func (s *hostShell) serve(b *termBrowser) {
	defer s.detach(b)
	go keepSocketAlive(b.ctx, b.ws, socketPing, b.gone, &b.reading)
	for {
		op, data, err := b.read()
		if err != nil || s.did(b, op, data) != nil {
			return
		}
	}
}

// did is one thing the user did at b. An error ends the connection.
func (s *hostShell) did(b *termBrowser, op byte, data []byte) error {
	if op == termOpcodeAlive {
		return b.write(op, data)
	}
	if !s.has(b) {
		return nil
	}
	switch op {
	case termOpcodeInput:
		if err := s.input(b.caller.Username, data); err != nil {
			_ = s.stream.Close()
			return err
		}
	case termOpcodeResize:
		if cols, rows, err := parseResizeFrame(data); err == nil {
			cols, rows = b.fit(cols, rows)
			s.resize(b, cols, rows)
		}
	case termOpcodeTransfer, termOpcodeFileData:
		s.fromBrowser(op, data)
	}
	return nil
}

func (s *hostShell) has(b *termBrowser) bool {
	s.seen.Lock()
	defer s.seen.Unlock()
	return s.seen.browser == b
}

// beginTerminalRecording begins to record the terminal, and says what the
// browser is told (termOpcodeRecording). The terminal opens in any case. The
// *recording.Session methods are nil-safe.
func beginTerminalRecording(recMgr *recording.Manager, recMeta recording.BeginInput, term *operations.Terminal) (*recording.Session, string) {
	if recMgr == nil {
		return nil, "off"
	}
	recSess, err := recMgr.Begin(context.Background(), recMeta)
	if err != nil {
		log.L.Warn("recording_begin_failed",
			"agent_id", term.Host.AgentID,
			"error", err.Error(),
		)
	}
	term.Recorded(recSess.ID(), err)
	switch {
	case err != nil:
		return nil, "failed"
	case recSess.ID() == "":
		return nil, "off"
	}
	return recSess, "on"
}

// newTerminalBridge returns the bridge of one shell, which ends with shellCtx.
// deps is nil when transfers are off.
func newTerminalBridge(shellCtx context.Context, stream io.WriteCloser, term *operations.Terminal, caller *operations.Caller, deps *FileArchiveDeps, rec *recording.Session) *terminalBridge {
	ctx, stop := context.WithCancelCause(shellCtx)
	return &terminalBridge{
		ctx: ctx, stop: stop, stream: stream, rec: rec, deps: deps, caller: caller,
		host: operations.HostTarget{Project: term.Host.ProjectID, AgentID: term.Host.AgentID},
	}
}

// terminalEnd is how a terminal ended, for its browser.
type terminalEnd struct {
	code   websocket.StatusCode
	reason string
}

// errServerStops ends the shells of a server that stops.
var errServerStops = errors.New("the server stops")

// ending says how the shell ended with err, and what of that is a failure.
func (s *hostShell) ending(err error) (terminalEnd, error) {
	exit, exited := errors.AsType[*shellExit](err)
	refused, isRefused := errors.AsType[*shellOpenError](err)
	cause := context.Cause(s.watched)
	switch {
	case operations.AccessEnded(s.watched):
		how := terminalEnd{accessEndedCloseCode, operations.AccessEndReason(s.watched)}
		if errors.Is(cause, operations.ErrUnattended) {
			return how, nil
		}
		return how, operations.ErrAccessEnded
	case exited:
		return terminalEnd{websocket.StatusNormalClosure, exit.Error()}, nil
	case errors.Is(cause, errClosedByUser):
		return terminalEnd{websocket.StatusNormalClosure, errClosedByUser.Error()}, nil
	case errors.Is(cause, errServerStops), s.drain.Draining(), s.term.Moving():
		return terminalEnd{drain.CloseCode, drain.CloseReason}, err
	case isRefused:
		return terminalEnd{shellFailedCloseCode, shellFailedReason + refused.msg}, err
	case err == nil, cause != nil: // its connection is gone
		return terminalEnd{websocket.StatusNormalClosure, ""}, nil
	}
	return linkLostEnd(s.watched, s.term), err
}
