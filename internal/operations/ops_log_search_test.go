//go:build linux

package operations

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// runHere answers a process stream as an agent does: it runs the program.
func runHere(t *testing.T, arguments *string) func(*v2pb.StreamHeader, io.ReadWriteCloser) {
	return func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		var req v2pb.ProcessOpenRequest
		if err := proto.Unmarshal(hdr.Metadata, &req); err != nil {
			t.Error(err)
		}
		*arguments = strings.Join(req.Args, "\n")
		cmd := exec.Command(req.Command, req.Args...)
		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Error(err)
			return
		}
		_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{Pid: 1})
		go func() {
			defer func() { _ = stdin.Close() }()
			for {
				var f v2pb.ProcessFrame
				if link.ReadFrame(stream, &f) != nil {
					return
				}
				_, _ = stdin.Write(f.GetStdin())
			}
		}()
		out, _ := io.ReadAll(stdout)
		_ = cmd.Wait()
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: out}})
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Exit{Exit: &v2pb.ExitInfo{}}})
	}
}

func TestSearchLogs(t *testing.T) {
	f := newFixture(t)
	links, arguments := newLinks(), ""
	links.Register(f.dbA.AgentID, fakeStreamSession(t, runHere(t, &arguments)))
	f.svc = New(Deps{DB: f.db, Links: links})
	activity.SetRecorder(activity.New(f.db))
	t.Cleanup(func() { activity.SetRecorder(nil) })

	log := filepath.Join(t.TempDir(), "it's $(app).log")
	now := time.Now().UTC().Truncate(time.Second)
	at := func(ago time.Duration) string { return now.Add(-ago).Format("2006-01-02T15:04:05Z ") }
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(log, at(3*time.Minute)+"order [A.*] paid\n"+at(2*time.Minute)+"Error of ORDER [a.*]\n\tat pay.js:1\ncaused by \x1b[31mzap\n"+at(time.Minute)+"API_TOKEN=[a.*]\n"+at(time.Minute)+"API_TOKEN=hunter2 of bob\n")
	var old bytes.Buffer
	z := gzip.NewWriter(&old)
	_, _ = z.Write([]byte(at(26*time.Hour) + "order [a.*] too old\n" + at(10*time.Minute) + "order [a.*] new\n" + at(9*time.Minute) + "order AAA\n"))
	_ = z.Close()
	write(log+".1.gz", old.String())
	write(log+".2.zst", "x")
	if err := f.db.InventoryPolicies().Put(t.Context(), &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}

	hosts := map[string]*LogSearchHost{}
	search := func(c *Caller, change func(*LogSearchRequest)) (*LogSearchEnd, error) {
		req := &LogSearchRequest{
			Project: "A", Agents: []string{f.dbA.AgentID, f.hostA.AgentID}, Text: "[A.*]", Source: LogSourceFile, Name: log,
			Since: now.Add(-time.Hour), Until: now, OnHost: func(h *LogSearchHost) { hosts[h.Hostname] = h },
		}
		if change != nil {
			change(req)
		}
		return f.svc.SearchLogs.Do(t.Context(), c, req)
	}
	operator := *f.callers["operator"]
	operator.Origin = OriginREST
	end, err := search(&operator, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := hosts["db-a"]
	var texts []string
	for _, e := range found.Entries {
		texts = append(texts, e.Source+"|"+e.Text)
	}
	name := filepath.Base(log)
	if want := []string{
		name + "|" + at(2*time.Minute) + "Error of ORDER [a.*]\n\tat pay.js:1\ncaused by zap",
		name + "|" + at(3*time.Minute) + "order [A.*] paid",
		name + ".1.gz|" + at(10*time.Minute) + "order [a.*] new",
	}; !slices.Equal(texts, want) || found.State != "done" || !found.Skipped {
		t.Errorf("found %q, %+v", texts, found)
	}
	// Nothing says that a secret was found by its value.
	if end.Hosts != 2 || end.Entries != 3 || end.MaskedValues != 0 {
		t.Errorf("end = %+v", end)
	}
	if end, err := search(&operator, func(r *LogSearchRequest) { r.Text = "of BOB" }); err != nil || end.MaskedValues != 1 || hosts["db-a"].Entries[0].Text != at(time.Minute)+"API_TOKEN=[redacted] of bob" {
		t.Errorf("a line with a secret: %+v, %v, %+v", end, err, hosts["db-a"])
	}
	if off := hosts["web"]; off.State != "failed" || off.Code != string(apierror.CodeOffline) {
		t.Errorf("offline host = %+v", off)
	}
	if strings.Contains(arguments, "\n[A.*]") {
		t.Error("the text is an argument, which every user of the host can read")
	}

	if _, err := search(f.callers["viewer"], nil); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("viewer: %v", err)
	}
	for _, change := range []func(*LogSearchRequest){
		func(r *LogSearchRequest) { r.Text = "a\nb" },
		func(r *LogSearchRequest) { r.Text = " " },
		func(r *LogSearchRequest) { r.Name = "app.log" },
		func(r *LogSearchRequest) { r.Name = "/var/log/../x" },
		func(r *LogSearchRequest) { r.Source = LogSourceContainer; r.Name = "--help" },
		func(r *LogSearchRequest) { r.Source = LogSourceJournal; r.Name = "-f" },
		func(r *LogSearchRequest) { r.Source = "command" },
		func(r *LogSearchRequest) { r.Since = now.Add(-8 * 24 * time.Hour) },
		func(r *LogSearchRequest) { r.Agents = append(r.Agents, r.Agents[0]) },
	} {
		if _, err := search(&operator, change); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("a bad request: %v", err)
		}
	}
	if _, err := search(&operator, func(r *LogSearchRequest) { r.Agents = []string{f.dbB.AgentID} }); err == nil {
		t.Error("searched a host of another project")
	}

	setLookOnly(t, f.db, f.dbA.AgentID)
	if _, err := search(&operator, nil); err != nil || hosts["db-a"].Code != bulkCodeLookOnly || len(hosts["db-a"].Entries) != 0 {
		t.Errorf("a look-only host: %+v, %v", hosts["db-a"], err)
	}

	rows, _, err := f.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"logs.search"}, FullCommands: true})
	if err != nil {
		t.Fatal(err)
	}
	first := rows[len(rows)-1]
	if first.FullCommand != "[A.*]" || strings.Contains(first.Meta, "[A.*]") || !strings.Contains(first.Meta, "db-a") || !strings.Contains(first.Meta, `"entries":3`) {
		t.Errorf("activity row: text %q, meta %s", first.FullCommand, first.Meta)
	}
}

