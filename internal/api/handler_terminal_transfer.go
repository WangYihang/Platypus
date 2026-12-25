package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/zmodem"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// File transfer with sz and rz in a terminal. The server speaks
// ZMODEM with the program on the host and checks, limits and records each
// file as the file routes do; the browser only gets an offer and bytes.
// See docs/design/terminal-transfers.md.

const (
	// uploadChunk is how much of a file the browser is asked for at a
	// time, uploadAhead how many chunks may be under way. rz gives up when
	// nothing comes for 10 s, so a chunk must be small enough for a slow
	// browser.
	uploadChunk = 32 << 10
	uploadAhead = 16
	// termReadLimit is the largest message taken from a browser: a chunk,
	// or the names of maxTransferFiles files.
	termReadLimit = 512 << 10
	// downloadChunk is the size of the messages of a download. A slow
	// browser blocks the write, which holds back the host.
	downloadChunk = 32 << 10
	// maxTransferFiles bounds one run of sz or rz: each file has rows of
	// its own.
	maxTransferFiles = 1000
	// maxFileName is in bytes, the limit of common file systems.
	maxFileName = 255
	// heldOutput is how long the start of a header may be kept back.
	heldOutput = 50 * time.Millisecond
	// maxTyped is how much input is kept while it is not clear whether a
	// transfer starts.
	maxTyped = 64 << 10
	// largeFile is the size from which the browser warns, and asks for
	// each file: LARGE in terminal/TransferPanel.tsx.
	largeFile = 1 << 30
	// grownFile is how much a file, such as a log, may grow meanwhile.
	grownFile = 16 << 20
	ctrlC     = 0x03
)

var (
	errTerminalClosed = errors.New("the terminal was closed")
	errHostBlocked    = errors.New("the host stopped reading")
)

// Variables so that tests need not wait.
var (
	// userDecides is how long a file offer or picker stays open.
	userDecides = 5 * time.Minute
	// browserAnswers bounds the wait for a chunk of an upload.
	browserAnswers = 30 * time.Second
	// hostReads is how long the host may leave what a transfer sends
	// unread. More is sent only as it acknowledges, so it has room.
	hostReads = 10 * time.Second
)

// TerminalOption adds something to the terminal route.
type TerminalOption func(*FileArchiveDeps)

// WithTerminalTransfers lets terminals transfer files with sz and rz. deps
// are those of the file routes, so that the transfers show in the same
// lists. Without it their bytes pass through like any output.
func WithTerminalTransfers(deps FileArchiveDeps) TerminalOption {
	return func(d *FileArchiveDeps) { *d = deps }
}

// terminalTransfers is what opts give the terminals, nil without transfers.
func terminalTransfers(ops *operations.Service, opts []TerminalOption) *FileArchiveDeps {
	if len(opts) == 0 {
		return nil
	}
	var deps FileArchiveDeps
	for _, o := range opts {
		o(&deps)
	}
	if deps.IDGenerator == nil {
		deps.IDGenerator = uuid.NewString
	}
	deps.ops = ops
	return &deps
}

// transferMessage is the JSON of a transfer frame, both ways.
//
//	server: offer {name, size}        save this file?
//	        file {name, size}         its bytes follow
//	        saved                     the file is complete
//	        pick                      choose files for the host
//	        read {file, offset, size} send this part
//	        end {error}               the transfer is over
//	browser: accept, files {files}, cancel
//
// offer and pick have an id, which their answer repeats. cancel has that of
// the last question the browser got.
type transferMessage struct {
	Type   string         `json:"type"`
	ID     int            `json:"id,omitempty"`
	Name   string         `json:"name,omitempty"`
	Size   int64          `json:"size,omitempty"` // -1: unknown
	File   int            `json:"file,omitempty"`
	Offset int64          `json:"offset,omitempty"`
	Files  []transferFile `json:"files,omitempty"`
	Error  string         `json:"error,omitempty"`
}

type transferFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// terminalBridge moves the output of one terminal to the browser and runs
// the transfers in it.
type terminalBridge struct {
	ctx    context.Context
	stop   context.CancelCauseFunc // ends run
	stream io.WriteCloser
	output <-chan []byte
	toWS   func(op byte, payload []byte) error
	rec    *recording.Session
	// shared gives the output to guests too, in the same order: showing is held
	// for each piece. Nil in tests of the transfers.
	shared  *sharedTerminal
	showing sync.Mutex
	deps    *FileArchiveDeps
	caller  *operations.Caller
	host    operations.HostTarget

	writeMu sync.Mutex  // one frame at a time to stream
	reading atomic.Bool // the input pump waits for the browser

	questions int // asked so far

	mu     sync.Mutex
	active *terminalTransfer // nil: input goes to the shell
	// paused: a start header was not from sz or rz. No other is believed
	// until the user enters a line, which may start one.
	paused bool
	// line is what the user typed since Enter. A probe that nobody answers
	// is removed with Ctrl+U, which takes this with it.
	line typedLine
}

// typedLine is an unfinished line as far as its keys tell: after another
// key than a character (Tab, an arrow) it is unknown, and empty.
type typedLine struct {
	text    []byte
	unknown bool
}

func (l *typedLine) add(p []byte) {
	if i := bytes.LastIndexAny(p, "\r\n\x03\x15"); i >= 0 { // Enter, Ctrl+C, Ctrl+U
		*l, p = typedLine{}, p[i+1:]
	}
	control := bytes.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f })
	if l.unknown = l.unknown || control || len(l.text)+len(p) > maxTyped; l.unknown {
		l.text = nil
		return
	}
	l.text = append(l.text, p...)
}

// send writes one frame to the agent.
func (b *terminalBridge) send(f *v2pb.ProcessFrame) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return link.WriteFrame(b.stream, f)
}

func (b *terminalBridge) typeIn(p []byte) error {
	return b.send(&v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdin{Stdin: p}})
}

