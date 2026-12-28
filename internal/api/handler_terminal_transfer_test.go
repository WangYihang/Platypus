package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// hostStep is what the host prints once it was typed something that
// contains after.
type hostStep struct{ after, print string }

const zAbort = "\x18\x18\x18\x18\x18"

// What sz 0.12.21 prints for "sz hello.txt" (hello\n).
var (
	szOffer = []hostStep{
		{"", "$ rz\r**\x18B00000000000000\r\x8a\x11"},
		{"**\x18B01", "*\x18C\x04\x00\x00\x00\x00\xddQ\xa23hello.txt\x006 0 100644 0 1 6\x00\x18k^\x8f\xb9\x8d\x11"},
	}
	szSends = append(szOffer[:2:2],
		hostStep{"**\x18B09", "*\x18C\n\x00\x00\x00\x00\xbc\xef\x92\x8chello\n\x18h\x1f\x1c3\xaa*\x18C\x0b\x06\x00\x00\x00\xd0\x99\x99\x94"},
		hostStep{"**\x18B01", "\r**\x18B0800000000022d\r\x8a"},
		hostStep{"**\x18B08", "OO$ "})
	// rz: waiting, free space, "send from 0", complete, goodbye.
	rzWaits = []hostStep{
		{"", "$ rz waiting to receive.**\x18B0100000023be50\r\x8a\x11"},
		{"**\x18B11", "**\x18B03ffffffff771d\r\x8a"},
	}
	rzTakes = append(rzWaits[:2:2],
		hostStep{"up.txt", "**\x18B0900000000a87c\r\x8a\x11"},
		hostStep{"**\x18B0b", "**\x18B0100000023be50\r\x8a\x11"},
		hostStep{"**\x18B08", "**\x18B0800000000022d\r\x8a$ "})
)

type transferTerminal struct {
	*agentRouteFixture
	ws       *websocket.Conn
	recorder *FakeTransferRecorder
	audit    *activity.Recorder
	typed    chan string // all the host got, once the terminal closed
	casts    string
	shown    strings.Builder
	hub      *share.Hub
	revoke   func(keep ...string) // takes all permissions but these away
}

// openTransferTerminal opens a terminal on a host that follows steps, as a
// user with perms besides hosts:exec, or as an admin without any.
func openTransferTerminal(t *testing.T, steps []hostStep, perms ...string) *transferTerminal {
	t.Helper()
	return openTransferTerminalOn(t, newAgentRouteFixture(t, "agent-zmodem"), steps, perms...)
}

