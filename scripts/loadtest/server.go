package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	serverAddr  = "127.0.0.1:19443"
	metricsAddr = "127.0.0.1:19464"
	adminName   = "admin"
	// password is for every user of a throwaway server on this machine,
	// enrolToken for its agents.
	password   = "loadtest-Loadtest-1"
	enrolToken = "plt_loadtest.MFRGGZDFMZTWQ2LKNNWG23TPOA"
)

// masterKey encrypts what the server and the generator store encrypted.
var masterKey = strings.Repeat("a5", 32)

// server is a running server process.
type server struct {
	cmd     *exec.Cmd
	started time.Time
	done    chan error
}

// startServer runs bin on dataDir, and on the PostgreSQL database dsn
// unless it is empty, with settings, which are environment variables. It
// returns before the server answers.
func startServer(bin, dataDir, dsn, logPath string, settings ...string) (*server, error) {
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = logFile.Close() }()
	cmd := exec.Command(bin) //nolint:gosec // G204: the binary the caller asked to measure
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Env = append(withoutPlatypus(os.Environ()),
		"PLATYPUS_EXTERNAL_ADDR="+serverAddr, "PLATYPUS_LISTEN="+serverAddr, "PLATYPUS_METRICS_LISTEN="+metricsAddr,
		"PLATYPUS_DATA_DIR="+dataDir, "PLATYPUS_DATABASE_URL="+dsn, "PLATYPUS_CA_KEK="+masterKey,
		"PLATYPUS_BOOTSTRAP_ADMIN_USERNAME="+adminName, "PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD="+password, "PLATYPUS_BOOTSTRAP_PROJECT=default",
		"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN="+enrolToken, "PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_AUTO_APPROVE=true",
	)
	cmd.Env = append(cmd.Env, settings...)
	s := &server{cmd: cmd, started: time.Now(), done: make(chan error, 1)}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { s.done <- cmd.Wait() }()
	return s, nil
}

// withoutPlatypus drops the caller's own settings for a server.
func withoutPlatypus(env []string) []string {
	var out []string
	for _, e := range env {
		if !strings.HasPrefix(e, "PLATYPUS_") {
			out = append(out, e)
		}
	}
	return out
}

// ready waits until the server answers, however long its migrations take.
func (s *server) ready(ctx context.Context) error {
	for {
		resp, err := http.Get("http://" + metricsAddr + "/readyz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case err := <-s.done:
			s.done <- err
			return fmt.Errorf("the server ended: %w", ended(err))
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// ended is why a process that should still run does not.
func ended(err error) error {
	if err == nil {
		return errors.New("exit status 0")
	}
	return err
}

// stop asks the server to end and waits for it.
func (s *server) stop() error {
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-s.done:
		s.done <- err
		return err
	case <-time.After(2 * time.Minute):
		_ = s.cmd.Process.Kill()
		return errors.New("the server did not end within 2 minutes")
	}
}

// profile saves one of the server's own profiles.
func (s *server) profile(name, path string) error {
	resp, err := http.Get("http://" + metricsAddr + "/debug/pprof/" + name)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("profile %s: %s", name, resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// usage is what processes and the machine have used so far.
type usage struct {
	took    time.Duration
	at      time.Time
	server  time.Duration
	self    time.Duration
	machine time.Duration
	traffic int64
}

// jiffy is the unit of the CPU times in /proc.
const jiffy = 10 * time.Millisecond

func (s *server) usage(t *traffic) (usage, error) {
	u := usage{at: time.Now()}
	if t != nil {
		u.traffic = t.bytes.Load()
	}
	var err error
	if u.server, err = processCPU(s.cmd.Process.Pid, true); err != nil {
		return u, err
	}
	// Without its children: a server that ended is one.
	if u.self, err = processCPU(os.Getpid(), false); err != nil {
		return u, err
	}
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return u, err
	}
	line, _, _ := bytes.Cut(raw, []byte("\n"))
	// user nice system idle iowait irq softirq: all but the idle ones.
	for i, f := range strings.Fields(string(line))[1:8] {
		if n, _ := strconv.ParseInt(f, 10, 64); i != 3 && i != 4 {
			u.machine += time.Duration(n) * jiffy
		}
	}
	return u, nil
}

// processCPU is what pid used, and with children what the programs did that it
// ran and waited for.
func processCPU(pid int, children bool) (time.Duration, error) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, err
	}
	// The name, in brackets, may have spaces.
	fields := strings.Fields(string(raw[bytes.LastIndexByte(raw, ')')+1:]))
	user, _ := strconv.ParseInt(fields[11], 10, 64)
	system, _ := strconv.ParseInt(fields[12], 10, 64)
	if !children {
		return time.Duration(user+system) * jiffy, nil
	}
	childUser, _ := strconv.ParseInt(fields[13], 10, 64)
	childSystem, _ := strconv.ParseInt(fields[14], 10, 64)
	return time.Duration(user+system+childUser+childSystem) * jiffy, nil
}

// What /proc says about a process: its memory in RAM now, and the highest.
const (
	memoryNow     = "VmRSS:"
	memoryHighest = "VmHWM:"
)

func memoryMB(pid int, which string) float64 {
	f, err := os.Open(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if rest, ok := strings.CutPrefix(sc.Text(), which); ok {
			kb, _ := strconv.ParseFloat(strings.Fields(rest)[0], 64)
			return kb / 1024
		}
	}
	return 0
}

// watchMemory notes the highest memory of a process until the returned
// function is called.
func watchMemory(pid int) func() float64 {
	stop := make(chan struct{})
	var highest float64
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			highest = max(highest, memoryMB(pid, memoryNow))
			select {
			case <-stop:
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	})
	return func() float64 { close(stop); wg.Wait(); return highest }
}

// machine describes this computer for the report.
func machine() string {
	model := "unknown CPU"
	if raw, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for line := range strings.Lines(string(raw)) {
			if name, value, _ := strings.Cut(line, ":"); strings.TrimSpace(name) == "model name" {
				model = strings.TrimSpace(value)
				break
			}
		}
	}
	memory := "?"
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		if fields := strings.Fields(string(raw)); len(fields) > 1 {
			kb, _ := strconv.ParseFloat(fields[1], 64)
			memory = fmt.Sprintf("%.0f", kb/1024/1024)
		}
	}
	return fmt.Sprintf("%d × %s, %s GiB memory", numCPU(), model, memory)
}

// person is someone signed in to the web UI, with their own connection.
type person struct {
	token string
	http  *http.Client
}

func (p *person) do(ctx context.Context, method, path string, body, answer any) error {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+serverAddr+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s: %.200s", method, path, resp.Status, raw)
	}
	if answer == nil {
		return nil
	}
	return json.Unmarshal(raw, answer)
}

func signIn(ctx context.Context, client *http.Client, name string) (*person, error) {
	p := &person{http: client}
	var answer struct {
		Token string `json:"session_token"`
	}
	err := p.do(ctx, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": name, "password": password}, &answer)
	p.token = answer.Token
	return p, err
}