// Write types p into the terminal (zmodem.Link). A host that does not read
// it loses the terminal: nothing else ends a write that is under way.
func (b *terminalBridge) Write(p []byte) (int, error) {
	timeout := time.AfterFunc(hostReads, func() {
		b.stop(errHostBlocked)
		_ = b.stream.Close()
	})
	err := b.typeIn(p)
	if !timeout.Stop() {
		return 0, errHostBlocked
	}
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// Next returns the next output (zmodem.Link).
func (b *terminalBridge) Next(ctx context.Context) ([]byte, error) {
	select {
	case p, ok := <-b.output:
		if !ok {
			return nil, errTerminalClosed
		}
		return p, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// show puts output into the browser's terminal and the recording.
func (b *terminalBridge) show(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	b.showing.Lock()
	defer b.showing.Unlock()
	b.rec.WriteOutput(p)
	if b.shared != nil {
		b.shared.guests.Output(p)
	}
	return b.toWS(termOpcodeInput, p)
}

// notice shows a line of the server itself, in place of what sz or rz left
// on the line.
func (b *terminalBridge) notice(format string, args ...any) {
	_ = b.show(fmt.Appendf(nil, "\r\x1b[K[%s]\r\n", fmt.Sprintf(format, args...)))
}

// run is the stream → WS pump. It ends when the shell or the browser does.
func (b *terminalBridge) run(stream io.Reader) error {
	output, done := make(chan []byte), make(chan struct{})
	defer close(done)
	b.output = output
	var readErr error
	go func() {
		defer close(output)
		readErr = log.Guard("terminal output", func() error { return readProcessOutput(stream, output, done) })
	}()

	var det zmodem.Detector
	for {
		var held <-chan time.Time
		if det.Holding() {
			held = time.After(heldOutput)
		}
		select {
		case p, ok := <-output:
			if !ok {
				_ = b.show(det.Flush())
				return b.ended(readErr)
			}
			if b.showOrTransfer(&det, p) != nil {
				return nil // the browser is gone
			}
		case <-held:
			if b.show(det.Flush()) != nil {
				return nil
			}
		case <-b.ctx.Done():
			return b.ended(nil)
		}
	}
}

// ended is why the terminal ends, nil when the browser is gone. Stopping
// the bridge also closes the stream, so readErr counts only without it.
func (b *terminalBridge) ended(readErr error) error {
	switch err := context.Cause(b.ctx); {
	case err == nil:
		return readErr
	case errors.Is(err, context.Canceled):
		return nil
	default:
		return err
	}
}

// showOrTransfer shows output and runs the transfers that start in it.
func (b *terminalBridge) showOrTransfer(det *zmodem.Detector, p []byte) error {
	for b.deps != nil && !b.isPaused() {
		show, kind, rest := det.Feed(p)
		if err := b.show(show); err != nil || kind == zmodem.None {
			return err
		}
		start := det.Start()
		after, ran := b.transfer(kind, rest)
		if !ran {
			// Not to the detector again, which would find the same header.
			return b.show(append(bytes.Clone(start), after...))
		}
		p = after
	}
	return b.show(append(det.Flush(), p...))
}

func (b *terminalBridge) isPaused() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.paused
}

// readProcessOutput passes the output of the agent's process on until it
// exits, which is a shellExit. An end without that is a linkLostError.
func readProcessOutput(stream io.Reader, output chan<- []byte, done <-chan struct{}) error {
	for {
		var f v2pb.ProcessFrame
		if err := link.ReadFrame(stream, &f); err != nil {
			return &linkLostError{err}
		}
		var p []byte
		switch v := f.Payload.(type) {
		case *v2pb.ProcessFrame_Stdout:
			p = v.Stdout
		case *v2pb.ProcessFrame_Stderr:
			p = v.Stderr
		case *v2pb.ProcessFrame_Exit:
			return &shellExit{code: v.Exit.GetCode()}
		}
		select {
		case output <- p:
		case <-done:
			return nil
		}
	}
}

// input takes what the user typed. During a transfer it goes nowhere:
// Ctrl+C ends the transfer. Until sz or rz has answered it is kept, for
// whatever program is there. name is who typed it.
func (b *terminalBridge) input(name string, p []byte) error {
	b.mu.Lock()
	if t := b.active; t != nil {
		defer b.mu.Unlock()
		if !t.confirmed {
			t.typed = append(t.typed, p...)
		}
		if bytes.IndexByte(p, ctrlC) >= 0 || len(t.typed) > maxTyped {
			t.cancel()
		}
		return nil
	}
	if bytes.ContainsAny(p, "\r\n") {
		b.paused = false
	}
	b.line.add(p)
	b.mu.Unlock()
	b.rec.WriteInput(name, p)
	return b.typeIn(p)
}

func (b *terminalBridge) transferring() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active != nil
}

// fromBrowser takes a transfer frame. Without a transfer it is ignored.
func (b *terminalBridge) fromBrowser(op byte, payload []byte) {
	b.mu.Lock()
	t := b.active
	b.mu.Unlock()
	if t == nil {
		return
	}
	if op == termOpcodeFileData {
		select {
		case t.data <- payload:
		default: // more than was asked for
			t.cancel()
		}
		return
	}
	var m transferMessage
	if err := json.Unmarshal(payload, &m); err != nil || m.Type == "cancel" {
		if err != nil || m.ID == 0 || m.ID >= t.firstID { // else for an earlier transfer
			t.cancel()
		}
		return
	}
	// The newest answer counts: one that was not taken yet is to another
	// question. Only this goroutine sends, so there is room after it.
	select {
	case <-t.answers:
	default:
	}
	t.answers <- m
}

// terminalTransfer is one run of sz or rz.
type terminalTransfer struct {
	*terminalBridge
	ctx     context.Context
	cancel  context.CancelFunc
	end     context.CancelCauseFunc // cancel with a reason
	kind    zmodem.Kind
	answers chan transferMessage
	data    chan []byte
	hostID  string
	firstID int  // of its questions
	started int  // files so far
	asked   bool // the user agreed
	watched bool // see authorize

	// Under mu of the bridge.
	confirmed bool   // sz or rz is really there
	typed     []byte // before that
}

// confirm notes that sz or rz answered. What was typed meanwhile is not for
// it, and the shell would run it at some later time: it is dropped.
func (t *terminalTransfer) confirm() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.confirmed, t.typed, t.line = true, nil, typedLine{}
}

