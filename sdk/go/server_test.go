package platypus

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// The tests here need a server with one agent on this computer: `task test --
// python` starts them and runs these.
func serverHost(t *testing.T) (*Client, *Host) {
	t.Helper()
	address := os.Getenv("PLATYPUS_URL")
	if address == "" {
		t.Skip("PLATYPUS_URL is not set: task test -- python")
	}
	ca, err := os.ReadFile(os.Getenv("PLATYPUS_CA"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(WithServer(address, os.Getenv("PLATYPUS_SESSION")), WithCA(ca))
	if err != nil {
		t.Fatal(err)
	}
	hosts, err := all(c.Hosts(t.Context(), Filter{Status: "online"}))
	if err != nil || len(hosts) != 1 {
		t.Fatalf("hosts = %+v, %v", hosts, err)
	}
	return c, hosts[0]
}

func all[T any](rows func(func(*T, error) bool)) ([]*T, error) {
	var out []*T
	for row, err := range rows {
		if err != nil {
			return out, err
		}
		out = append(out, row)
	}
	return out, nil
}

func TestServerProjectsAndHosts(t *testing.T) {
	c, host := serverHost(t)
	names, err := c.Projects(t.Context())
	if err != nil || len(names) != 1 {
		t.Fatalf("projects = %v, %v", names, err)
	}
	if h, err := c.Project(names[0]).Host(t.Context(), host.Name); err != nil || h.ID != host.ID || h.LastSeen.IsZero() {
		t.Errorf("by name: %+v, %v", h, err)
	}
	if h, err := c.Host(t.Context(), host.ID); err != nil || h.ID != host.ID {
		t.Errorf("by ID: %+v, %v", h, err)
	}
	if _, err := c.Host(t.Context(), "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
	if _, err := c.Project("nothing").Host(t.Context(), host.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another project: %v", err)
	}
	if none, err := all(c.Hosts(t.Context(), Filter{Tags: []string{"no-such-tag"}})); err != nil || len(none) != 0 {
		t.Errorf("hosts with a tag that none has: %v, %v", none, err)
	}
}

func TestServerExec(t *testing.T) {
	_, host := serverHost(t)
	r, err := host.Exec(t.Context(), "sh", "-c", "echo out; echo err >&2; exit 3")
	if err != nil || r.OK || r.ExitCode != 3 || r.Stdout != "out\n" || r.Stderr != "err\n" {
		t.Errorf("result = %+v, %v", r, err)
	}
	if _, err := host.Exec(t.Context(), "/no/such/program"); !errors.Is(err, ErrNotRun) {
		t.Errorf("a program that is not there: %v", err)
	}
}

func TestServerTasks(t *testing.T) {
	c, host := serverHost(t)
	task, err := c.Exec(t.Context(), Filter{Status: "online"}, "sh", "-c", "printf %020000d 0; echo err >&2; exit 3")
	if err != nil {
		t.Fatal(err)
	}
	results, err := all(task.Results(t.Context()))
	if err != nil || len(results) != 1 {
		t.Fatalf("results = %+v, %v", results, err)
	}
	if r := results[0]; r.HostID != host.ID || r.OK || r.State != "failed" || r.ExitCode != 3 || r.Stderr != "err\n" || !r.Truncated || len(r.Stdout) != 16<<10 {
		t.Errorf("result = %+v", r)
	}
	if task, err = c.Task(t.Context(), task.ID); err != nil || !task.Finished || task.Counts["failed"] != 1 {
		t.Errorf("task = %+v, %v", task, err)
	}
	again, err := task.Retry(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Cancel(t.Context()); err != nil {
		t.Errorf("cancel: %v", err)
	}
	if results, err := all(again.Results(t.Context())); err != nil || len(results) != 1 {
		t.Errorf("results of the second = %+v, %v", results, err)
	}
	tasks, err := all(c.Tasks(t.Context()))
	if err != nil || !slices.ContainsFunc(tasks, func(x *Task) bool { return x.ID == again.ID }) {
		t.Errorf("tasks = %+v, %v", tasks, err)
	}
}

func TestServerFiles(t *testing.T) {
	_, host := serverHost(t)
	dir := t.TempDir() // the agent runs on this computer
	local, remote, back := filepath.Join(dir, "local"), filepath.Join(dir, "remote"), filepath.Join(dir, "back")
	content := bytes.Repeat([]byte{0, 0xff, 'a', '\n', 7}, 2<<20) // two parts, and no text
	if err := os.WriteFile(local, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := host.Upload(t.Context(), local, remote); err != nil {
		t.Fatal(err)
	}
	if err := host.Upload(t.Context(), local, remote); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second upload: %v", err)
	}
	if err := host.Upload(t.Context(), local, remote, Replace()); err != nil {
		t.Errorf("an upload that replaces: %v", err)
	}
	if err := host.Download(t.Context(), remote, back); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(back); err != nil || !bytes.Equal(got, content) {
		t.Errorf("%d bytes came back, %v", len(got), err)
	}
	if err := host.Download(t.Context(), remote, back); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second download: %v", err)
	}
	if got, err := host.ReadFile(t.Context(), remote); err != nil || !bytes.Equal(got, content) {
		t.Errorf("read %d bytes, %v", len(got), err)
	}
	if _, err := host.ReadFile(t.Context(), filepath.Join(dir, "none")); err == nil {
		t.Error("read a file that is not there")
	}
}

// losesAnswer drops the answer to the first part of an upload, and breaks the
// first answer to a download off after 1 MiB.
type losesAnswer struct {
	http.RoundTripper
	lost, broke bool
}

func (l *losesAnswer) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := l.RoundTripper.RoundTrip(r)
	switch {
	case err != nil:
	case r.Method == http.MethodPut && !l.lost:
		l.lost = true
		_ = res.Body.Close()
		return nil, io.ErrUnexpectedEOF
	case strings.HasSuffix(r.URL.Path, "/fs/read") && !l.broke:
		l.broke = true
		res.Body = &breaksOff{ReadCloser: res.Body, left: 1 << 20}
	}
	return res, err
}

type breaksOff struct {
	io.ReadCloser
	left int
}

func (b *breaksOff) Read(p []byte) (int, error) {
	if b.left == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n, err := b.ReadCloser.Read(p[:min(len(p), b.left)])
	b.left -= n
	return n, err
}

func TestServerCopiesGoOn(t *testing.T) {
	_, host := serverHost(t)
	ca, err := os.ReadFile(os.Getenv("PLATYPUS_CA"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	bad := &losesAnswer{RoundTripper: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	c, err := New(WithServer(os.Getenv("PLATYPUS_URL"), os.Getenv("PLATYPUS_SESSION")), WithAPI(api.WithTransport(bad)))
	if err != nil {
		t.Fatal(err)
	}
	if host, err = c.Host(t.Context(), host.ID); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	local, remote, back := filepath.Join(dir, "local"), filepath.Join(dir, "remote"), filepath.Join(dir, "back")
	content := bytes.Repeat([]byte("0123456789"), 1<<20)
	if err := os.WriteFile(local, content, 0o600); err != nil {
		t.Fatal(err)
	}
	// The progress starts at 0, only grows, also after a loss, and ends at the size.
	last, size := int64(-1), int64(len(content))
	progress := OnProgress(func(done, total int64) {
		if done < last || last < 0 && done != 0 || total != size {
			t.Errorf("progress %d of %d after %d", done, total, last)
		}
		last = done
	})
	if err := host.Upload(t.Context(), local, remote, progress); err != nil || !bad.lost || last != size {
		t.Fatalf("lost = %v, %v", bad.lost, err)
	}
	last = -1
	if err := host.Download(t.Context(), remote, back, progress); err != nil || !bad.broke || last != size {
		t.Fatalf("broke = %v, %v", bad.broke, err)
	}
	if got, err := os.ReadFile(back); err != nil || !bytes.Equal(got, content) {
		t.Errorf("%d bytes came back, %v", len(got), err)
	}
	project, err := c.ProjectID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.API().ListTransfers(t.Context(), project, &api.ListTransfersQuery{Direction: "download", Q: dir})
	if err != nil || len(list.Items) != 1 || list.Items[0].Status != "done" || list.Items[0].BytesTransferred != int64(len(content)) {
		t.Errorf("transfers = %+v, %v; want one", list, err)
	}
}

func TestServerSmallFilesAndDirectories(t *testing.T) {
	_, host := serverHost(t)
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := host.Upload(t.Context(), empty, filepath.Join(dir, "copy")); err != nil {
		t.Errorf("an empty file: %v", err)
	}
	if got, err := host.ReadFile(t.Context(), filepath.Join(dir, "copy")); err != nil || len(got) != 0 {
		t.Errorf("empty = %q, %v", got, err)
	}
	if err := os.Mkdir(filepath.Join(dir, "many"), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range pageSize + 5 { // two pages
		if err := os.WriteFile(filepath.Join(dir, "many", strings.Repeat("x", i+1)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if files, err := all(host.Files(t.Context(), filepath.Join(dir, "many"))); err != nil || len(files) != pageSize+5 {
		t.Errorf("%d files, %v", len(files), err)
	}
	files, err := all(host.Files(t.Context(), dir))
	i := slices.IndexFunc(files, func(f *File) bool { return f.Name == "many" })
	if err != nil || len(files) != 3 || i < 0 || files[i].Mode != fs.ModeDir|0o700 || files[i].ModTime.IsZero() {
		t.Errorf("files = %+v, %v", files, err)
	}
}

func TestServerAlertsAndProblems(t *testing.T) {
	c, host := serverHost(t)
	if _, err := all(c.Alerts(t.Context(), AlertFilter{State: "open", Severity: "critical,high", Host: host.Name})); err != nil {
		t.Errorf("alerts: %v", err)
	}
	if _, err := all(c.Alerts(t.Context(), AlertFilter{State: "nonsense"})); !api.IsCode(err, api.CodeInvalidArgument) {
		t.Errorf("alerts in a state that there is not: %v", err)
	}
	// There is no alert on a fresh server.
	if err := c.Acknowledge(t.Context(), &Alert{ID: "nothing"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("acknowledge an alert that is not there: %v", err)
	}
	if _, err := all(c.Problems(t.Context(), ProblemFilter{Kind: "services,backups", Severity: "high", Host: host.Name, Tag: "role"})); err != nil {
		t.Errorf("problems: %v", err)
	}
}

func TestServerInstallCommand(t *testing.T) {
	c, _ := serverHost(t)
	strict, err := c.InstallCommand(t.Context(), "linux")
	if err != nil || !strings.Contains(strict, "curl ") || !strings.Contains(strict, "--cacert") || strings.Contains(strict, " -k ") {
		t.Errorf("command = %q, %v", strict, err)
	}
	if skip, err := c.InstallCommand(t.Context(), "linux", SkipTLSVerify()); err != nil || !strings.Contains(skip, " -k ") {
		t.Errorf("without a check = %q, %v", skip, err)
	}
}

func TestServerTerminal(t *testing.T) {
	_, host := serverHost(t)
	term, err := host.Terminal(t.Context(), 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = term.Close() }()
	if _, err := io.WriteString(term, "stty size; exit 7\n"); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(term)
	if err != nil || !strings.Contains(string(out), "30 100") || term.ExitCode != 7 || term.Shell == "" {
		t.Errorf("output = %q, %v; terminal = %+v", out, err, term)
	}
}

func TestServerExamples(t *testing.T) {
	c, host := serverHost(t)
	project, err := c.ProjectID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.API().SetHostTag(t.Context(), project, host.ID, &api.SetHostTagBody{Key: "role", Value: new("web")}); err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) string {
		dir := t.TempDir()
		program := filepath.Join(dir, "example")
		if out, err := exec.Command("go", "build", "-o", program, "./examples/"+name).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		cmd := exec.Command(program, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PLATYPUS_SERVER="+os.Getenv("PLATYPUS_URL"), "PLATYPUS_TOKEN="+os.Getenv("PLATYPUS_SESSION"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
		return string(out)
	}
	if out := run("list-hosts"); out != host.Name+" online\n" {
		t.Errorf("list-hosts: %s", out)
	}
	if out := run("guide", host.Name); !strings.HasPrefix(out, "0 ") || !strings.Contains(out, host.Name+" succeeded ") || !strings.Contains(out, "Filesystem") {
		t.Errorf("guide: %s", out)
	}
	if out := run("reference", host.Name); !strings.Contains(out, host.Name+" linux") || !strings.Contains(out, "curl ") {
		t.Errorf("reference: %s", out)
	}
}
