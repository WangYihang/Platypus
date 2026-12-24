package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
)

// storedCast is the only cast under prefix, once its session ended.
func storedCast(t *testing.T, store objstore.Store, prefix string) string {
	t.Helper()
	ctx := t.Context()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		var key string
		if err := store.List(ctx, prefix, func(i objstore.Info) error { key = i.Key; return nil }); err != nil {
			t.Fatal(err)
		}
		if key == "" {
			continue
		}
		r, _, err := store.Get(ctx, key, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	t.Fatal("no recording")
	return ""
}

// castText is all that a recording has of the events of one kind, "i" for
// what was typed and "o" for what was shown.
func castText(t *testing.T, cast, kind string) string {
	t.Helper()
	var out strings.Builder
	for _, line := range strings.Split(strings.TrimSpace(cast), "\n")[1:] {
		var ev [3]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		if ev[1] == kind {
			out.WriteString(ev[2].(string))
		}
	}
	return out.String()
}

// A recording is complete: it has every key that was typed, shown or not,
// and all the terminal showed.
func testRecordingIsComplete(t *testing.T, store objstore.Store, prefix string) {
	const hidden = "not-shown"
	f := newAgentRouteFixture(t, "agent-rec-input")
	rec := recording.NewWithStore(f.DB, store, prefix, t.TempDir(), true)
	tt := openRecordedTerminal(t, f, rec, []hostStep{
		{"", "$ "},
		{"sudo id\r", "sudo id\r\nPassword: "},
		{hidden + "\r", "\r\nuid=0(root)\r\n# "},
	})
	tt.write(t, "0sudo id\r")
	tt.waitShown(t, "Password: ")
	for key := range strings.SplitSeq(hidden, "") {
		tt.write(t, "0"+key)
	}
	tt.write(t, "0\r")
	tt.waitShown(t, "# ")
	tt.write(t, "0pasted\rexit\r")
	tt.write(t, "0never entered")
	time.Sleep(50 * time.Millisecond)
	_ = tt.ws.Close(websocket.StatusNormalClosure, "")
	want := "sudo id\r" + hidden + "\rpasted\rexit\rnever entered"
	if typed := <-tt.typed; typed != want {
		t.Fatalf("the host got %q", typed)
	}
	cast := storedCast(t, store, prefix)
	if got := castText(t, cast, "i"); got != want {
		t.Errorf("input %q, want %q", got, want)
	}
	if got, want := castText(t, cast, "o"), "$ sudo id\r\nPassword: \r\nuid=0(root)\r\n# "; got != want {
		t.Errorf("output %q, want %q", got, want)
	}
}

func (tt *transferTerminal) waitShown(t *testing.T, suffix string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for !strings.HasSuffix(tt.shown.String(), suffix) {
		_, p, err := tt.ws.Read(ctx)
		if err != nil {
			t.Fatalf("no %q in %q: %v", suffix, tt.shown.String(), err)
		}
		if p[0] == termOpcodeInput {
			tt.shown.Write(p[1:])
		}
	}
}

func TestTerminalV2_RecordingIsComplete(t *testing.T) {
	store, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testRecordingIsComplete(t, store, "")
}

func TestTerminalV2_RecordingIsComplete_S3(t *testing.T) {
	testRecordingIsComplete(t, objstoretest.S3(t), "complete/")
}

// Keys that the server types again, after output that looked
// like the start of a transfer: the recording has them once, as they were
// typed, and the log and the activities do not.
func TestTerminalV2_KeysTypedAgain(t *testing.T) {
	const password = "s3cret-Pa55"
	logged := captureLog(t)
	store, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := newAgentRouteFixture(t, "agent-rec-again")
	rec := recording.NewWithStore(f.DB, store, "", t.TempDir(), true)
	tt := openRecordedTerminal(t, f, rec, []hostStep{
		{"", "Password: "},
		{password, "**\x18B00000000000000\r\n"},
		{password, "again "},
		{"\r", "\r\n# "},
	})
	tt.waitShown(t, "Password: ")
	for key := range strings.SplitSeq(password, "") {
		tt.write(t, "0"+key)
	}
	tt.waitShown(t, "again ")
	tt.write(t, "0\r")
	tt.waitShown(t, "# ")
	_ = tt.ws.Close(websocket.StatusNormalClosure, "")
	if typed := <-tt.typed; strings.Count(typed, password) != 2 {
		t.Fatalf("the host got %q", typed)
	}
	cast := storedCast(t, store, "")
	if got := castText(t, cast, "i"); got != password+"\r" || !strings.Contains(castText(t, cast, "o"), "again ") {
		t.Errorf("input %q in %s", got, cast)
	}
	tt.audit.Close()
	rows, _, err := f.DB.Activities().List(t.Context(), storage.ActivityFilter{ProjectID: &f.ProjectID})
	if err != nil || len(rows) == 0 {
		t.Fatalf("%d activity rows, %v", len(rows), err)
	}
	activities, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	for what, text := range map[string]string{"log": logged(), "activity log": string(activities)} {
		if strings.Contains(text, password) {
			t.Errorf("the %s has the password: %s", what, text)
		}
	}
}

// lockedBuffer is a buffer for a log that is still written to.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// captureLog returns what the server logs from now on, debug lines too.
func captureLog(t *testing.T) func() string {
	t.Helper()
	var b lockedBuffer
	before := log.L
	log.L = slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { log.L = before })
	return func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.b.String()
	}
}
