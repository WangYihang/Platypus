package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/ending"
	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/pkg/options"
)

const (
	serviceName        = ending.ServiceName
	serviceDescription = "Connects this computer to its Platypus server, which manages it."
	// serviceWait is for the service to start or stop.
	serviceWait = time.Minute
	// serviceRetry is for a service that is just starting, or that has
	// stopped but still has its program open.
	serviceRetry = 15 * time.Second
	// serviceStopTimeout ends an agent that does not stop by itself.
	serviceStopTimeout = 15 * time.Second

	serviceLogBytes   = 10 << 20
	serviceLogBackups = 2
)

// servicePaths are where the service has its binary and its data. They come
// from Windows, not from the environment, which the user can change.
func servicePaths() (program, data string, err error) {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", "", err
	}
	shared, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(programs, "Platypus"), filepath.Join(shared, "Platypus", "agent"), nil
}

// installAgain installs the service with its data as they are.
func installAgain(opts *options.Options) error {
	opts.Service = "install"
	return manageService(opts)
}

// manageService does --service.
func manageService(opts *options.Options) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("--service needs administrator rights: run it in a PowerShell that was started with \"Run as administrator\"")
	}
	program, data, err := servicePaths()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to the service manager: %w", err)
	}
	defer func() { _ = m.Disconnect() }()
	if opts.Service == "remove" {
		return removeService(m, program, data)
	}
	// On stdout: PowerShell takes a line on stderr for a failure.
	log.SetHandler(log.NewHandler(os.Stdout, "text"))
	return installService(m, opts, program, data)
}

// installService makes the service and starts it. The directories come
// first, then an identity that has linked to the server once, so that a
// token or an address that is wrong is reported here and leaves no service.
func installService(m *mgr.Mgr, opts *options.Options, program, data string) (err error) {
	for _, dir := range []string{filepath.Dir(data), data, program} {
		if err := agent.PrivateDir(dir); err != nil {
			return err
		}
	}
	lock := newInstanceLock(log.L, data)
	o, same := forSameServer(opts, data)
	if same {
		opts = &o
		// It runs, and gets the new address by being installed again.
		if err := stopInstalled(m); err != nil {
			return err
		}
		defer func() {
			if err != nil { // as it was
				lock.release()
				if startInstalled(m) {
					err = withOldService(err, readServers(data))
				}
			}
		}()
	}
	if err := lock.acquire(instanceLockWait); err != nil {
		return err
	}
	// A service that the server refuses, and Windows starts again and again,
	// keeps its program open. Now, as an error costs no token yet.
	if err := stopInstalled(m); err != nil {
		return fmt.Errorf("nothing was installed, and the token can still be used: %w", err)
	}
	old := agent.ResolveIdentityDir(opts.DataDir)
	taken := false
	if !sameDir(old, data) {
		var err error
		var oldLock *instanceLock
		// Held until this process ends.
		if taken, oldLock, err = takeOverIdentity(log.L, old, data); err != nil {
			return err
		}
		defer oldLock.release()
	}
	pending, joins := false, false
	err = lookOnlyFromCommand(data)
	if err == nil {
		joins, err = leaveJoinKey(opts, data)
	}
	if err == nil && !joins {
		pending, err = enrollForService(opts, data, func() { taken, same = false, false })
	}
	if err != nil {
		if taken {
			// Not to be in the way of the next try.
			_ = os.RemoveAll(data)
			err = fmt.Errorf("%w (with the identity from %s; to enroll as a new host, delete that directory)", err, old)
		}
		return fmt.Errorf("no service was installed: %w", err)
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	bin := filepath.Join(program, agentBinaryName())
	if !sameDir(exe, bin) {
		// Windows may have started the service once more by now.
		if err := retry(serviceRetry, func() error {
			if err := stopInstalled(m); err != nil {
				return err
			}
			return copyRunningBinary(exe, bin)
		}); err != nil {
			return fmt.Errorf("copy the agent to %s: %w. The host is enrolled; the service still has its old program", program, err)
		}
	}
	s, err := registerService(m, bin, data, refusals(opts))
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	lock.release()
	if err := ending.Start(data); err != nil {
		return err
	}
	if err := startService(s); err != nil {
		return fmt.Errorf("start the service %s: %w", serviceName, err)
	}
	if err := waitForState(s, svc.Running); err != nil {
		return err
	}
	fmt.Printf("platypus-agent: installed as the service %s, which starts with Windows. Log: %s\n",
		serviceName, filepath.Join(data, serviceLogDir, "agent.log"))
	if joins {
		fmt.Println("platypus-agent: the service joins with the join key now, and goes on until that works. Its log says what it tries")
	}
	if same {
		fmt.Printf("platypus-agent: this host already had an agent of this server. It keeps its record and now uses the address %s. The %s was not used.\n", serverOf(opts), given(opts))
	}
	if pending {
		fmt.Println("platypus-agent: an administrator has to approve this host in the web UI")
	}
	if taken {
		fmt.Printf("platypus-agent: this is the same host as before. The service does not use %s; delete it once the host is online in the web UI\n", old)
	}
	return nil
}

// lookOnlyFromCommand sets the host to look only if the command asked for it:
// the service does not get the command's environment.
func lookOnlyFromCommand(data string) error {
	if !lookOnlyEnvRequested() {
		return nil
	}
	if err := lookonly.Enable(data, time.Now(), false); err != nil {
		return fmt.Errorf("the token can still be used: set the host to look only: %w", err)
	}
	return nil
}

// startInstalled starts the service, if there is one, and reports whether it did.
func startInstalled(m *mgr.Mgr) bool {
	s, err := m.OpenService(serviceName)
	if err != nil {
		return false
	}
	defer func() { _ = s.Close() }()
	if err := startService(s); err != nil {
		fmt.Printf("platypus-agent: the service %s does not start again: %v\n", serviceName, err)
		return false
	}
	return true
}

// stopInstalled stops the service, if there is one.
func stopInstalled(m *mgr.Mgr) error {
	s, err := m.OpenService(serviceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open the service %s: %w", serviceName, err)
	}
	defer func() { _ = s.Close() }()
	return stopService(s)
}

func stopService(s *mgr.Service) error {
	// Windows refuses it for a moment while the service starts.
	if err := retry(serviceRetry, func() error {
		_, err := s.Control(svc.Stop)
		if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return nil
		}
		return err
	}); err != nil {
		return fmt.Errorf("stop the service %s: %w", serviceName, err)
	}
	return waitForState(s, svc.Stopped)
}