// passOn gives the kept input to the program that was there all along, after
// the line that the probe took away if it was cleared, and ends t.
func (t *terminalTransfer) passOn(cleared bool) {
	t.mu.Lock()
	t.paused = true
	line := bytes.Clone(t.line.text)
	t.mu.Unlock()
	if cleared && len(line) > 0 {
		_, _ = t.Write(line) // it is in the recording already
	}
	for {
		t.mu.Lock()
		p := t.typed
		t.typed = nil
		if len(p) == 0 {
			t.active = nil
		}
		if bytes.ContainsAny(p, "\r\n") {
			t.paused = false
		}
		t.line.add(p)
		t.mu.Unlock()
		if len(p) == 0 {
			return
		}
		t.rec.WriteInput(t.caller.Username, p) // only the owner types into a transfer
		_, _ = t.Write(p)
	}
}

// transfer runs a transfer to its end and returns the output that follows.
// ran is false when neither sz nor rz answered.
func (b *terminalBridge) transfer(kind zmodem.Kind, rest []byte) (after []byte, ran bool) {
	ctx, end := context.WithCancelCause(b.ctx)
	cancel := func() { end(nil) }
	defer cancel()
	t := &terminalTransfer{
		terminalBridge: b, ctx: ctx, cancel: cancel, end: end, kind: kind, firstID: b.questions + 1,
		answers: make(chan transferMessage, 1), data: make(chan []byte, uploadAhead),
	}
	b.mu.Lock()
	b.active = t
	b.mu.Unlock()

	var err error
	if kind == zmodem.HostSends {
		after, err = zmodem.Receive(ctx, b, rest, t.receive)
	} else {
		after, err = zmodem.Send(ctx, b, rest, t.pick)
	}
	if !t.confirmed { // only this goroutine sets it
		t.passOn(err != nil) // then the line was cleared
		return after, false
	}
	defer func() {
		b.mu.Lock()
		b.active = nil
		b.mu.Unlock()
	}()
	last := transferMessage{Type: "end"}
	if err != nil {
		last.Error = t.reason(err)
		b.notice("%s", last.Error)
	}
	_ = t.tell(last)
	return after, true
}

// reason says why a transfer ended.
func (t *terminalTransfer) reason(err error) string {
	switch {
	case operations.KindOf(err) == apierror.CodeForbidden && t.kind == zmodem.HostSends:
		return "download refused: needs the permission files:read"
	case operations.KindOf(err) == apierror.CodeForbidden:
		return "upload refused: needs the permission files:write"
	case errors.Is(err, errHostBlocked):
	case operations.AccessEnded(t.ctx):
		return "file transfer ended: " + operations.ErrAccessEnded.Error()
	case t.ctx.Err() != nil, errors.Is(err, context.Canceled):
		return "file transfer canceled"
	}
	return "file transfer failed: " + err.Error()
}

func (t *terminalTransfer) tell(m transferMessage) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return t.toWS(termOpcodeTransfer, b)
}

// authorize asks for the permission of the file manager. It is asked for
// each file: a run and its question may take long. From the first time on
// it is also checked meanwhile, and t ends once it is gone; the terminal
// itself only needs hosts:exec.
func (t *terminalTransfer) authorize(op *operations.Op[operations.HostFilesRequest, operations.HostFiles]) error {
	files, err := op.Do(t.ctx, t.caller, &operations.HostFilesRequest{HostTarget: t.host})
	if err != nil {
		return err
	}
	t.hostID = files.Host.ID
	if !t.watched {
		t.watched = true
		deps := t.deps.on(files)
		t.deps = &deps
		access, _ := files.WatchAccess(t.ctx) // stops with t.ctx
		context.AfterFunc(access, func() {
			if operations.AccessEnded(access) {
				t.end(operations.ErrAccessEnded)
			}
		})
	}
	return nil
}

