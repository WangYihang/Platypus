package operations

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/rdp"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/rfb"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Remote desktops (docs/design/remote-desktop.md). A desktop is one WebSocket of a
// browser and one connection of the agent to a port of its own host.

// The protocols of a desktop.
const (
	DesktopVNC = "vnc"
	DesktopRDP = "rdp"
)

// maxUserDesktops is how many a user may have open on this replica.
const maxUserDesktops = 10

// Reasons why a desktop ended, beside those of a tunnel. DesktopFailed,
// DesktopRefused and DesktopClosed come with what the desktop said, DesktopCertificate with "new" or
// "changed", ":" and the SHA-256.
const (
	DesktopUnreachable = "desktop_unreachable" // nothing answers at the port
	DesktopFailed      = "desktop_failed"      // it said something that is not understood
	DesktopRefused     = "desktop_refused"     // a wrong password, for example
	DesktopClosed      = "desktop_closed"      // by the desktop, no failure
	DesktopUnrecorded  = "desktop_unrecorded"  // its recording cannot begin
	DesktopMistold     = "recording_changed"   // the user was told something else about it
	DesktopCertificate = "desktop_certificate" // nobody accepted the one that it has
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

// desktopSession is a browser at a desktop, in either protocol.
type desktopSession interface {
	Handshake() (rfb.Screen, error)
	Record(r rfb.Recorder)
	Run() error
	StopClipboard()
	Unicode() bool
	// For guests: a full picture, who may act, and what they do.
	AskFull() error
	LetGuest(may bool, r rfb.Input) error
	Guest(p []byte) error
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
	session   atomic.Pointer[desktopSession]
	recorded  bool   // decided when it was opened
	told      string // what the page said of that: "true", "false" or nothing
	recording string // its id, once it began
	client    string // the name of the connection for the desktop, see DropDesktop
	accepts   string // the certificate that the user accepts, or ""
	// certificate is the one that the desktop has.
	certificate atomic.Pointer[desktopCertificate]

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
			(*s).StopClipboard()
		}
		return nil
	}
	access.now = d.poke
	return access
}

// Answers waits until the agent has answered, and says whether it did. Of a link
// that another replica holds it cannot tell, and says yes.
func (d *Desktop) Answers() bool {
	if d.sess.Remote() {
		return true
	}
	_, err := d.sess.Ping()
	return err == nil
}

// DesktopEnd is an end that is not the browser's. Text is for the user.
type DesktopEnd struct{ Reason, Text string }

func (e *DesktopEnd) Error() string {
	if e.Text == "" {
		return e.Reason
	}
	return e.Reason + ": " + e.Text
}

// Serve shows the desktop to browser, and to its guests, until either ends, or
// ctx, which comes from WatchAccess. The error is nil if the browser left, or a *DesktopEnd.
func (d *Desktop) Serve(ctx context.Context, browser io.ReadWriter, to Guests) error {
	if d.told != "" && d.told != strconv.FormatBool(d.recorded) {
		return &DesktopEnd{Reason: DesktopMistold}
	}
	defer d.ds.tunnels.watch(d.poke)()
	conn, _, err := forward.Open(link.EndlessStream(ctx), core.Streams(d.sess, authz.AsAgent()), "127.0.0.1", d.port, forward.Grant{ThisHost: true}, "desktop-"+d.agentID)
	if err != nil {
		return d.end(err, err)
	}
	defer func() { _ = conn.Close() }()
	host := &desktopConn{Conn: conn, d: d}
	s := d.newSession(browser, host)
	d.session.Store(&s)
	d.poke.ask() // what changed since it was opened had nobody to tell
	screen, err := s.Handshake()
	if err != nil {
		return d.end(err, host.ended())
	}
	over, err := d.record(ctx, s, screen, to)
	if err != nil {
		return d.end(err, host.ended())
	}
	err, ended := runToTheEnd(s, host, over)
	return d.end(err, ended)
}

// runToTheEnd runs s and calls over with how that ended, also when it panics:
// the shutdown waits for a recording until then. ended is how the host ended
// before that closed the connection to it.
func runToTheEnd(s interface{ Run() error }, host hostEnd, over func(error)) (err, ended error) { //nolint:staticcheck,revive // two ends, neither is the error of this function
	err = errCrashed
	defer func() {
		_ = host.Close() // before over, as the input of a guest may wait for it
		over(err)
	}()
	err = s.Run()
	return err, host.ended()
}

type hostEnd interface {
	io.Closer
	ended() error
}

// errCrashed is how a session ended that did not return.
var errCrashed = errors.New("the server had an error")

func (d *Desktop) newSession(browser io.ReadWriter, host io.ReadWriteCloser) desktopSession {
	if d.protocol == DesktopRDP {
		return rdp.NewSession(browser, host, d.client, d.checkCertificate)
	}
	return rfb.NewSession(browser, host, d.clipboard)
}

type desktopCertificate struct {
	sum      string // SHA-256
	accepted bool   // now, not earlier
	before   string // the one that was accepted earlier, if it is another
}

