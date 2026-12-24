package platypus

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type (
	// terminalCase is one of sdk/terminals.json, which every client has to pass.
	terminalCase struct {
		Name string `json:"name"`
		Args struct {
			Shell     string `json:"shell"`
			Container string `json:"container"`
		} `json:"args"`
		Client []clientStep `json:"client"`
		Server []serverStep `json:"server"`
		Refuse *struct {
			Status int             `json:"status"`
			Body   json.RawMessage `json:"body"`
		} `json:"refuse"`
		Query    string  `json:"query"`
		Output   string  `json:"output"`
		Shell    string  `json:"shell"`
		ExitCode int     `json:"exit_code"`
		Error    *string `json:"error"`
		Code     int     `json:"code"`
		Reason   string  `json:"reason"`
	}
	clientStep struct {
		Write  string `json:"write"`
		Times  int    `json:"times"`
		Resize []int  `json:"resize"`
		Read   string `json:"read"`
	}
	serverStep struct {
		Size      []int  `json:"size"`
		Typed     string `json:"typed"`
		Times     int    `json:"times"`
		Cancel    int    `json:"cancel"`
		Say       string `json:"say"`
		SayBase64 string `json:"say_base64"`
		Close     int    `json:"close"`
		Reason    string `json:"reason"`
		Break     bool   `json:"break"`
	}
)

func TestTerminal(t *testing.T) {
	data, err := os.ReadFile("../terminals.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []terminalCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			output, err := c.run(t, testHost(c.serve(t)))
			if output != c.Output {
				t.Errorf("output = %q, want %q", output, c.Output)
			}
			if !c.isError(err) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

// serve is a server that does the steps of the case.
func (c *terminalCase) serve(t *testing.T) *Client {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/projects/p1/agents/a1/terminal/ws" || r.Header.Get("Authorization") != "Bearer pat_x" {
			_, _ = io.WriteString(w, `{"projects": [{"id": "p1"}]}`)
			return
		}
		if c.Refuse != nil {
			w.WriteHeader(c.Refuse.Status)
			_, _ = w.Write(c.Refuse.Body)
			return
		}
		if r.URL.RawQuery != c.Query {
			t.Errorf("query = %q, want %q", r.URL.RawQuery, c.Query)
		}
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"tty"}})
		if err != nil {
			t.Error(err)
			return
		}
		ws.SetReadLimit(512 << 10) // as the real one
		for i, step := range c.Server {
			if err := step.do(r, ws); err != nil {
				t.Errorf("step %d of the server: %v", i, err)
				_ = ws.CloseNow()
			}
		}
	}))
	t.Cleanup(s.Close)
	client, err := New(WithServer(s.URL, "pat_x"))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func (s *serverStep) do(r *http.Request, ws *websocket.Conn) error {
	switch {
	case s.Size != nil:
		return expect(r, ws, fmt.Sprintf(`1{"columns":%d,"rows":%d}`, s.Size[0], s.Size[1]))
	case s.Cancel != 0:
		return expect(r, ws, fmt.Sprintf(`2{"type":"cancel","id":%d}`, s.Cancel))
	case s.Typed != "":
		return expect(r, ws, "0"+strings.Repeat(s.Typed, max(s.Times, 1)))
	case s.Say != "":
		return ws.Write(r.Context(), websocket.MessageBinary, []byte(s.Say))
	case s.SayBase64 != "":
		data, err := base64.StdEncoding.DecodeString(s.SayBase64)
		return errors.Join(err, ws.Write(r.Context(), websocket.MessageBinary, data))
	case s.Break:
		return ws.CloseNow()
	}
	return ws.Close(websocket.StatusCode(s.Close), s.Reason)
}

// expect reads want, which may come in several messages of its kind.
func expect(r *http.Request, ws *websocket.Conn, want string) error {
	got := want[:1]
	for len(got) < len(want) {
		_, data, err := ws.Read(r.Context())
		if err != nil {
			return err
		}
		if len(data) == 0 || data[0] != want[0] {
			return fmt.Errorf("got %.100q, want %.100q", data, want)
		}
		got += string(data[1:])
	}
	if got != want {
		return fmt.Errorf("got %.100q, want %.100q", got, want)
	}
	return nil
}

func (c *terminalCase) run(t *testing.T, h *Host) (string, error) {
	var opts []TerminalOption
	if c.Args.Shell != "" {
		opts = append(opts, WithShell(c.Args.Shell))
	}
	if c.Args.Container != "" {
		opts = append(opts, InContainer(c.Args.Container))
	}
	term, err := h.Terminal(t.Context(), 80, 24, opts...)
	if err != nil {
		return "", err
	}
	defer func() { _ = term.Close() }()
	if c.Shell != "" && term.Shell != c.Shell {
		t.Errorf("shell = %q, want %q", term.Shell, c.Shell)
	}
	var output strings.Builder
	for _, s := range c.Client {
		if err := s.do(term, &output); err != nil {
			return output.String(), err
		}
	}
	_, err = io.Copy(&output, term)
	if err == nil && term.ExitCode != c.ExitCode {
		t.Errorf("exit code = %d, want %d", term.ExitCode, c.ExitCode)
	}
	return output.String(), err
}

func (s *clientStep) do(term *Terminal, output *strings.Builder) error {
	switch {
	case s.Write != "":
		_, err := io.WriteString(term, strings.Repeat(s.Write, max(s.Times, 1)))
		return err
	case s.Resize != nil:
		return term.Resize(s.Resize[0], s.Resize[1])
	}
	buf := make([]byte, 100)
	for !strings.Contains(output.String(), s.Read) {
		n, err := term.Read(buf)
		output.Write(buf[:n])
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *terminalCase) isError(err error) bool {
	if c.Error == nil {
		return err == nil
	}
	ended, isEnd := errors.AsType[*TerminalError](err)
	refused, isRefusal := errors.AsType[*api.Error](err)
	switch *c.Error {
	case "ended":
		return isEnd && ended.Code == c.Code && ended.Reason == c.Reason
	case "connection":
		return err != nil && !isEnd && !isRefusal
	}
	return isRefusal && refused.Status == c.Refuse.Status && string(refused.Code) == *c.Error
}

// Who watches is told of sz and rz, which the terminal cancels.
func TestTerminal_OnTransfer(t *testing.T) {
	c := terminalCase{Server: []serverStep{
		{Size: []int{80, 24}}, {Say: "4sh"}, {Say: `2{"type":"pick","id":4}`}, {Cancel: 4}, {Close: 1000, Reason: "exit:0"},
	}}
	asked := 0
	term, err := testHost(c.serve(t)).Terminal(t.Context(), 80, 24, OnTransfer(func() { asked++ }))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(term); err != nil || asked != 1 {
		t.Errorf("asked %d times, %v", asked, err)
	}
}