// startService starts s anew if Windows was faster: that process may have the
// settings from before.
func startService(s *mgr.Service) error {
	err := s.Start()
	if !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return err
	}
	if err := stopService(s); err != nil {
		return err
	}
	return s.Start()
}

// enrollForService links once with the identity in data, enrolling first
// if need be, which it tells enrolled. pending is a host that waits for its approval.
func enrollForService(opts *options.Options, data string, enrolled func()) (pending bool, err error) {
	if err := expandInstallBundle(opts); err != nil {
		return false, err
	}
	prepareInstallToken(log.L, opts)
	servers := knownServers(log.L, opts, data)
	if err := checkInputs(opts, data, agent.HasPersistedIdentity); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	bootstrap := bootstrapOptions(opts, data)
	bootstrap.ReenrollExpired, bootstrap.OnEnrolled = true, enrolled
	bootstrap.ReenrollRefused = true
	sess, err := agent.BootstrapV2(ctx, bootstrap)
	if pending = errors.Is(err, link.ErrPendingApproval); err != nil && !pending {
		return false, err
	}
	if sess != nil {
		_ = sess.Close()
	}
	rememberServer(log.L, opts, data)
	servers.linked()
	return pending, agent.AddTLSCA(data, opts.TLSCAPEM)
}

// registerService creates the service, or opens the one that is there: its
// settings are the same for every agent, but for what it refuses.
func registerService(m *mgr.Mgr, bin, data string, refused []string) (*mgr.Service, error) {
	s, err := m.OpenService(serviceName)
	if err == nil {
		if err := updateRefusals(s, refused); err != nil {
			_ = s.Close()
			return nil, err
		}
	} else {
		args, _ := keepRefusals([]string{"--data-dir", data}, refused)
		// CreateService quotes the path of bin.
		s, err = m.CreateService(serviceName, bin, mgr.Config{
			StartType:   mgr.StartAutomatic,
			DisplayName: "Platypus agent",
			Description: serviceDescription,
		}, args...)
		if err != nil {
			return nil, fmt.Errorf("create the service %s: %w", serviceName, err)
		}
	}
	// Also how a new version starts after an upgrade (see restartFn).
	err = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Minute},
	}, uint32(time.Hour/time.Second))
	if err == nil {
		err = s.SetRecoveryActionsOnNonCrashFailures(true)
	}
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("let Windows restart the service %s: %w", serviceName, err)
	}
	return s, nil
}

// updateRefusals adds refused to a service that exists.
func updateRefusals(s *mgr.Service, refused []string) error {
	c, err := s.Config()
	if err != nil {
		return fmt.Errorf("read the settings of the service %s: %w", serviceName, err)
	}
	had, err := windows.DecomposeCommandLine(c.BinaryPathName)
	if err != nil {
		return fmt.Errorf("read the command line of the service %s: %w", serviceName, err)
	}
	args, kept := keepRefusals(had, refused)
	for _, flag := range kept {
		fmt.Printf("platypus-agent: the service keeps %s. To lift it, remove the service and install it again\n", flag)
	}
	if len(args) == len(had) {
		return nil
	}
	c.BinaryPathName = windows.ComposeCommandLine(args)
	if err := s.UpdateConfig(c); err != nil {
		return fmt.Errorf("add %s to the service %s: %w", strings.Join(refused, " "), serviceName, err)
	}
	return nil
}