func openTransferTerminalOn(t *testing.T, f *agentRouteFixture, steps []hostStep, perms ...string) *transferTerminal {
	t.Helper()
	casts := t.TempDir()
	// The recording is stored after the socket closed.
	t.Cleanup(func() {
		for range 250 {
			var open int
			if err := f.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM terminal_recordings WHERE status = ?`, storage.RecordingStatusRecording).Scan(&open); err != nil || open == 0 {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	tt := openRecordedTerminal(t, f, recording.New(f.DB, casts, true), steps, perms...)
	tt.casts = casts
	return tt
}

func openRecordedTerminal(t *testing.T, f *agentRouteFixture, rec *recording.Manager, steps []hostStep, perms ...string) *transferTerminal {
	t.Helper()
	return openTerminalWith(t, f, rec, "", steps, perms...)
}

func openTerminalWith(t *testing.T, f *agentRouteFixture, rec *recording.Manager, query string, steps []hostStep, perms ...string) *transferTerminal {
	t.Helper()
	tt := &transferTerminal{
		agentRouteFixture: f, recorder: &FakeTransferRecorder{}, audit: activity.New(f.DB),
		typed: make(chan string, 1), hub: share.NewHub(),
	}
	activity.SetRecorder(tt.audit)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	token := f.Token
	if len(perms) > 0 {
		token = shellUserToken(t, f, perms)
		tt.revoke = func(keep ...string) {
			if err := f.DB.Roles().Edit(context.Background(), storage.RoleEdit{
				Slug: "shell", AdminPerm: "projects:settings", Change: func(r *storage.Role) error { r.Permissions = keep; return nil },
			}); err != nil {
				t.Error(err)
			}
		}
	}

	links := core.NewAgentLinkService()
	near, far := net.Pipe()
	peerCh := make(chan *link.Session, 1)
	go func() { s, _ := link.NewServerSession(far); peerCh <- s }()
	sess, err := link.NewClientSession(near)
	if err != nil {
		t.Fatal(err)
	}
	peer := <-peerCh
	links.Register(f.AgentID, sess)
	t.Cleanup(func() { sess.Close(); peer.Close() })
	go tt.host(peer, steps)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2TerminalRoute(r, links, f.RBAC, rec, tt.hub, WithTerminalTransfers(FileArchiveDeps{
		Recorder: tt.recorder, Cancels: NewTransferCancelRegistry(), Activity: operations.NewTransferAudit(tt.audit),
	}))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	tt.ws, _, err = websocket.Dial(t.Context(), strings.Replace(srv.URL, "http", "ws", 1)+f.URL("/terminal/ws"+query),
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tt.ws.CloseNow() })
	tt.write(t, `1{"columns":80,"rows":24}`)
	return tt
}

func shellUserToken(t *testing.T, f *agentRouteFixture, perms []string) string {
	t.Helper()
	ctx, now := context.Background(), time.Now().UTC()
	if err := f.DB.Roles().Create(ctx, &storage.Role{Slug: "shell", Name: "Shell", IsProject: true, CreatedAt: now, UpdatedAt: now}, perms); err != nil {
		t.Fatal(err)
	}
	u := seedUserForAPITest(t, f.DB, "shell-user", user.RoleViewer)
	if err := f.DB.Projects().AddMember(ctx, f.ProjectID, u.ID, "shell"); err != nil {
		t.Fatal(err)
	}
	return mintSessionForTest(t, f.DB, u)
}

// host plays the agent.
func (tt *transferTerminal) host(peer *link.Session, steps []hostStep) {
	_, stream, err := peer.Accept()
	if err != nil {
		return
	}
	defer func() { _ = stream.Close() }()
	_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{Pid: 1})
	var typed, pending strings.Builder
	defer func() { tt.typed <- typed.String() }()
	for {
		for len(steps) > 0 && strings.Contains(pending.String(), steps[0].after) {
			_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte(steps[0].print)}})
			pending.Reset()
			if steps = steps[1:]; len(steps) > 0 && steps[0].after != "" {
				break
			}
		}
		var f v2pb.ProcessFrame
		if link.ReadFrame(stream, &f) != nil {
			return
		}
		typed.Write(f.GetStdin())
		pending.Write(f.GetStdin())
	}
}

func (tt *transferTerminal) write(t *testing.T, frame string) {
	t.Helper()
	if err := tt.ws.Write(t.Context(), websocket.MessageBinary, []byte(frame)); err != nil {
		t.Fatal(err)
	}
}

// next returns the next transfer frame; output is kept in tt.shown.
func (tt *transferTerminal) next(t *testing.T) (m transferMessage, data []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		_, p, err := tt.ws.Read(ctx)
		if err != nil {
			t.Fatalf("no transfer frame: %v; shown %q", err, tt.shown.String())
		}
		switch p[0] {
		case termOpcodeInput:
			tt.shown.Write(p[1:])
		case termOpcodeFileData:
			return m, p[1:]
		case termOpcodeTransfer:
			if err := json.Unmarshal(p[1:], &m); err != nil {
				t.Fatal(err)
			}
			return m, nil
		}
	}
}

func (tt *transferTerminal) want(t *testing.T, want transferMessage) {
	t.Helper()
	m, data := tt.next(t)
	if data != nil || m.Type != want.Type || m.Name != want.Name || m.Size != want.Size || m.Error != want.Error {
		t.Fatalf("frame = %+v, %d bytes; want %+v", m, len(data), want)
	}
}

// cast is the recording, which is stored after the socket closed.
func (tt *transferTerminal) cast(t *testing.T) string {
	t.Helper()
	for range 100 {
		if files, _ := filepath.Glob(filepath.Join(tt.casts, "*.cast")); len(files) == 1 {
			b, _ := os.ReadFile(files[0])
			return string(b)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("no recording")
	return ""
}

// end closes the terminal once it shows the prompt again, and returns what
// the host was typed, the recording and the file rows of the activity log.
func (tt *transferTerminal) end(t *testing.T) (typed, cast string, rows []*storage.Activity) {
	t.Helper()
	tt.waitShown(t, "$ ")
	tt.write(t, "0echo ok\r") // the shell gets input again
	time.Sleep(50 * time.Millisecond)
	_ = tt.ws.Close(websocket.StatusNormalClosure, "")
	typed = <-tt.typed
	if !strings.HasSuffix(typed, "echo ok\r") {
		t.Errorf("the shell got no input after the transfer: %q", typed)
	}
	if i := strings.IndexAny(strings.TrimSuffix(typed, "\r"), "\r\n"); i >= 0 {
		t.Errorf("a transfer typed a line break: %q", typed)
	}
	cast = tt.cast(t)
	tt.audit.Close()
	rows, _, err := tt.DB.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{ProjectID: &tt.ProjectID, Categories: []string{storage.CategoryFile}})
	if err != nil {
		t.Fatal(err)
	}
	return typed, cast, rows
}

func TestTerminalTransfer_Download(t *testing.T) {
	tt := openTransferTerminal(t, szSends)
	tt.want(t, transferMessage{Type: "offer", Name: "hello.txt", Size: 6})
	tt.write(t, "0ignored during a transfer\r")
	tt.write(t, `2{"type":"accept","id":99}`) // of another question
	tt.write(t, `2{"type":"accept","id":1}`)
	tt.want(t, transferMessage{Type: "file", Name: "hello.txt", Size: 6})
	if _, data := tt.next(t); string(data) != "hello\n" {
		t.Fatalf("data = %q", data)
	}
	tt.want(t, transferMessage{Type: "saved"})
	tt.want(t, transferMessage{Type: "end"})
	typed, cast, rows := tt.end(t)
	if strings.Contains(typed, "ignored") {
		t.Error("input reached the host during the transfer")
	}
	if strings.Contains(cast, `hello\n`) || strings.Contains(cast, `B0`) || !strings.Contains(cast, "[hello.txt, 6 B: downloaded]") {
		t.Errorf("recording = %s", cast)
	}
	if len(rows) != 1 || rows[0].Action != "download.file" || rows[0].Outcome != storage.OutcomeSuccess ||
		rows[0].TargetLabel != "hello.txt" || !strings.Contains(rows[0].Meta, `"origin":"terminal"`) {
		t.Errorf("activity = %+v", rows)
	}
	if f := tt.recorder.waitFinals(t, 1); f[0].Status != storage.TransferStatusDone || f[0].Bytes != 6 {
		t.Errorf("transfer row = %+v", f[0])
	}
}

func TestTerminalTransfer_Upload(t *testing.T) {
	tt := openTransferTerminal(t, rzTakes)
	tt.want(t, transferMessage{Type: "pick"})
	tt.write(t, `2{"type":"files","id":1,"files":[{"name":"C:\\dir\\up.txt","size":3}]}`)
	tt.want(t, transferMessage{Type: "read", Size: 3})
	tt.write(t, "3a\nb")
	tt.want(t, transferMessage{Type: "end"})
	typed, cast, rows := tt.end(t)
	if !strings.Contains(typed, "a\x18Jb") || strings.Contains(typed, "dir") {
		t.Errorf("typed = %q", typed)
	}
	if strings.Contains(cast, `J`) || !strings.Contains(cast, "[up.txt, 3 B: uploaded]") {
		t.Errorf("recording = %s", cast)
	}
	if len(rows) != 1 || rows[0].Action != "upload.file" || rows[0].Outcome != storage.OutcomeSuccess || rows[0].TargetLabel != "up.txt" {
		t.Errorf("activity = %+v", rows)
	}
}

// The browser goes away while it is asked: sz ends, the shell does not.
func TestTerminalTransfer_EndsWithTheBrowser(t *testing.T) {
	f := newAgentRouteFixture(t, "agent-zmodem")
	tt := openTerminalWith(t, f, nil, "?keep=true", append(szOffer[:2:2], hostStep{zAbort, "\r\n$ "}))
	tt.want(t, transferMessage{Type: "offer", Name: "hello.txt", Size: 6})
	_ = tt.ws.CloseNow()
	var id string
	if err := f.DB.QueryRowContext(t.Context(), `SELECT id FROM host_work`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	shell := tt.hub.Get(id).Stream.(*hostShell)
	for shell.transferring() {
		time.Sleep(time.Millisecond)
	}
	select {
	case <-shell.over:
		t.Error("the shell ended")
	default:
	}
	shell.endWith(errClosedByUser)
	if typed := <-tt.typed; !strings.Contains(typed, zAbort) {
		t.Errorf("sz was not told: %q", typed)
	}
}

// hosts:exec alone opens the terminal but moves no file. The browser is
// never asked.
func TestTerminalTransfer_NeedsFilePermission(t *testing.T) {
	for name, c := range map[string]struct {
		steps          []hostStep
		perms          []string
		action, reason string
	}{
		"sz": {szOffer, []string{"hosts:exec", "files:write"}, "download.file", "download refused: needs the permission files:read"},
		"rz": {rzWaits, []string{"hosts:exec", "files:read"}, "upload.file", "upload refused: needs the permission files:write"},
	} {
		t.Run(name, func(t *testing.T) {
			tt := openTransferTerminal(t, append(c.steps[:2:2], hostStep{zAbort, "\r\n$ "}), c.perms...)
			tt.want(t, transferMessage{Type: "end", Error: c.reason})
			_, cast, rows := tt.end(t)
			if !strings.Contains(cast, c.reason) {
				t.Errorf("recording = %s", cast)
			}
			if len(rows) != 1 || rows[0].Action != c.action || rows[0].Outcome != storage.OutcomeDenied {
				t.Errorf("activity = %+v", rows)
			}
			if n := len(tt.recorder.finals); n != 0 {
				t.Errorf("%d transfer rows", n)
			}
		})
	}
}

func TestTerminalTransfer_Cancel(t *testing.T) {
	stops := hostStep{zAbort, "\r\n$ "}
	for name, c := range map[string]struct {
		steps  []hostStep
		first  string
		cancel string
	}{
		"offer refused":     {szOffer, "offer", `2{"type":"cancel"}`},
		"picker closed":     {rzWaits, "pick", `2{"type":"cancel"}`},
		"no file picked":    {rzWaits, "pick", `2{"type":"files","id":1}`},
		"Ctrl+C":            {szOffer, "offer", "0\x03"},
		"damaged message":   {szOffer, "offer", "2{"},
		"unasked file data": {szOffer, "offer", "3xx"},
	} {
		t.Run(name, func(t *testing.T) {
			tt := openTransferTerminal(t, append(c.steps[:2:2], stops))
			if m, _ := tt.next(t); m.Type != c.first {
				t.Fatalf("first frame %+v", m)
			}
			for range uploadAhead + 1 {
				tt.write(t, c.cancel)
				if c.cancel[0] != '3' {
					break
				}
			}
			tt.want(t, transferMessage{Type: "end", Error: "file transfer canceled"})
			tt.end(t)
		})
	}
}

// A cancel in the middle of a file ends its row as canceled.
func TestTerminalTransfer_CancelDuringUpload(t *testing.T) {
	tt := openTransferTerminal(t, append(rzTakes[:3:3], hostStep{zAbort, "\r\n$ "}))
	tt.want(t, transferMessage{Type: "pick"})
	tt.write(t, `2{"type":"files","id":1,"files":[{"name":"up.txt","size":300000}]}`)
	tt.want(t, transferMessage{Type: "read", Size: uploadChunk})
	tt.write(t, "3"+strings.Repeat("x", uploadChunk))
	tt.write(t, `2{"type":"cancel"}`)
	for {
		if m, _ := tt.next(t); m.Type == "end" {
			if m.Error != "file transfer canceled" {
				t.Errorf("end = %+v", m)
			}
			break
		}
	}
	_, _, rows := tt.end(t)
	if f := tt.recorder.waitFinals(t, 1); f[0].Status != storage.TransferStatusCanceled {
		t.Errorf("transfer row = %+v", f[0])
	}
	if len(rows) != 1 || rows[0].Action != "upload.file" {
		t.Errorf("activity = %+v", rows)
	}
}

// The permission counts when a file moves, not when the question came.
func TestTerminalTransfer_PermissionTakenAway(t *testing.T) {
	for name, c := range map[string]struct {
		steps          []hostStep
		answer, reason string
	}{
		"sz": {szOffer, `2{"type":"accept","id":1}`, "download refused: needs the permission files:read"},
		"rz": {rzWaits, `2{"type":"files","id":1,"files":[{"name":"up.txt","size":3}]}`, "upload refused: needs the permission files:write"},
	} {
		t.Run(name, func(t *testing.T) {
			tt := openTransferTerminal(t, append(c.steps[:2:2], hostStep{zAbort, "\r\n$ "}), "hosts:exec", "files:read", "files:write")
			tt.next(t)
			tt.revoke("hosts:exec")
			tt.write(t, c.answer)
			tt.want(t, transferMessage{Type: "end", Error: c.reason})
			if tt.end(t); len(tt.recorder.finals) != 0 {
				t.Errorf("transfer rows: %+v", tt.recorder.finals)
			}
		})
	}
}

// A transfer under way ends with the permission for its files, and the
// terminal goes on; without hosts:exec both end.
func TestTerminalTransfer_AccessEnds(t *testing.T) {
	stops := hostStep{zAbort, "\r\n$ "}
	ended := transferMessage{Type: "end", Error: "file transfer ended: " + operations.ErrAccessEnded.Error()}
	open := func(t *testing.T, steps []hostStep) *transferTerminal {
		f := newAgentRouteFixture(t, "agent-zmodem")
		f.RBAC.accessRecheck = 10 * time.Millisecond
		return openTransferTerminalOn(t, f, steps, "hosts:exec", "files:read", "files:write")
	}
	upload := func(t *testing.T, steps ...hostStep) *transferTerminal {
		tt := open(t, append(rzTakes[:3:3], steps...))
		tt.want(t, transferMessage{Type: "pick"})
		tt.write(t, `2{"type":"files","id":1,"files":[{"name":"up.txt","size":300000}]}`)
		for range 300000/uploadChunk + 1 {
			if m, _ := tt.next(t); m.Type != "read" {
				t.Fatalf("frame = %+v", m)
			}
		}
		return tt
	}
	canceled := func(t *testing.T, tt *transferTerminal) {
		if f := tt.recorder.waitFinals(t, 1); f[0].Status != storage.TransferStatusCanceled || f[0].Error != operations.ErrAccessEnded.Error() {
			t.Errorf("transfer row = %+v", f[0])
		}
	}

	t.Run("upload, files:write", func(t *testing.T) {
		tt := upload(t, stops)
		tt.revoke("hosts:exec", "files:read")
		tt.want(t, ended)
		tt.end(t)
		canceled(t, tt)
	})
	t.Run("question, files:read", func(t *testing.T) {
		tt := open(t, append(szOffer[:2:2], stops))
		tt.want(t, transferMessage{Type: "offer", Name: "hello.txt", Size: 6})
		tt.revoke("hosts:exec", "files:write")
		tt.want(t, ended)
		tt.end(t)
	})
	t.Run("download, files:read", func(t *testing.T) {
		tt := open(t, append(szSends[:2:2], hostStep{"**\x18B09", ""}, stops))
		tt.want(t, transferMessage{Type: "offer", Name: "hello.txt", Size: 6})
		tt.write(t, `2{"type":"accept","id":1}`)
		tt.want(t, transferMessage{Type: "file", Name: "hello.txt", Size: 6})
		tt.revoke("hosts:exec", "files:write")
		tt.want(t, ended)
		tt.end(t)
		canceled(t, tt)
	})
	t.Run("another permission", func(t *testing.T) {
		tt := open(t, szSends)
		tt.want(t, transferMessage{Type: "offer", Name: "hello.txt", Size: 6})
		tt.revoke("hosts:exec", "files:read")
		time.Sleep(100 * time.Millisecond)
		tt.write(t, `2{"type":"accept","id":1}`)
		tt.want(t, transferMessage{Type: "file", Name: "hello.txt", Size: 6})
	})
	t.Run("the terminal", func(t *testing.T) {
		tt := upload(t)
		tt.revoke("files:read", "files:write")
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		for {
			if _, _, err := tt.ws.Read(ctx); err != nil {
				if got := websocket.CloseStatus(err); got != accessEndedCloseCode {
					t.Errorf("closed with %d (%v), want %d", got, err, accessEndedCloseCode)
				}
				break
			}
		}
		canceled(t, tt)
	})
}

// A closed tab cancels the file under way.
func TestTerminalTransfer_ClosedTab(t *testing.T) {
	tt := openTransferTerminal(t, rzTakes[:3])
	tt.want(t, transferMessage{Type: "pick"})
	tt.write(t, `2{"type":"files","id":1,"files":[{"name":"up.txt","size":300000}]}`)
	tt.want(t, transferMessage{Type: "read", Size: uploadChunk})
	_ = tt.ws.CloseNow()
	if f := tt.recorder.waitFinals(t, 1); f[0].Status != storage.TransferStatusCanceled {
		t.Errorf("transfer row = %+v", f[0])
	}
	tt.cast(t) // or it is still being written when the folder goes
}

// "sz a; sz b": the second starts in the output that follows the first.
func TestTerminalTransfer_OneAfterAnother(t *testing.T) {
	steps := append(szSends[:4:4], hostStep{"**\x18B08", "OO" + strings.TrimPrefix(szSends[0].print, "$ ")})
	tt := openTransferTerminal(t, append(steps, szSends[1:]...))
	for id := range 2 {
		tt.want(t, transferMessage{Type: "offer", Name: "hello.txt", Size: 6})
		tt.write(t, fmt.Sprintf(`2{"type":"accept","id":%d}`, id+1))
		tt.want(t, transferMessage{Type: "file", Name: "hello.txt", Size: 6})
		tt.next(t)
		tt.want(t, transferMessage{Type: "saved"})
		tt.want(t, transferMessage{Type: "end"})
	}
	if _, _, rows := tt.end(t); len(rows) != 2 || strings.Contains(tt.shown.String(), "B0") {
		t.Errorf("%d rows, shown %q", len(rows), tt.shown.String())
	}
}

// A cancel that comes late does not end the next transfer.
func TestTerminalTransfer_LateCancel(t *testing.T) {
	steps := append(szSends[:4:4], hostStep{"**\x18B08", "OO" + strings.TrimPrefix(szSends[0].print, "$ ")})
	tt := openTransferTerminal(t, append(append(steps, szSends[1]), hostStep{zAbort, "\r\n$ "}))
	tt.want(t, transferMessage{Type: "offer", Name: "hello.txt", Size: 6})
	tt.write(t, `2{"type":"accept","id":1}`)
	for m := (transferMessage{}); m.Type != "end"; {
		m, _ = tt.next(t)
	}
	tt.want(t, transferMessage{Type: "offer", Name: "hello.txt", Size: 6})
	tt.write(t, `2{"type":"cancel","id":1}`)
	tt.write(t, `2{"type":"accept","id":2}`)
	tt.want(t, transferMessage{Type: "file", Name: "hello.txt", Size: 6})
	tt.write(t, `2{"type":"cancel","id":2}`)
	tt.want(t, transferMessage{Type: "end", Error: "file transfer canceled"})
	tt.end(t)
}

// rz gives up when nothing comes for 10 s.
func TestTerminalUpload_SlowBrowser(t *testing.T) {
	const slow = 5 << 10 // bytes a second
	if gap := uploadChunk / slow; gap >= 10 {
		t.Errorf("a browser sending %d B/s leaves rz without data for %d s", slow, gap)
	}
}

func TestTerminalDownload_AnnouncedSize(t *testing.T) {
	const kib = 1 << 10
	for name, c := range map[string]struct {
		size, sent int64
		ok         bool
	}{
		"exact": {10, 10, true}, "shorter": {10, 9, false}, "a log that grew": {10, 50 * kib, true},
		"much longer": {10, 10 + grownFile + 1, false}, "unknown": {-1, 50 * kib, true},
	} {
		t.Run(name, func(t *testing.T) {
			b := &terminalBridge{
				ctx: t.Context(), toWS: func(byte, []byte) error { return nil }, caller: &operations.Caller{},
				deps: &FileArchiveDeps{Recorder: &FakeTransferRecorder{}, Cancels: NewTransferCancelRegistry(), IDGenerator: func() string { return "id" }},
			}
			tr := &terminalTransfer{terminalBridge: b, caller: b.caller, deps: b.deps, ctx: t.Context(), cancel: func() {}}
			d := &terminalDownload{t: tr, size: c.size, row: tr.begin(storage.TransferDirectionDownload, "f", c.size)}
			n, err := io.Copy(struct{ io.Writer }{d}, io.LimitReader(zeros{}, c.sent))
			if err = d.Close(err); (err == nil) != c.ok {
				t.Errorf("%d bytes of %d: %v", n, c.size, err)
			}
		})
	}
	// Nothing passes the size of the warning without it.
	for size, want := range map[int64]int64{-1: largeFile, largeFile - 1: largeFile, largeFile: largeFile + grownFile, 1<<32 - 1: 1<<32 - 1} {
		if got := maxDownload(size); got != want {
			t.Errorf("maxDownload(%d) = %d, want %d", size, got, want)
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// pipeHost is a host under a bridge without a server.
type pipeHost struct {
	*terminalBridge
	prints *io.PipeWriter
	typed  *io.PipeReader
	shown  chan string
	done   chan error
}

type pipeStream struct {
	io.Reader
	*io.PipeWriter
}

func newPipeHost(t *testing.T) *pipeHost {
	out, prints := io.Pipe()
	typed, in := io.Pipe()
	ctx, stop := context.WithCancelCause(t.Context())
	h := &pipeHost{prints: prints, typed: typed, shown: make(chan string, 1<<12), done: make(chan error, 1)}
	h.terminalBridge = &terminalBridge{ctx: ctx, caller: &operations.Caller{Username: "lina"}, stop: stop, stream: pipeStream{out, in}, deps: &FileArchiveDeps{}, toWS: func(op byte, p []byte) error {
		h.shown <- string(append([]byte{op}, p...))
		return nil
	}}
	go func() { h.done <- h.run(out); close(h.done) }()
	t.Cleanup(func() {
		stop(nil)
		_ = in.Close()
		_ = prints.Close()
		for range h.done { // it reads variables that tests change
		}
	})
	return h
}

func (h *pipeHost) print(s string) {
	_ = link.WriteFrame(h.prints, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte(s)}})
}

func (h *pipeHost) wait(t *testing.T, within time.Duration, want string) (all string) {
	t.Helper()
	timeout := time.After(within)
	for !strings.Contains(all, want) {
		select {
		case s := <-h.shown:
			if s[0] != termOpcodeInput {
				t.Fatalf("the browser got %q", s)
			}
			all += s[1:]
		case <-timeout:
			t.Fatalf("no %q within %v, only %q", want, within, all)
		}
	}
	return all
}

// "cat capture.log; ping host": the header in the log holds the terminal up
// for a moment only, and loses neither output nor keys, Ctrl+C included.
func TestTerminalBridge_HeaderInALog(t *testing.T) {
	const header = "**\x18B00000000000000"
	for name, c := range map[string]struct {
		keys   []string
		within time.Duration
	}{
		"keys": {[]string{"a", "b"}, 3 * time.Second}, "Ctrl+C": {[]string{"a", "\x03"}, time.Second},
		"Enter": {[]string{"ls\r"}, 3 * time.Second}, "Enter, Ctrl+C": {[]string{"ls\r", "\x03"}, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			h := newPipeHost(t)
			typed := make(chan string, 1<<10)
			go func() {
				for {
					var f v2pb.ProcessFrame
					if link.ReadFrame(h.typed, &f) != nil {
						return
					}
					typed <- string(f.GetStdin())
				}
			}()
			h.print("log " + header + "\r\nend\r\n")
			<-typed // the answer: a probe is under way
			for _, k := range c.keys {
				if err := h.input("lina", []byte(k)); err != nil {
					t.Fatal(err)
				}
			}
			h.print("64 bytes")
			if out := h.wait(t, c.within, "64 bytes"); out != "log "+header+"\r\nend\r\n64 bytes" {
				t.Errorf("output = %q", out)
			}
			want, got := strings.Join(c.keys, ""), ""
			for !strings.HasSuffix(got, want) {
				select {
				case s := <-typed:
					got += s
				case <-time.After(2 * time.Second):
					t.Fatalf("the program got %q, want %q at its end", got, want)
				}
			}
			select {
			case s := <-typed:
				t.Fatalf("typed after the keys: %q", s)
			case <-time.After(100 * time.Millisecond):
			}
			if strings.Contains(want, "\r") {
				return // a line was entered: the next header counts
			}
			// No second probe until a line is entered.
			h.print(header + "again")
			h.wait(t, 200*time.Millisecond, "again")
			if err := h.input("lina", []byte("sz f\r")); err != nil {
				t.Fatal(err)
			}
			<-typed
			h.print(header)
			select {
			case s := <-typed:
				if !strings.HasPrefix(s, "**\x18B01") {
					t.Errorf("typed %q", s)
				}
			case <-time.After(time.Second):
				t.Error("no probe after a new line")
			}
		})
	}
}

// What was typed just before a header is on the line that the server clears
// after its probe, so it is typed again.
func TestTerminalBridge_KeysBeforeAHeader(t *testing.T) {
	for name, c := range map[string]struct{ before, during, after, want string }{
		"start of a line":     {before: "cat log\rec", during: "ho\r", want: "\x15echo\r"},
		"nothing":             {before: "cat log\r", during: "ls\r", want: "\x15ls\r"},
		"not a plain line":    {before: "cat log\rec\t", during: "x", want: "\x15x"},
		"nothing typed after": {before: "cat log\ré", want: "\x15é"},
		"canceled in the log": {before: "cat log\rec", after: strings.Repeat("\x18", 8), want: "\x15ec"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // each listens for three seconds
			h := newPipeHost(t)
			typed := make(chan string, 1<<10)
			go func() {
				for {
					var f v2pb.ProcessFrame
					if link.ReadFrame(h.typed, &f) != nil {
						return
					}
					typed <- string(f.GetStdin())
				}
			}()
			for _, k := range c.before {
				if err := h.input("lina", []byte(string(k))); err != nil {
					t.Fatal(err)
				}
				<-typed
			}
			h.print("**\x18B00000000000000\r\n")
			<-typed // the probe
			if c.during != "" {
				if err := h.input("lina", []byte(c.during)); err != nil {
					t.Fatal(err)
				}
			}
			if c.after != "" {
				h.print(c.after)
			}
			var all string
			for end := time.After(3 * time.Second); ; {
				select {
				case s := <-typed:
					all += s
					continue
				case <-end:
				}
				break
			}
			if all = strings.TrimLeft(all, "\x18"); all != c.want {
				t.Errorf("typed %q after the probe, want %q", all, c.want)
			}
		})
	}
}

// A lost link ends the terminal with an error, a closed tab without one.
func TestTerminalBridge_WhyItEnds(t *testing.T) {
	lost, left := newPipeHost(t), newPipeHost(t)
	_ = lost.prints.Close()
	var le *linkLostError
	if err := <-lost.done; !errors.As(err, &le) {
		t.Errorf("lost link: %v", err)
	}
	left.stop(nil)
	_ = left.prints.Close()
	if err := <-left.done; err != nil {
		t.Errorf("closed tab: %v", err)
	}
}

// A host that reads nothing loses the terminal instead of blocking it.
func TestTerminalBridge_HostStopsReading(t *testing.T) {
	old := hostReads
	hostReads = 100 * time.Millisecond
	t.Cleanup(func() { hostReads = old })
	h := newPipeHost(t)
	h.print("**\x18B00000000000000")
	select {
	case err := <-h.done:
		if !errors.Is(err, errHostBlocked) {
			t.Errorf("err = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("still blocked")
	}
}

// Without transfers, and for text that only looks like one, output passes
// through as it is.
func TestTerminalBridge_PassesOutput(t *testing.T) {
	chunks := []string{"$ *", "**", "\x18", "B0", " text\r\n", "**\x18B0100000023be51 $ "}
	pr, pw := io.Pipe()
	go func() {
		for _, c := range chunks {
			_ = link.WriteFrame(pw, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte(c)}})
		}
		_ = link.WriteFrame(pw, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte("**\x18B")}})
		time.Sleep(3 * heldOutput) // shown although nothing follows
		_ = link.WriteFrame(pw, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Exit{}})
	}()
	var out bytes.Buffer
	b := &terminalBridge{ctx: t.Context(), deps: &FileArchiveDeps{}, toWS: func(_ byte, p []byte) error { out.Write(p); return nil }}
	var exit *shellExit
	if err := b.run(pr); !errors.As(err, &exit) {
		t.Fatal(err)
	}
	if want := strings.Join(chunks, "") + "**\x18B"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}

func TestSafeFileName(t *testing.T) {
	long := strings.Repeat("ż", 200) + ".txt"
	for in, want := range map[string]string{
		"report.pdf":               "report.pdf",
		"../../etc/passwd":         "passwd",
		`..\..\boot.ini`:           "boot.ini",
		"/":                        "file",
		"..":                       "file",
		"":                         "file",
		".bashrc":                  ".bashrc",
		"a\x1b]0;x\x07\nb":         "a_]0;x__b",
		"invoice\u202efdp.exe":     "invoice_fdp.exe",
		"a<b>:\"|?*.txt":           "a_b______.txt",
		"\xff\xfe.txt":             "_.txt",
		"zażółć 中文.txt":            "zażółć 中文.txt",
		long:                       strings.Repeat("ż", 125) + ".txt",
		strings.Repeat("a", 65000): strings.Repeat("a", 255),
	} {
		if got := safeFileName(in, `<>:"|?*`); got != want {
			t.Errorf("safeFileName(%.40q) = %q, want %q", in, got, want)
		}
	}
	if got := safeFileName("what?.txt", ""); got != "what?.txt" {
		t.Errorf("upload name = %q", got)
	}
}