// ask sends a question and waits for the user.
func (t *terminalTransfer) ask(ctx context.Context, m transferMessage, want string) (transferMessage, error) {
	t.questions++
	m.ID = t.questions
	if err := t.tell(m); err != nil {
		return m, err
	}
	timeout := time.NewTimer(userDecides)
	defer timeout.Stop()
	for {
		select {
		case a := <-t.answers:
			if a.Type == want && a.ID == m.ID {
				return a, nil
			}
		case <-timeout.C:
			return m, errors.New("nobody answered")
		case <-ctx.Done():
			return m, ctx.Err()
		}
	}
}

// receive decides on a file that sz offers.
func (t *terminalTransfer) receive(ctx context.Context, f zmodem.File) (zmodem.Sink, error) {
	t.confirm()
	if err := t.authorize(t.deps.ops.FsDownload); err != nil {
		return nil, err
	}
	if t.started++; t.started > maxTransferFiles {
		return nil, fmt.Errorf("more than %d files", maxTransferFiles)
	}
	name := safeFileName(f.Name, `<>:"|?*`)
	if f.Size > zmodem.MaxSize {
		t.notice("%s: too large for sz, use the file manager", name)
		return nil, zmodem.ErrSkip
	}
	if !t.asked || f.Size >= largeFile {
		if _, err := t.ask(ctx, transferMessage{Type: "offer", Name: name, Size: f.Size}, "accept"); err != nil {
			return nil, err
		}
		t.asked = true
		if err := t.authorize(t.deps.ops.FsDownload); err != nil {
			return nil, err
		}
	}
	if err := t.tell(transferMessage{Type: "file", Name: name, Size: f.Size}); err != nil {
		return nil, err
	}
	return &terminalDownload{t: t, size: f.Size, row: t.begin(storage.TransferDirectionDownload, name, f.Size)}, nil
}

// terminalDownload is one file from the host to the browser.
type terminalDownload struct {
	t    *terminalTransfer
	row  *transferRow
	size int64 // as announced, -1 when unknown
	got  int64
	buf  []byte
}

// maxDownload is how much is taken of a file announced with size. The user
// agreed to that size, and was warned of a large one.
func maxDownload(size int64) int64 {
	switch {
	case size < 0:
		return largeFile
	case size < largeFile:
		return min(size+grownFile, largeFile)
	}
	return min(size+grownFile, zmodem.MaxSize)
}

func (d *terminalDownload) Write(p []byte) (int, error) {
	if d.got += int64(len(p)); d.got > maxDownload(d.size) {
		return 0, errors.New("the file is larger than announced")
	}
	d.buf = append(d.buf, p...)
	if len(d.buf) < downloadChunk {
		return len(p), nil
	}
	return len(p), d.flush()
}

func (d *terminalDownload) flush() error {
	if len(d.buf) == 0 {
		return nil
	}
	err := d.t.toWS(termOpcodeFileData, d.buf)
	d.row.moved(len(d.buf))
	d.buf = d.buf[:0]
	return err
}

func (d *terminalDownload) Close(err error) error {
	if err == nil && d.got < d.size {
		err = errors.New("the file is shorter than announced")
	}
	if err == nil {
		err = d.flush()
	}
	if err == nil {
		err = d.t.tell(transferMessage{Type: "saved"})
	}
	d.row.finish(err)
	return err
}

