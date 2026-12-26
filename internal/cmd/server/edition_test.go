package server

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// editionServer runs one of the two programs on a data directory.
type editionServer struct {
	open, sample, work string
	env                []string
}

func (s *editionServer) cmd(bin string, args ...string) *exec.Cmd {
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Env = s.work, s.env
	return cmd
}

// says runs a command that ends, and wants its exit code and texts.
func (s *editionServer) says(t *testing.T, code int, cmd *exec.Cmd, wants ...string) {
	t.Helper()
	out, _ := cmd.CombinedOutput()
	if got := cmd.ProcessState.ExitCode(); got != code {
		t.Errorf("%v: exit %d, want %d:\n%s", cmd.Args[1:], got, code, out)
	}
	for _, want := range wants {
		if !strings.Contains(string(out), want) {
			t.Errorf("%v: no %q in\n%s", cmd.Args[1:], want, out)
		}
	}
}

type running struct {
	api, ops string
	stop     func()
}

func (s *editionServer) start(t *testing.T, bin string, args ...string) running {
	t.Helper()
	listen, ops := freePort(t), freePort(t)
	cmd := s.cmd(bin, args...)
	cmd.Env = append(cmd.Env, "PLATYPUS_LISTEN=127.0.0.1:"+listen, "PLATYPUS_METRICS_LISTEN=127.0.0.1:"+ops)
	logs := startLogged(t, cmd)
	stop := func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			_ = cmd.Wait()
		}
	}
	t.Cleanup(stop)
	waitReady(t, "http://127.0.0.1:"+ops+"/readyz", logs)
	return running{"https://127.0.0.1:" + listen + "/api/v1", "http://127.0.0.1:" + ops, stop}
}

// do sends a request. After the token and a space there may be a proof.
func (r running) do(t *testing.T, method, url, token, body string, out any) int {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // self-signed test server
	}}
	req, _ := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	token, proof, _ := strings.Cut(token, " ")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if proof != "" {
		req.Header.Set("X-Platypus-Sign-In-Proof", proof)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	if text, ok := out.(*string); ok {
		*text = string(data)
	} else if resp.StatusCode != http.StatusOK {
		t.Errorf("%s %s: %d %s", method, url, resp.StatusCode, data)
	} else if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%s %s: %d %s", method, url, resp.StatusCode, data)
	}
	return resp.StatusCode
}

func (r running) signIn(t *testing.T) string {
	t.Helper()
	var in struct {
		SessionToken string `json:"session_token"`
	}
	r.do(t, http.MethodPost, r.api+"/auth/login", "", `{"username":"root","password":"correct horse"}`, &in)
	if in.SessionToken == "" {
		t.Fatal("no sign-in")
	}
	return in.SessionToken
}

type noted struct {
	Notes, Leaders, Restored int
	By                       string
}

// samplePeople goes through the sign-in of the edition.
func samplePeople(t *testing.T, r running, root string) {
	t.Helper()
	var text string
	wants := func(what string, code int, want, method, path, token, body string) {
		t.Helper()
		if got := r.do(t, method, r.api+path, token, body, &text); got != code || !strings.Contains(text, want) {
			t.Errorf("%s: %d %s, want %d %q", what, got, text, code, want)
		}
	}
	var in struct {
		SessionToken string `json:"session_token"`
		User         struct{ ID, Role string }
	}
	wants("nobody", http.StatusForbidden, "no name", http.MethodPost, "/auth/sample", "", `{}`)
	r.do(t, http.MethodPost, r.api+"/auth/sample", "", `{"name":"keep"}`, &in)
	if in.User.Role != "viewer" {
		t.Errorf("signed in as %+v", in)
	}
	keep, session := "/users/"+in.User.ID, in.SessionToken
	wants("no password", http.StatusUnauthorized, "invalid credentials", http.MethodPost, "/auth/login", "", `{"username":"keep","password":"!"}`)
	wants("the session", http.StatusOK, "", http.MethodGet, "/auth/sessions", session, "")
	r.do(t, http.MethodPost, r.api+"/auth/sample", "", `{"name":"ann"}`, &in)
	ann := "/users/" + in.User.ID
	wants("a wrong proof", http.StatusForbidden, "confirmation_required", http.MethodPatch, ann, root+" other", `{"role":"admin"}`)
	wants("the proof", http.StatusOK, "", http.MethodPatch, ann, root+" sample", `{"role":"admin"}`)
	wants("a change it refuses", http.StatusConflict, "this user stays", http.MethodPatch, keep, root+" sample", `{"role":"admin"}`)
	wants("a deletion it refuses", http.StatusConflict, "this user stays", http.MethodDelete, keep, root, `{}`)
	wants("a viewer takes access away", http.StatusForbidden, "", http.MethodPost, "/admin/sample/out", session, `{"name":"root"}`)
	wants("out", http.StatusOK, "", http.MethodPost, "/admin/sample/out", root, `{"name":"keep"}`)
	wants("the session of who is out", http.StatusUnauthorized, "", http.MethodGet, "/auth/sessions", session, "")
	wants("a sign-in of who is out", http.StatusForbidden, "this user is out", http.MethodPost, "/auth/sample", "", `{"name":"keep"}`)
	wants("an administrator without a proof", http.StatusForbidden, "confirmation_required", http.MethodPost, "/admin/sample/out", root, `{"name":"root"}`)
	for range 5 {
		r.do(t, http.MethodPost, r.api+"/auth/sample", "", `{}`, &text)
	}
	wants("too many", http.StatusTooManyRequests, "rate_limited", http.MethodPost, "/auth/sample", "", `{}`)
}

