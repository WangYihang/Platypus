package platypus

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// terminalServer runs shell as the server's end of a terminal.
func terminalServer(t *testing.T, shell func(ws *websocket.Conn, r *http.Request)) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/projects", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"projects": [{"id": "p1"}]}`)
	})
	mux.HandleFunc("/api/v1/projects/p1/agents/a1/terminal/ws", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pat_x" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"code": "forbidden", "error": "no", "permission": "hosts:exec"}`)
			return
		}
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"tty"}})
		if err != nil {
			t.Error(err)
			return
		}
		shell(ws, r)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	c, err := New(WithServer(s.URL, "pat_x"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTerminal(t *testing.T) {
	var got []string
	c := terminalServer(t, func(ws *websocket.Conn, r *http.Request) {
		say := func(text string) { _ = ws.Write(r.Context(), websocket.MessageBinary, []byte(text)) }
		for range 3 { // the size, what is typed, the new size
			_, data, _ := ws.Read(r.Context())
			got = append(got, string(data))
			if len(got) == 1 {
				say("4/bin/sh")
			}
		}
		say("2of the web UI")
		say("0hello")
		say("0 world")
		_ = ws.Close(websocket.StatusNormalClosure, "exit:7")
	})
	term, err := testHost(c).Terminal(t.Context(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = term.Close() }()
	_, writeErr := term.Write([]byte("ls\n"))
	if err := errors.Join(writeErr, term.Resize(100, 30)); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(term)
	if err != nil || string(out) != "hello world" || term.ExitCode != 7 || term.Shell != "/bin/sh" {
		t.Errorf("output = %q, %v; terminal = %+v", out, err, term)
	}
	if want := `1{"columns":80,"rows":24}|0ls` + "\n" + `|1{"columns":100,"rows":30}`; strings.Join(got, "|") != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}

// sz and rz wait for an answer.
func TestTerminal_Transfer(t *testing.T) {
	var got []string
	c := terminalServer(t, func(ws *websocket.Conn, r *http.Request) {
		if shell := r.URL.Query().Get("shell"); shell != "/bin/zsh" {
			t.Errorf("shell = %q", shell)
		}
		for _, text := range []string{"4/bin/zsh", `2{"type":"offer","id":3,"name":"x"}`, `2{"type":"end"}`, "0after"} {
			_ = ws.Write(r.Context(), websocket.MessageBinary, []byte(text))
		}
		for range 2 {
			_, data, _ := ws.Read(r.Context())
			got = append(got, string(data))
		}
		_ = ws.Close(websocket.StatusNormalClosure, "exit:0")
	})
	asked := 0
	term, err := testHost(c).Terminal(t.Context(), 80, 24, WithShell("/bin/zsh"), OnTransfer(func() { asked++ }))
	if err != nil {
		t.Fatal(err)
	}
	if out, err := io.ReadAll(term); err != nil || string(out) != "after" || asked != 1 || got[1] != `2{"type":"cancel","id":3}` {
		t.Errorf("output = %q, %v; asked %d times; sent %q", out, err, asked, got)
	}
}

func isEnd(err error, code int, reason string) bool {
	e, ok := errors.AsType[*TerminalError](err)
	return ok && e.Code == code && e.Reason == reason
}

// An end that is not that of the shell must not look like one.
func TestTerminal_Ends(t *testing.T) {
	c := terminalServer(t, func(ws *websocket.Conn, _ *http.Request) { _ = ws.Close(4001, "no shell") })
	if _, err := testHost(c).Terminal(t.Context(), 80, 24); !isEnd(err, 4001, "no shell") {
		t.Errorf("err = %v, want the reason", err)
	}
	other, err := New(WithServer(c.address, "pat_other"), WithProject("p1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testHost(other).Terminal(t.Context(), 80, 24); !api.IsCode(err, api.CodeForbidden) {
		t.Errorf("err = %v, want forbidden", err)
	}
}