// pick asks the user for the files that rz waits for.
func (t *terminalTransfer) pick(ctx context.Context) ([]zmodem.Source, error) {
	t.confirm()
	if err := t.authorize(t.deps.ops.FsUpload); err != nil {
		return nil, err
	}
	a, err := t.ask(ctx, transferMessage{Type: "pick"}, "files")
	if err != nil {
		return nil, err
	}
	if len(a.Files) == 0 {
		return nil, context.Canceled
	}
	if len(a.Files) > maxTransferFiles {
		return nil, fmt.Errorf("more than %d files", maxTransferFiles)
	}
	sources := make([]zmodem.Source, 0, len(a.Files))
	for i, f := range a.Files {
		name := safeFileName(f.Name, "")
		if f.Size < 0 || f.Size > zmodem.MaxSize {
			return nil, fmt.Errorf("%s is too large for rz, use the file manager", name)
		}
		sources = append(sources, &terminalUpload{t: t, index: i, file: zmodem.File{Name: name, Size: f.Size}})
	}
	return sources, nil
}

// terminalUpload is one file from the browser to the host.
type terminalUpload struct {
	t     *terminalTransfer
	index int
	file  zmodem.File
	row   *transferRow // nil until its turn
	asked int64        // requested from the browser
	got   int64
	buf   []byte
}

// Open is the first check after the user's answer.
func (u *terminalUpload) Open() (zmodem.File, error) {
	if err := u.t.authorize(u.t.deps.ops.FsUpload); err != nil {
		return u.file, err
	}
	u.row = u.t.begin(storage.TransferDirectionUpload, u.file.Name, u.file.Size)
	return u.file, nil
}

func (u *terminalUpload) Read(p []byte) (int, error) {
	if len(u.buf) == 0 {
		if err := u.fill(); err != nil {
			return 0, err
		}
	}
	n := copy(p, u.buf)
	u.buf = u.buf[n:]
	u.row.moved(n)
	return n, nil
}

// fill asks for the next parts of the file and waits for one.
func (u *terminalUpload) fill() error {
	for u.asked < u.file.Size && u.asked-u.got < uploadAhead*uploadChunk {
		n := min(u.file.Size-u.asked, uploadChunk)
		if err := u.t.tell(transferMessage{Type: "read", File: u.index, Offset: u.asked, Size: n}); err != nil {
			return err
		}
		u.asked += n
	}
	timeout := time.NewTimer(browserAnswers)
	defer timeout.Stop()
	select {
	case u.buf = <-u.t.data:
		if want := min(u.file.Size-u.got, uploadChunk); int64(len(u.buf)) != want || want == 0 {
			return errors.New("the file changed while it was read")
		}
		u.got += int64(len(u.buf))
		return nil
	case <-timeout.C:
		return errors.New("the browser stopped answering")
	case <-u.t.ctx.Done():
		return u.t.ctx.Err()
	}
}

func (u *terminalUpload) Done(err error) {
	if u.row == nil {
		return // its turn never came
	}
	if errors.Is(err, zmodem.ErrSkip) {
		err = errors.New("kept the file that exists; rz -y overwrites it")
		u.t.notice("%s: %v", u.file.Name, err)
	}
	u.row.finish(err)
}

// transferRow is the file_transfers row of one file.
type transferRow struct {
	t         *terminalTransfer
	ft        *storage.FileTransfer
	name      string
	savedAt   time.Time
	savedSize int64
}

func (t *terminalTransfer) begin(direction, name string, size int64) *transferRow {
	r := &transferRow{t: t, name: name, savedAt: time.Now(), ft: &storage.FileTransfer{
		ID: t.deps.IDGenerator(), ProjectID: t.host.Project, HostID: t.hostID, UserID: t.caller.UserID,
		Direction: direction, Kind: storage.TransferKindFile, PathsJSON: operations.TransferPath(name),
		Status: storage.TransferStatusRunning, TotalBytes: max(size, 0), StartedAt: time.Now().UTC(),
	}}
	if err := t.deps.Recorder.Create(t.ctx, r.ft); err != nil {
		log.Warn("file_transfer create (terminal): %v", err)
	}
	t.deps.Cancels.Register(r.ft.ID, t.cancel)
	broadcastTransfer(*t.deps, r.ft, []string{name})
	return r
}

