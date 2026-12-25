package access

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/klauspost/compress/zstd"

	"github.com/WangYihang/Platypus/internal/rfb"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	keyA        = "\x04\x01\x00\x00\x00\x00\x00a"
	releaseA    = "\x04\x00\x00\x00\x00\x00\x00a"
	keyB        = "\x04\x01\x00\x00\x00\x00\x00b"
	askFull     = "\x03\x00\x00\x00\x00\x00\x00\x40\x00\x40"
	trueColours = "\x00\x00\x00\x00\x20\x18\x00\x01\x00\xff\x00\xff\x00\xff\x00\x08\x10\x00\x00\x00"
)

// serveVNC is a desktop that shows a picture whenever a full one is wanted, and
// passes on what is typed.
func (s *desktopScene) serveVNC(t *testing.T, typed chan<- string) {
	conn, err := s.listener.Accept()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_, _ = io.WriteString(conn, vncHello)
	_, _ = io.ReadFull(conn, make([]byte, len(vncAnswers)))
	for head := make([]byte, 1); ; {
		if _, err := io.ReadFull(conn, head); err != nil {
			return
		}
		rest := map[byte]int{0: 19, 2: 3, 3: 9, 4: 7, 5: 5, 6: 7}[head[0]]
		msg := make([]byte, 1+rest)
		msg[0] = head[0]
		if _, err := io.ReadFull(conn, msg[1:]); err != nil {
			return
		}
		switch {
		case msg[0] == 2:
			_, _ = io.CopyN(io.Discard, conn, 4*int64(binary.BigEndian.Uint16(msg[2:])))
		case msg[0] == 6:
			text, _ := io.ReadAll(io.LimitReader(conn, int64(binary.BigEndian.Uint32(msg[4:]))))
			typed <- fmt.Sprintf("%d pasted", len(text))
		case msg[0] == 4:
			typed <- string(msg)
		case string(msg) == askFull:
			_, _ = io.WriteString(conn, "\x00\x00\x00\x01"+"\x00\x00\x00\x00\x00\x40\x00\x40"+"\x00\x00\x00\x00"+strings.Repeat("\x11\x22\x33\x00", 64*64))
		}
	}
}

// page is one WebSocket; texts are read until one has all the words.
type page struct {
	*websocket.Conn
}

func (s *desktopScene) page(t *testing.T, token, path string) (*page, int) {
	t.Helper()
	ws, resp, err := websocket.Dial(t.Context(), strings.Replace(s.srv.URL, "http", "ws", 1)+path, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		return nil, resp.StatusCode
	}
	ws.SetReadLimit(1 << 20)
	t.Cleanup(func() { _ = ws.CloseNow() })
	return &page{Conn: ws}, resp.StatusCode
}

func (p *page) says(t *testing.T, text string) {
	t.Helper()
	must(t, p.Write(t.Context(), websocket.MessageText, []byte(text)))
}

func (p *page) until(t *testing.T, words ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for {
		typ, data, err := p.Read(ctx)
		must(t, err)
		if typ == websocket.MessageBinary {
			z, _ := zstd.NewReader(nil)
			plain, err := z.DecodeAll(data, nil)
			z.Close()
			if len(words) == 0 {
				must(t, err)
				return string(plain)
			}
			continue
		}
		found := len(words) > 0
		for _, w := range words {
			found = found && strings.Contains(string(data), w)
		}
		if found {
			return string(data)
		}
	}
}