// TestEdition runs an edition that uses every point (testedition), and the
// open one before and after it on the same database.
func TestEdition(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs the server binary")
	}
	dir := t.TempDir()
	build := exec.Command("go", "build", "-o", dir+"/", "../../../cmd/platypus-server", "./testedition")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	s := &editionServer{open: filepath.Join(dir, "platypus-server"), sample: filepath.Join(dir, "testedition"), work: t.TempDir()}
	s.env = append(filteredEnv(), "HOME="+t.TempDir(),
		"PLATYPUS_BOOTSTRAP_ADMIN_USERNAME=root", "PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD=correct horse", "PLATYPUS_BACKUP_PASSWORD=correct horse")
	if pgtest.Enabled() {
		s.env = append(s.env, "PLATYPUS_DATABASE_URL="+pgtest.NewDatabase(t, ""))
	}
	file := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	open := s.start(t, s.open)
	var info map[string]any
	var text string
	open.do(t, http.MethodGet, open.api+"/info", open.signIn(t), "", &info)
	if _, has := info["edition"]; has {
		t.Errorf("the open edition has a name: %v", info)
	}
	if code := open.do(t, http.MethodPost, open.api+"/admin/sample/notes", "", "{}", &text); code != http.StatusNotFound {
		t.Errorf("a route of the edition in the open one: %d %s", code, text)
	}
	open.stop()

	// Settings and commands.
	conf := file("conf.yaml", "sample-note: from the file\n")
	s.says(t, 0, s.cmd(s.sample, "--version"), "(Sample 1)")
	s.says(t, 0, s.cmd(s.sample, "--help"), "--sample-note=TEXT", "PLATYPUS_SAMPLE_TOKEN", "sample say")
	s.says(t, 0, s.cmd(s.sample, "config", "print", "--config", conf, "--sample-token-file", file("token", "hidden words")), "sample-note: from the file", "sample-token: ")
	if out, _ := s.cmd(s.sample, "config", "print", "--sample-token=hidden").CombinedOutput(); bytes.Contains(out, []byte("hidden")) {
		t.Errorf("config print shows a secret:\n%s", out)
	}
	s.says(t, 1, s.cmd(s.sample, "config", "print", "--sample-note="), "--sample-note is empty")
	s.says(t, 1, s.cmd(s.sample, "--sample-note="), "--sample-note is empty")
	s.says(t, 1, s.cmd(s.sample, "--sample-token-file", dir+"/none"), "no such file")
	s.says(t, 3, s.cmd(s.sample, "sample", "say", "hello", "--sample-note=loud"), "sample say <text> hello loud")
	s.says(t, 1, s.cmd(s.sample, "--sample-note=refuse", "--listen=127.0.0.1:0", "--metrics-listen=off"), "the sample edition refuses to start")

	// The server.
	sample := s.start(t, s.sample, "--config", conf)
	token := sample.signIn(t)
	sample.do(t, http.MethodGet, sample.api+"/info", token, "", &info)
	if info["edition"] != "sample.1" {
		t.Errorf("info: %v", info)
	}
	if code := sample.do(t, http.MethodPost, sample.api+"/admin/sample/notes", "", "{}", &text); code != http.StatusUnauthorized {
		t.Errorf("without a sign-in: %d %s", code, text)
	}
	var got noted
	if code := sample.do(t, http.MethodPost, sample.api+"/admin/sample/notes", token, `{"note":"mine "}`, &got); code != http.StatusOK || got != (noted{1, 1, 0, "root"}) {
		t.Errorf("a note: %d %+v", code, got)
	}
	sample.do(t, http.MethodGet, sample.api+"/activities?action=sample.note", token, "", &text)
	if !strings.Contains(text, `"sample.note"`) {
		t.Errorf("not in the activity log: %s", text)
	}
	sample.do(t, http.MethodGet, sample.ops+"/metrics", "", "", &text)
	if !strings.Contains(text, "platypus_sample_notes_total 1") {
		t.Error("the metric is not there")
	}
	sample.do(t, http.MethodGet, sample.api+"/admin/checks", token, "", &text)
	for _, want := range []string{`"name":"sample:notes","state":"warning"`, `"name":"sample:down","state":"unknown"`} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in the server status: %s", want, text)
		}
	}
	samplePeople(t, sample, token)
	sample.stop()

	// From now on the database is of the edition.
	s.says(t, 1, s.cmd(s.open), "belongs to another edition of Platypus")
	if pgtest.Enabled() {
		return // pg_dump makes its backups
	}
	backup := filepath.Join(dir, "backup")
	s.says(t, 0, s.cmd(s.sample, "backup", "-o", backup))
	s.says(t, 1, s.cmd(s.open, "restore", backup, "--replace"), "another edition")
	s.says(t, 0, s.cmd(s.sample, "restore", backup, "--replace"))
	sample = s.start(t, s.sample)
	if sample.do(t, http.MethodPost, sample.api+"/admin/sample/notes", sample.signIn(t), `{}`, &got); got.Restored != 1 || got.Notes != 2 {
		t.Errorf("after the restore: %+v", got)
	}
}