// moved counts n more bytes, and saves the count now and then.
func (r *transferRow) moved(n int) {
	ft := r.ft
	ft.BytesTransferred += int64(n)
	ft.WireBytes = ft.BytesTransferred
	if ft.BytesTransferred-r.savedSize < progressFlushBytes && time.Since(r.savedAt) < progressFlushInterval {
		return
	}
	r.savedSize, r.savedAt = ft.BytesTransferred, time.Now()
	_ = r.t.deps.Recorder.UpdateProgress(r.t.ctx, ft.ID, ft.BytesTransferred, ft.WireBytes, ft.TotalBytes)
	broadcastTransfer(*r.t.deps, ft, []string{r.name})
}

// finish writes the outcome: the row, the activity row and the line in the
// terminal, which is all a recording keeps of a file.
func (r *transferRow) finish(err error) {
	r.t.deps.Cancels.Unregister(r.ft.ID)
	action, done := "download.file", "downloaded"
	if r.ft.Direction == storage.TransferDirectionUpload {
		action, done = "upload.file", "uploaded"
	}
	status, msg := storage.TransferStatusDone, ""
	switch {
	case err != nil && operations.AccessEnded(r.t.ctx):
		status, msg = storage.TransferStatusCanceled, operations.ErrAccessEnded.Error()
	case errors.Is(err, errTerminalClosed):
		status, msg = storage.TransferStatusCanceled, errTerminalClosed.Error()
	case errors.Is(err, errHostBlocked):
		status, msg = storage.TransferStatusFailed, err.Error()
	case err != nil:
		status, msg = statusFromCtx(r.t.ctx, storage.TransferStatusFailed), err.Error()
	default:
		r.t.notice("%s, %s: %s", r.name, fileSize(r.ft.BytesTransferred), done)
	}
	finalizeFile(*r.t.deps, r.ft, action, status, r.ft.BytesTransferred, msg, r.name, map[string]any{"origin": "terminal"})
}

// safeFileName makes a name from the other side one to show and to save:
// without a path, control or invisible formatting characters or those in
// reserved.
func safeFileName(name, reserved string) string {
	name = path.Base(strings.ReplaceAll(strings.ToValidUTF8(name, "_"), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || strings.ContainsRune(reserved, r) {
			return '_'
		}
		return r
	}, name)
	if strings.Trim(name, "./ ") == "" {
		return "file"
	}
	if ext := path.Ext(name); len(name) > maxFileName && len(ext) < 32 {
		return cutString(name, maxFileName-len(ext)) + ext
	}
	return cutString(name, maxFileName)
}

// cutString is the longest prefix of s of at most n bytes, in whole
// characters.
func cutString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// fileSize is n for people, as the web UI writes it.
func fileSize(n int64) string {
	v, unit := float64(n), 0
	units := []string{"B", "KiB", "MiB", "GiB"}
	for v >= 1024 && unit < len(units)-1 {
		v /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[unit])
}

// newTerminalBridge returns the bridge of one terminal, which ends with
// shellCtx. ctx is that of ws. deps is nil when transfers are off.
func newTerminalBridge(ctx, shellCtx context.Context, ws *websocket.Conn, stream io.WriteCloser, term *operations.Terminal, caller *operations.Caller, deps *FileArchiveDeps, rec *recording.Session) *terminalBridge {
	if deps != nil {
		own := deps.by(caller)
		deps = &own
	}
	var wsMu sync.Mutex
	runCtx, stop := context.WithCancelCause(shellCtx)
	return &terminalBridge{
		ctx: runCtx, stop: stop, stream: stream, rec: rec, deps: deps, caller: caller,
		host: operations.HostTarget{Project: term.Host.ProjectID, AgentID: term.Host.AgentID},
		// toWS serialises the single browser-facing write stream.
		toWS: func(op byte, payload []byte) error {
			wsMu.Lock()
			defer wsMu.Unlock()
			// With ctx: ending a write drops the connection.
			if err := ws.Write(ctx, websocket.MessageBinary, append([]byte{op}, payload...)); err != nil {
				return fmt.Errorf("%w: %w", errTerminalClosed, err)
			}
			return nil
		},
	}
}