// Whoever loses the right while a host is read gets nothing of it.
func TestSearchLogs_AccessEnds(t *testing.T) {
	t.Run("the project", func(t *testing.T) {
		searchLosesAccess(t, func(f *fixture, userID string) error {
			return f.db.Projects().RemoveMember(t.Context(), "A", userID)
		})
	})
	t.Run("the host", func(t *testing.T) {
		searchLosesAccess(t, func(f *fixture, userID string) error {
			_, err := f.db.Exec(`UPDATE project_members SET host_tags = '["role=web"]' WHERE user_id = ?`, userID)
			return err
		})
	})
}

func searchLosesAccess(t *testing.T, end func(f *fixture, userID string) error) {
	t.Helper()
	f := newFixture(t)
	links := newLinks()
	operator, now := *f.callers["operator"], time.Now()
	operator.TokenID = "ses_1"
	if err := f.db.AuthTokens().CreateSession(t.Context(), &storage.UserSession{
		TokenID: operator.TokenID, SecretHash: []byte("x"), UserID: operator.UserID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	links.Register(f.dbA.AgentID, fakeStreamSession(t, func(_ *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{Pid: 1})
		if err := end(f, operator.UserID); err != nil {
			t.Error(err)
		}
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte("\x01Fa\n\x01E\nhit\n\x01X\n")}})
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Exit{Exit: &v2pb.ExitInfo{}}})
	}))
	f.svc = New(Deps{DB: f.db, Links: links})
	_, err := f.svc.SearchLogs.Do(t.Context(), &operator, &LogSearchRequest{
		Project: "A", Agents: []string{f.dbA.AgentID}, Text: "hit", Source: LogSourceFile, Name: "/a",
		Since: now.Add(-time.Hour), Until: now, OnHost: func(h *LogSearchHost) { t.Errorf("told %+v", h) },
	})
	if KindOf(err) != apierror.CodeForbidden {
		t.Errorf("answered %v", err)
	}
}

func TestHostNames(t *testing.T) {
	hosts := []*storage.Host{{Hostname: "web-1"}, {Hostname: "web-2"}, {Hostname: "web-3"}}
	for most, want := range map[int]string{100: "web-1, web-2, web-3", 12: "web-1, web-2 and 1 more hosts", 1: "web-1 and 2 more hosts"} {
		if got := firstHostNames(hosts, most); got != want {
			t.Errorf("in %d bytes: %q, want %q", most, got, want)
		}
	}
}

// One search per person, a few per server.
func TestLogSearches(t *testing.T) {
	var l logSearches
	free, err := l.begin(&Caller{UserID: "0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.begin(&Caller{UserID: "0"}); KindOf(err) != apierror.CodeAlreadyRunning {
		t.Errorf("a second one: %v", err)
	}
	for i := 1; i < maxLogSearchesAtServer; i++ {
		if _, err := l.begin(&Caller{UserID: strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.begin(&Caller{UserID: "x"}); KindOf(err) != apierror.CodeUnavailable {
		t.Errorf("one too many: %v", err)
	}
	free()
	if _, err := l.begin(&Caller{UserID: "0"}); err != nil {
		t.Errorf("after the end: %v", err)
	}
}

// When the input ends, so does all that reads the logs. The journal here hangs.
func TestLogSearchScript_Stop(t *testing.T) {
	bin := t.TempDir()
	ran := filepath.Join(bin, "ran")
	if err := syscall.Mkfifo(ran, 0o600); err != nil {
		t.Fatal(err)
	}
	journal := "#!/bin/sh\necho $$ $* > " + ran + "\nexec sleep 600\n"
	if err := os.WriteFile(filepath.Join(bin, "journalctl"), []byte(journal), 0o700); err != nil { // #nosec G306 -- a program
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", `script=$1; shift; eval "$script"`, "platypus-logs", logSearchScript, "journal", "a.service", "1", "2", "5", "60", "1")
	cmd.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH")}
	stdin, _ := cmd.StdinPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(stdin, "a.service\n")
	said, err := os.ReadFile(ran)
	_, args, _ := strings.Cut(string(said), " ")
	if err != nil || args != "--no-pager -a -r -o short-unix --since @1 --until @2 -u a.service\n" {
		t.Fatalf("ran %q, %v", said, err)
	}
	closed := time.Now()
	_ = stdin.Close()
	// This ends only when all that could write to it have ended.
	_, _ = io.Copy(io.Discard, stderr)
	_ = cmd.Wait()
	if took := time.Since(closed); took > 30*time.Second {
		t.Errorf("ended after %s, when its time was over", took)
	}
}
