package operations

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestContainerLogs(t *testing.T) {
	answer := ran{
		stdout: "2026-01-31T08:00:01.1Z GET / token=hunter2-logs-long\n2026-01-31T08:00:03Z \x1b[32mok\x1b[0m\n2026-01-31T08:00:03Z \n",
		stderr: "2026-01-31T08:00:02.5Z careful\n",
	}
	d := newDockerHost(t, func(string) ran { return answer })
	logs := func(c *Caller, lines, since string) (*ContainerLogs, error) {
		return d.svc.ContainerLogs.Do(t.Context(), c, &ContainerLogsRequest{HostTarget: d.target(), Container: webID, Lines: lines, Since: since})
	}
	text := func(l *ContainerLogs) (out []string) {
		for _, line := range l.Lines {
			out = append(out, line.Text)
		}
		return out
	}
	got, err := logs(d.operator(), "", "")
	if err != nil || !slices.Equal(text(got), []string{"GET / token=hunter2-logs-long", "careful", "ok", ""}) ||
		got.Lines[0].Time != "2026-01-31T08:00:01.1Z" || got.Lines[0].Stderr || !got.Lines[1].Stderr || got.TooLarge || got.Incomplete {
		t.Fatalf("logs = %+v, %v", got, err)
	}
	// Both runtimes are asked for a little more, and the answer begins with
	// that very moment.
	if got, err = logs(d.operator(), "3", "2026-01-31T08:00:02.5Z"); err != nil || !slices.Equal(text(got), []string{"careful", "ok", ""}) {
		t.Errorf("since = %+v, %v", got, err)
	}
	if ran := d.ranCommands(); !slices.Equal(ran, []string{
		"docker logs --timestamps --tail 200 " + webID,
		"docker logs --timestamps --tail 3 --since 2026-01-31T08:00:02.499Z " + webID,
	}) {
		t.Errorf("ran %q", ran)
	}
	// One row for a person who keeps looking.
	if rows := d.rows(t, "container.logs"); len(rows) != 1 {
		t.Errorf("%d rows", len(rows))
	}
	if _, err := logs(d.rest("viewer"), "", ""); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("viewer: %v", err)
	}
	for _, bad := range [][2]string{{"0", ""}, {"5001", ""}, {"x", ""}, {"", "yesterday"}, {"", "--follow"}} {
		if _, err := logs(d.operator(), bad[0], bad[1]); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := d.db.InventoryPolicies().Put(t.Context(), &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	if got, err = logs(d.operator(), "", ""); err != nil || got.MaskedValues != 1 || strings.Contains(got.Lines[0].Text, "hunter2") {
		t.Errorf("masked policy = %+v, %v", got, err)
	}
	// A line of the other output is between those of a key.
	answer = ran{
		stdout: "2026-01-31T08:00:01Z -----BEGIN PRIVATE KEY-----\n2026-01-31T08:00:03Z hunter2\n2026-01-31T08:00:04Z -----END PRIVATE KEY-----\n2026-01-31T08:00:05Z ok\n",
		stderr: "2026-01-31T08:00:02Z careful\n",
	}
	if got, err = logs(d.operator(), "", ""); err != nil || !slices.Equal(text(got), []string{"[redacted]", "careful", "[redacted]", "[redacted]", "ok"}) {
		t.Errorf("a private key = %+v, %v", got, err)
	}
	answer = ran{code: 1, stderr: "Error response from daemon: configured logging driver does not support reading\n"}
	if _, err := logs(d.operator(), "", ""); KindOf(err) != apierror.CodeUpstream || !strings.Contains(err.Error(), "does not support reading") {
		t.Errorf("no log: %v", err)
	}
	if rows := d.rows(t, "container.logs"); len(rows) < 2 || rows[0].Outcome != storage.OutcomeError {
		t.Errorf("a failure has no row of its own: %+v", rows)
	}
}

// A host that never ends: what came is not lost, and nothing keeps waiting.
func TestReadProcess_Ends(t *testing.T) {
	d := newDockerHost(t, func(string) ran { return ran{} })
	links := newLinks()
	links.Register(d.dbA.AgentID, fakeStreamSession(t, func(_ *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{})
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte("one")}})
		_, _ = io.Copy(io.Discard, stream)
	}))
	svc := New(Deps{DB: d.db, Links: links})
	ctx, cancel := context.WithCancel(t.Context())
	var got string
	_, err := svc.readProcess(ctx, d.dbA, authz.AsAgent(), &v2pb.ProcessOpenRequest{Command: "x"}, nil, func(p []byte) { got += string(p); cancel() }, nil)
	if got != "one" || KindOf(err) != apierror.CodeCanceled {
		t.Errorf("read %q, %v", got, err)
	}
}

func TestLogReader(t *testing.T) {
	const stamp = "2026-01-31T08:00:00Z "
	var r logReader
	// Pieces that end in the middle of a line, and one line that is too long.
	for _, piece := range []string{"Emulate Docker CLI\n2026-01-31T", "08:00:00Z a", "b\n" + stamp, strings.Repeat("x", maxLogLine+5), "y\n", stamp + "last"} {
		r.write([]byte(piece))
	}
	r.end()
	if len(r.lines) != 3 || r.lines[0].Text != "ab" || r.lines[0].Cut || !r.lines[1].Cut || len(r.lines[1].Text) != maxLogLine-len(stamp) ||
		r.lines[2].Text != "last" || r.lines[2].Cut || string(r.said) != "Emulate Docker CLI\n" {
		t.Errorf("lines %+v, said %q", r.lines, r.said)
	}

	var big, other logReader
	for i := range 3 * maxLogBytes / 1000 {
		at := time.Unix(int64(i), 0).UTC().Format(time.RFC3339)
		big.write(fmt.Appendf(nil, "%s %d %s\n", at, i, strings.Repeat("x", 1000)))
	}
	other.write([]byte("1970-01-01T00:00:00Z first\n"))
	lines, dropped := mergeLogs(&big, &other, maxLogLines)
	size := 0
	for _, l := range lines {
		size += len(l.Text)
	}
	last := fmt.Sprintf("%d x", 3*maxLogBytes/1000-1)
	if !big.dropped || !dropped || size > maxLogBytes || size < maxLogBytes*9/10 || !strings.HasPrefix(lines[len(lines)-1].Text, last) {
		t.Errorf("%d lines, %d bytes, dropped %v", len(lines), size, dropped)
	}
	if lines, _ := mergeLogs(&big, &other, 2); len(lines) != 2 {
		t.Errorf("%d lines", len(lines))
	}
}

func TestCleanLogText(t *testing.T) {
	for in, want := range map[string]string{
		"plain\ttext 中文":                    "plain\ttext 中文",
		"\x1b[1;31mred\x1b[0m \x1b[2Kx":     "red x",
		"10%\r50%\r100%\r":                  "100%",
		"\x1b]0;title\x07a\x1b]8;;u\x1b\\b": "ab",
		"a\x1b(Bb\x00\x08\x7f\u009bc":       "abc",
		"a\u202eb\u2066c\u2028d":            "abcd",
		"bad \xff\xfe utf-8":                "bad \uFFFD utf-8",
		"cut in a sequence \x1b[":           "cut in a sequence ",
	} {
		if got := cleanLogText(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}