// A guest of a desktop where nothing moves gets its picture, acts only when the
// owner lets them and has the permission, and leaves nothing pressed.
func TestSharedDesktop(t *testing.T) {
	for _, recorded := range []bool{true, false} {
		t.Run(fmt.Sprintf("recorded %v", recorded), func(t *testing.T) {
			s := newDesktopScene(t)
			first, closed := s.show(t) // takes the first connection
			go func() { _ = first.Close(websocket.StatusNormalClosure, "") }()
			within(t, "the desktop", closed)
			s.logged(t)
			s.set(t, http.MethodPut, "/api/v1/admin/settings/recordings.enabled", fmt.Sprintf(`{"value":%v}`, recorded))
			lina, bo := s.session(t, "lina", "viewer", s.here.id, "admin"), s.session(t, "bo", "viewer", s.here.id, "operator")
			s.set(t, http.MethodPut, s.project+"/desktop_policy", fmt.Sprintf(`{"enabled":true,"clipboard":true,"ports":["vnc:%d"]}`, s.port))
			typed := make(chan string, 10)
			go s.serveVNC(t, typed)

			desk, _ := s.page(t, s.member, fmt.Sprintf("%s/agents/%s/desktop/ws?protocol=vnc&tell_id=true&port=%d", s.project, s.here.host.AgentID, s.port))
			must(t, desk.Write(t.Context(), websocket.MessageBinary, []byte(vncAnswers+trueColours)))
			id := strings.Split(desk.until(t, `{"id":"`), `"`)[3]
			go func() {
				for {
					if _, _, err := desk.Read(t.Context()); err != nil {
						return
					}
				}
			}()
			guests := s.project + "/shared/" + id + "/ws"
			if _, code := s.page(t, lina, guests); code != http.StatusNotFound {
				t.Errorf("not shared yet: %d", code)
			}
			if _, code := s.page(t, lina, "/api/v1/shared/"+id+"/owner/ws"); code != http.StatusNotFound {
				t.Errorf("not the owner: %d", code)
			}
			owner, code := s.page(t, s.member, "/api/v1/shared/"+id+"/owner/ws")
			if owner == nil {
				t.Fatal(code)
			}
			owner.says(t, `{"type":"share"}`)
			owner.until(t, `"shared":true`)

			g, _ := s.page(t, lina, guests)
			g.until(t, `"about"`, `"protocol":"vnc"`, `"width":64`)
			if got := g.until(t); len(got) < 40 {
				t.Errorf("a picture of %d bytes", len(got))
			}
			act := func(p *page, what string) { must(t, p.Write(t.Context(), websocket.MessageBinary, []byte(what))) }
			act(g, keyB) // is dropped
			g.says(t, `{"type":"ask"}`)
			owner.until(t, `"name":"lina","asks":true`)
			owner.says(t, `{"type":"allow","guest":1}`)
			g.until(t, `"you":"types"`)
			paste := "\x06\x00\x00\x00\x00\x10\x00\x00" + strings.Repeat("x", rfb.MaxClipboard)
			act(g, paste)
			act(g, keyA)
			act(g, "\x05\x00\x00\x05\x00\x06")
			owner.until(t, `"type":"pointer"`, `"name":"lina"`, `"x":5`)
			// Files are for who opened it, also while a guest types (#674).
			drop := s.project + "/shared/" + id + "/drop"
			if w := s.do(http.MethodPost, drop, lina, ""); w.Code != http.StatusNotFound {
				t.Errorf("a guest drops files: %d %s", w.Code, w.Body)
			}
			if w := s.do(http.MethodPost, drop, s.member, ""); w.Code != http.StatusForbidden {
				t.Errorf("without files:write: %d %s", w.Code, w.Body)
			}
			s.set(t, http.MethodPatch, "/api/v1/admin/roles/viewer-of-desktops", `{"permissions":["projects:read","hosts:read","desktops:open","files:write"]}`)
			if w := s.do(http.MethodPost, drop, s.member, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), fmt.Sprintf(`"folder":"/vnc/%d","user":"anna"`, s.port)) {
				t.Errorf("who opened it: %d %s", w.Code, w.Body)
			}
			owner.says(t, `{"type":"take_back"}`)
			g.until(t, `"you":"looks"`)
			act(desk, paste)
			largest := fmt.Sprintf("%d pasted", rfb.MaxClipboard)
			for _, want := range []string{largest, keyA, releaseA, largest} {
				if got := within(t, "what is typed", typed); got != want {
					t.Errorf("%q, want %q", got, want)
				}
			}

			// An operator looks on, but has no desktops:open.
			b, _ := s.page(t, bo, guests)
			b.says(t, `{"type":"ask"}`)
			owner.until(t, `"name":"bo","asks":true`)
			owner.says(t, `{"type":"allow","guest":2}`)
			b.until(t, `"last":"no_access"`)

			if w := s.do(http.MethodDelete, s.project+"/shared/"+id, lina, ""); w.Code != http.StatusNoContent {
				t.Errorf("an admin ends it: %d %s", w.Code, w.Body)
			}
			for {
				if _, _, err := g.Read(t.Context()); err != nil {
					if !strings.Contains(err.Error(), "ended") {
						t.Error(err)
					}
					break
				}
			}
			s.wantRows(t, "desktop.share", "desktop.join", "desktop.typing_begin", "desktop.typing_end", "desktop.end_by_other", "desktop.close")
			s.wantInput(t, recorded)
		})
	}
}

func (s *desktopScene) wantRows(t *testing.T, actions ...string) {
	t.Helper()
	for _, a := range actions {
		n := 0
		for end := time.Now().Add(patience); n == 0 && time.Now().Before(end); {
			rows, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{a}, Limit: 5})
			must(t, err)
			if n = len(rows); n == 0 {
				time.Sleep(20 * time.Millisecond)
			}
		}
		if n == 0 {
			t.Errorf("no row %s", a)
		}
	}
}

// wantInput: the recording says who did what.
func (s *desktopScene) wantInput(t *testing.T, recorded bool) {
	t.Helper()
	var last string
	for end := time.Now().Add(patience); time.Now().Before(end); {
		rows, _, err := s.db.TerminalRecordings().List(t.Context(), storage.AllHosts(), storage.RecordingFilter{ProjectID: s.here.id, Kind: storage.RecordingOfDesktop})
		must(t, err)
		if !recorded && len(rows) == 1 {
			return // the one of the first connection
		}
		if len(rows) == 2 && rows[0].Status == storage.RecordingStatusCompleted {
			last = s.do(http.MethodGet, s.project+"/recordings/"+rows[0].ID+"/desktop_input", s.root, "").Body.String()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	at := 0
	for _, want := range []string{`,1,"begin","lina"]`, `,1,"down",97,"a"]`, `,1,"move",5,6]`, `,1,"up",97]`, `,1,"end"]`} {
		i := strings.Index(last[at:], want)
		if i < 0 {
			t.Fatalf("%s is not in\n%s", want, last)
		}
		at += i
	}
}
