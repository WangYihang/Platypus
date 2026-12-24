package operations

import (
	"context"
	"errors"
	"io"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/desktoprec"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/rfb"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Remote desktops (docs/design/remote-desktop.md). A desktop is one WebSocket of a
// browser and one connection of the agent to a port of its own host.

// DesktopVNC is the protocol of a desktop.
const DesktopVNC = "vnc"

// maxUserDesktops is how many a user may have open on this replica.
const maxUserDesktops = 10

// Reasons why a desktop ended, beside those of a tunnel. DesktopFailed and
// DesktopRefused come with what the desktop said.
const (
	DesktopUnreachable = "desktop_unreachable" // nothing answers at the port
	DesktopFailed      = "desktop_failed"      // it said something that is not understood
	DesktopRefused     = "desktop_refused"     // a wrong password, for example
	DesktopClosed      = "desktop_closed"      // by itself
	DesktopUnrecorded  = "desktop_unrecorded"  // it cannot be recorded, or no longer
)

// Desktops are the open desktops of this replica. Every Service of a server
// shares one.
type Desktops struct {
	db       *storage.DB
	links    *core.AgentLinkService
	settings *settings.Registry
	tunnels  *Tunnels // tells when to check
	recs     *recording.Manager

	mu   sync.Mutex
	open map[string]int // by user
}

// NewDesktops returns the desktops of a server.
func NewDesktops(db *storage.DB, links *core.AgentLinkService, reg *settings.Registry, ts *Tunnels, recs *recording.Manager) *Desktops {
	return &Desktops{db: db, links: links, settings: reg, tunnels: ts, recs: recs, open: map[string]int{}}
}

// take counts one more desktop of a user, unless there are too many.
func (ds *Desktops) take(userID string) bool {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	if ds.open[userID] >= maxUserDesktops {
		return false
	}
	ds.open[userID]++
	return true
}

func (ds *Desktops) release(userID string) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	if ds.open[userID]--; ds.open[userID] <= 0 {
		delete(ds.open, userID)
	}
}

// desktopRules are what the server and a project say, as they are now.
type desktopRules struct {
	server  bool
	project *storage.DesktopPolicy
}

func (ds *Desktops) rules(ctx context.Context, projectID string) (r desktopRules, err error) {
	if r.server, err = ds.settings.DesktopsEnabled(ctx); err != nil {
		return r, err
	}
	r.project, err = ds.db.Projects().DesktopPolicy(ctx, projectID)
	return r, err
}

// refuse says why the rules do not allow a desktop, or "".
func (r desktopRules) refuse(protocol string, port uint16) string {
	switch {
	case !r.server:
		return "remote desktop is turned off on this server: a server admin can turn it on in Settings"
	case !r.project.Enabled:
		return "remote desktop is turned off in this project: a project admin can turn it on in its settings"
	case !slices.Contains(r.project.Ports, desktopPort(protocol, port)):
		return "the project does not allow " + desktopPort(protocol, port) + ": a project admin can add it in its settings"
	}
	return ""
}

func desktopPort(protocol string, port uint16) string {
	return protocol + ":" + strconv.Itoa(int(port))
}

// Desktop is an authorized handle on one desktop. Closed must follow.
type Desktop struct {
	*hostAccess
	hostLink
	Host *storage.Host

	ds        *Desktops
	protocol  string
	port      uint16
	clipboard bool
	caller    Caller
	opened    time.Time
	poke      poke
	session   atomic.Pointer[rfb.Session]
	recording string // its id, once it began

	toHost, fromHost atomic.Int64
}

// watched has the check of the access also ask the rules, each time.
func (d *Desktop) watched(access *hostAccess) *hostAccess {
	allowed := access.check
	access.check = func(ctx context.Context) error {
		if err := allowed(ctx); err != nil {
			return err
		}
		rules, err := d.ds.rules(ctx, d.Host.ProjectID)
		if err != nil {
			return err
		}
		if rules.refuse(d.protocol, d.port) != "" {
			return &accessEnd{TunnelTurnedOff}
		}
		if s := d.session.Load(); s != nil && !rules.project.Clipboard {
			s.StopClipboard()
		}
		return nil
	}
	access.now = d.poke
	return access
}

// DesktopEnd is an end that is not the browser's. Text is for the user.
type DesktopEnd struct{ Reason, Text string }

func (e *DesktopEnd) Error() string {
	if e.Text == "" {
		return e.Reason
	}
	return e.Reason + ": " + e.Text
}