// checkCertificate lets only the certificate pass that was accepted for this
// desktop, earlier or now: a program that took the port would have another.
func (d *Desktop) checkCertificate(ctx context.Context, c *x509.Certificate) error {
	hash := sha256.Sum256(c.Raw)
	sum := hex.EncodeToString(hash[:])
	known, err := d.ds.db.Hosts().DesktopCertificate(ctx, d.Host.ID, d.port)
	seen := desktopCertificate{sum: sum}
	if known != sum {
		seen.before = known
	}
	if err == nil && known != sum && d.accepts == sum {
		seen.accepted = true
		known, err = sum, d.ds.db.Hosts().AcceptDesktopCertificate(ctx, d.Host.ID, d.port, sum)
	}
	d.certificate.Store(&seen)
	switch {
	case err != nil:
		log.L.Error("desktop_certificate", "agent_id", d.agentID, "error", err.Error())
		return &DesktopEnd{DesktopFailed, "the certificate that was accepted cannot be read"}
	case known == sum:
		return nil
	case known == "":
		return &DesktopEnd{DesktopCertificate, "new:" + sum}
	}
	return &DesktopEnd{DesktopCertificate, "changed:" + sum}
}

// record has the session read along after its sign-in, for a recording if there
// is one and for guests. over follows the session.
func (d *Desktop) record(ctx context.Context, s desktopSession, screen rfb.Screen, to Guests) (over func(error), err error) {
	var rec *recording.DesktopSession
	if d.recorded {
		rec, err = d.ds.recs.BeginDesktop(ctx, recording.BeginInput{
			ProjectID: d.Host.ProjectID, HostID: d.Host.ID, AgentID: d.Host.AgentID, UserID: d.caller.UserID,
			Shell: desktopPort(d.protocol, d.port), Cols: uint32(screen.Width), Rows: uint32(screen.Height), //nolint:gosec // G115: from 16 bits
		})
		if err != nil {
			return nil, &unrecordedError{err}
		}
		d.recording = rec.ID
	}
	unshare := d.openToGuests(s, rec, screen, to)
	return func(err error) {
		unshare()
		if rec == nil {
			return
		}
		failure := ""
		if bad, ok := errors.AsType[*rfb.Error](err); ok {
			failure = bad.Error()
		} else if errors.Is(err, errCrashed) {
			failure = err.Error()
		}
		rec.Finish(failure)
	}, nil
}

// unrecordedError is a recording that cannot begin.
type unrecordedError struct{ error }

// end says why it is over. host is how the connection to the desktop ended, or
// nil if it was the browser that left.
func (d *Desktop) end(err, host error) error {
	var bad *rfb.Error
	var unrecorded *unrecordedError
	var refusal *forward.Refusal
	var ended *DesktopEnd
	var refused *rdp.Refusal
	var over *rdp.End
	switch {
	case errors.As(err, &ended):
		return ended
	case errors.As(err, &refused):
		return &DesktopEnd{DesktopRefused, refused.Why}
	case errors.As(err, &over):
		return &DesktopEnd{DesktopClosed, over.Why}
	case errors.As(err, &unrecorded):
		log.L.Error("desktop_unrecorded", "agent_id", d.agentID, "error", err.Error())
		return &DesktopEnd{DesktopUnrecorded, "the recording cannot be written"}
	case errors.As(err, &bad):
		return &DesktopEnd{DesktopFailed, bad.Error()}
	case errors.Is(err, rfb.ErrRefused):
		return &DesktopEnd{DesktopRefused, strings.TrimPrefix(err.Error(), rfb.ErrRefused.Error()+": ")}
	case errors.As(err, &refusal):
		return &DesktopEnd{DesktopUnreachable, refusal.Message}
	case host == nil:
		return nil
	case !errors.Is(host, io.EOF) && d.gone():
		return &DesktopEnd{TunnelLinkLost, ""}
	}
	return &DesktopEnd{DesktopClosed, ""}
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
	meta := map[string]any{
		"protocol": d.protocol, "port": d.port, "reason": reason, "recorded": d.recorded, "recording_id": d.recording,
		"bytes_from_host": d.fromHost.Load(), "bytes_to_host": d.toHost.Load(),
	}
	if c := d.certificate.Load(); c != nil {
		meta["certificate"], meta["certificate_accepted"] = c.sum, c.accepted
		if c.before != "" {
			meta["certificate_before"] = c.before
		}
	}
	in := activity.Input{
		ProjectID: &d.Host.ProjectID, Category: storage.CategorySession, Action: "desktop.close", Outcome: storage.OutcomeSuccess,
		TargetType: "agent", TargetID: d.Host.AgentID, TargetLabel: d.Host.Hostname, DurationMs: &dur, At: time.Now().UTC(),
		Meta: meta,
	}
	setActor(&in, &d.caller)
	if failed {
		in.Outcome, in.Error = storage.OutcomeError, reason
	}
	activity.Record(in)
}
