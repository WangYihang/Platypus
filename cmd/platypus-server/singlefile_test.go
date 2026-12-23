package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestSingleFileFirstRun builds platypus-server and starts it with no
// flags from an empty directory: nothing but the binary. It must
// create its own state, become ready, and answer agent-binary requests
// with a clear 503 rather than crash, since a dev build has neither
// geo data nor agent binaries nor a release to fetch them from.
func TestSingleFileFirstRun(t *testing.T) {
	t.Parallel() // with TestTerminalEndsWithTheAccess, which mostly waits
	if testing.Short() {
		t.Skip("builds and runs the server binary")
	}
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "platypus-server")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	out, err := exec.Command(bin, "--version").CombinedOutput()
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(out)), "v0.0.0-dev") {
		t.Fatalf("--version = %q, %v", out, err)
	}

	work := t.TempDir()
	home := t.TempDir()
	listen, ops := freePort(t), freePort(t)
	cmd := exec.Command(bin)
	cmd.Dir = work
	// Only the two ports are pinned, so parallel test runs don't
	// collide; HOME / XDG point at empty dirs so no geo data is found.
	cmd.Env = append(filteredEnv(),
		"HOME="+home,
		"XDG_DATA_HOME="+filepath.Join(home, "share"),
		"PLATYPUS_LISTEN=127.0.0.1:"+listen,
		"PLATYPUS_METRICS_LISTEN=127.0.0.1:"+ops,
	)
	logs := startLogged(t, cmd)
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
	})

	waitReady(t, "http://127.0.0.1:"+ops+"/readyz", logs)

	for _, f := range []string{"data/platypus.db", "data/ca.kek", "data/bootstrap.secret"} {
		if _, err := os.Stat(filepath.Join(work, f)); err != nil {
			t.Errorf("first run did not create %s: %v", f, err)
		}
	}
	if !strings.Contains(logs.String(), `"bootstrap_url":"https://`) {
		t.Errorf("no bootstrap URL logged:\n%s", logs.String())
	}

	// No agent binaries anywhere: install downloads fail with a reason.
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // self-signed test server
	}}
	resp, err := client.Get("https://127.0.0.1:" + listen + "/v1/artifacts/linux/amd64/latest")
	if err != nil {
		t.Fatalf("artifact request: %v\n%s", err, logs.String())
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var msg struct{ Error string }
	_ = json.Unmarshal(body, &msg)
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(msg.Error, "agent binaries unavailable") {
		t.Errorf("artifact = %d %s; want 503 naming the missing agent binaries", resp.StatusCode, body)
	}
	if cmd.ProcessState != nil {
		t.Fatalf("server exited:\n%s", logs.String())
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

// filteredEnv drops PLATYPUS_* settings inherited from the caller.
func filteredEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PLATYPUS_") {
			env = append(env, kv)
		}
	}
	return env
}

// syncBuffer collects process output for failure messages.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) add(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.WriteString(line + "\n")
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func startLogged(t *testing.T, cmd *exec.Cmd) *syncBuffer {
	t.Helper()
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	logs := &syncBuffer{}
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			logs.add(sc.Text())
		}
	}()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pw.Close() })
	return logs
}

func waitReady(t *testing.T, url string, logs *syncBuffer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("%s never became ready:\n%s", url, logs.String())
}