// Serve shows the desktop to browser until either ends, or ctx, which comes from
// WatchAccess. The error is nil if the browser left, or a *DesktopEnd.
func (d *Desktop) Serve(ctx context.Context, browser io.ReadWriter) error {
	defer d.ds.tunnels.watch(d.poke)()
	conn, _, err := forward.Open(ctx, d.sess, "127.0.0.1", d.port, forward.Grant{ThisHost: true}, "desktop-"+d.agentID)
	if err != nil {
		return d.end(err, err)
	}
	defer func() { _ = conn.Close() }()
	host := &desktopConn{Conn: conn, d: d}
	s := rfb.NewSession(browser, host, d.clipboard)
	d.session.Store(s)
	d.poke.ask() // what changed since it was opened had nobody to tell
	screen, err := s.Handshake()
	if err == nil {
		err = d.record(ctx, s, screen)
	}
	return d.end(err, host.ended())
}

// record runs the session after its sign-in, which is not recorded.
func (d *Desktop) record(ctx context.Context, s *rfb.Session, screen rfb.Screen) error {
	rec, err := d.ds.recs.BeginDesktop(ctx, recording.BeginInput{
		ProjectID: d.Host.ProjectID, HostID: d.Host.ID, AgentID: d.Host.AgentID, UserID: d.caller.UserID,
		Shell: desktopPort(d.protocol, d.port), Cols: uint32(screen.Width), Rows: uint32(screen.Height), //nolint:gosec // G115: from 16 bits
	})
	if err != nil {
		return &desktoprec.Error{Err: err}
	}
	d.recording = rec.ID
	s.Record(rec)
	err = s.Run()
	rec.Finish(whyUnfinished(err))
	return err
}

// end says why it is over. host is how the connection to the desktop ended, or
// nil if it was the browser that left.
func (d *Desktop) end(err, host error) error {
	var bad *rfb.Error
	var unrecorded *desktoprec.Error
	var refusal *forward.Refusal
	switch {
	case errors.As(err, &unrecorded):
		log.L.Error("desktop_unrecorded", "agent_id", d.agentID, "recording", d.recording, "error", err.Error())
		return &DesktopEnd{DesktopUnrecorded, whyUnrecorded(err)}
	case errors.As(err, &bad):
		return &DesktopEnd{DesktopFailed, bad.Error()}
	case errors.Is(err, rfb.ErrRefused):
		return &DesktopEnd{DesktopRefused, err.Error()}
	case errors.As(err, &refusal):
		return &DesktopEnd{DesktopUnreachable, refusal.Message}
	case host == nil:
		return nil
	case !errors.Is(host, io.EOF) && d.gone():
		return &DesktopEnd{TunnelLinkLost, ""}
	}
	return &DesktopEnd{DesktopClosed, ""}
}

// whyUnfinished is what a recording says of an end that was none, or "".
func whyUnfinished(err error) string {
	var bad *rfb.Error
	var unrecorded *desktoprec.Error
	switch {
	case errors.As(err, &bad):
		return bad.Error()
	case errors.As(err, &unrecorded) && !errors.Is(err, desktoprec.ErrFull):
		return whyUnrecorded(err)
	}
	return ""
}

// whyUnrecorded is for the user: what the system says is only in the log.
func whyUnrecorded(err error) string {
	for _, known := range []error{desktoprec.ErrFull, recording.ErrOff} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "the recording cannot be written"
}

// gone reports whether the link ended. The cut stream may arrive before that is
// known here.
func (d *Desktop) gone() bool {
	for deadline := time.Now().Add(displacedWait); linkEnd(&d.hostLink) == ""; time.Sleep(displacedWait / 20) {
		if time.Now().After(deadline) {
			return false
		}
	}
	return true
}

// desktopConn is the connection to the desktop. It counts, and notes how it
// ended.
type desktopConn struct {
	*forward.Conn
	d      *Desktop
	failed atomic.Pointer[error]
}

func (c *desktopConn) ended() error {
	if err := c.failed.Load(); err != nil {
		return *err
	}
	return nil
}

func (c *desktopConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.d.fromHost.Add(int64(n))
	if err != nil {
		c.failed.CompareAndSwap(nil, &err)
	}
	return n, err
}

func (c *desktopConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.d.toHost.Add(int64(n))
	if err != nil {
		c.failed.CompareAndSwap(nil, &err)
	}
	return n, err
}

// Closed writes the row "desktop.close". reason is why it ended, and failed
// whether that is a failure.
func (d *Desktop) Closed(reason string, failed bool) {
	d.ds.release(d.caller.UserID)
	dur := time.Since(d.opened).Milliseconds()
	in := activity.Input{
		ProjectID: &d.Host.ProjectID, Category: storage.CategorySession, Action: "desktop.close", Outcome: storage.OutcomeSuccess,
		TargetType: "agent", TargetID: d.Host.AgentID, TargetLabel: d.Host.Hostname, DurationMs: &dur, At: time.Now().UTC(),
		Meta: map[string]any{
			"protocol": d.protocol, "port": d.port, "reason": reason, "recording_id": d.recording,
			"bytes_from_host": d.fromHost.Load(), "bytes_to_host": d.toHost.Load(),
		},
	}
	setActor(&in, &d.caller)
	if failed {
		in.Outcome, in.Error = storage.OutcomeError, reason
	}
	activity.Record(in)
}