func waitForState(s *mgr.Service, want svc.State) error {
	for deadline := time.Now().Add(serviceWait); ; time.Sleep(200 * time.Millisecond) {
		status, err := s.Query()
		if err != nil {
			return fmt.Errorf("ask for the state of the service %s: %w", serviceName, err)
		}
		if status.State == want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the service %s is in state %d after %s, not %d", serviceName, status.State, serviceWait, want)
		}
	}
}

// removeService deletes the service and its data. Its program directory
// stays: this process runs from there.
func removeService(m *mgr.Mgr, program, data string) error {
	s, err := m.OpenService(serviceName)
	switch {
	case errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST):
	case err != nil:
		return fmt.Errorf("open the service %s: %w", serviceName, err)
	default:
		defer func() { _ = s.Close() }()
		// Deleted first, so that Windows does not start it again.
		if err := s.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			return fmt.Errorf("delete the service %s: %w", serviceName, err)
		}
		if err := stopService(s); err != nil {
			return err
		}
	}
	// Not through a link, and nothing that is not the service's.
	for _, dir := range []string{filepath.Dir(data), data} {
		if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
			break
		}
		if err := agent.PrivateDir(dir); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(data); err != nil {
		return fmt.Errorf("delete the data: %w", err)
	}
	_ = os.Remove(filepath.Dir(data)) // unless something else is there
	fmt.Printf("platypus-agent: the service %s and its data are gone. Delete %s, and the host in the web UI\n", serviceName, program)
	return nil
}

// warnWindowOnly tells who runs the install command without administrator
// rights that the agent, which starts now, ends with the window.
func warnWindowOnly(opts *options.Options) {
	if opts.Token == "" || inService() || windows.GetCurrentProcessToken().IsElevated() {
		return
	}
	fmt.Fprintln(os.Stderr, "platypus-agent: not started as administrator: the agent runs in this window only and will not start again after a reboot; "+
		"to install it as a service, run a new install command in a PowerShell that was started with \"Run as administrator\"")
}

// inService reports whether Windows started this process as a service.
func inService() bool {
	yes, err := svc.IsWindowsService()
	return err == nil && yes
}

// runAsService runs the agent for the service manager, if that started this
// process, and reports whether it did.
func runAsService(opts *options.Options) bool {
	if !inService() {
		return false
	}
	logTo, err := openServiceLogs(filepath.Join(agent.ResolveIdentityDir(opts.DataDir), serviceLogDir))
	if err != nil {
		os.Exit(1)
	}
	if err := svc.Run(serviceName, agentService{func(ctx context.Context) bool { return run(ctx, opts, logTo) }}); err != nil {
		slog.Error("service", slog.String("error", err.Error()))
		os.Exit(1)
	}
	return true
}

// openServiceLogs opens agent.log in dir, and stderr.log for the few lines
// that go to stderr, crashes included, which a service does not have.
func openServiceLogs(dir string) (*log.RotatingFile, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	logTo, err := log.OpenRotating(filepath.Join(dir, "agent.log"), serviceLogBytes, serviceLogBackups)
	if err != nil {
		return nil, err
	}
	stderr := filepath.Join(dir, "stderr.log")
	if fi, err := os.Stat(stderr); err == nil && fi.Size() > serviceLogBytes {
		_ = os.Remove(stderr)
	}
	if f, err := os.OpenFile(stderr, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil { //nolint:gosec // G304: the agent's own directory
		os.Stderr = f
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	}
	return logTo, nil
}

// closeLogs closes what openServiceLogs opened.
func closeLogs(logTo io.Writer) {
	if f, ok := logTo.(*log.RotatingFile); ok {
		_ = f.Close()
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		_ = os.Stderr.Close()
	}
}

// isServiceProgram reports whether installService put program where it is.
func isServiceProgram(program string) bool {
	dir, _, err := servicePaths()
	return err == nil && inService() && sameDir(filepath.Dir(program), dir)
}

// agentService answers the service manager while run is the agent.
type agentService struct {
	run func(ctx context.Context) (stopped bool)
}

// Execute implements svc.Handler. An agent that ends by itself is a failure,
// also with an os.Exit in run: Windows then starts it again. One that the
// server stopped is not.
func (s agentService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan uint32, 1)
	go func() {
		if s.run(ctx) {
			done <- 0
		} else {
			done <- 1
		}
	}()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case code := <-done:
			return false, code
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: uint32(serviceStopTimeout / time.Millisecond)}
				cancel()
				select {
				case <-done:
				case <-time.After(serviceStopTimeout):
				}
				return false, 0
			}
		}
	}
}

// restartFn starts the new binary by failing: the service manager starts the
// service again. Nothing does that for an agent that is no service.
func restartFn(_ *options.Options, _ string) func() error {
	if !inService() {
		return nil
	}
	return func() error {
		os.Exit(1)
		return nil
	}
}
