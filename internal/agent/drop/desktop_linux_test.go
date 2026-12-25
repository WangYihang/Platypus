package drop

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestMain is also the VNC server of TestDesktop.
func TestMain(m *testing.M) {
	if os.Getenv("DROP_TEST_SERVER") == "" {
		os.Exit(m.Run())
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	fmt.Println(l.Addr().(*net.TCPAddr).Port)
	_, _ = io.Copy(io.Discard, os.Stdin)
	_ = l.Close()
}

// runServer runs this test program under a name, and returns its port.
func runServer(t *testing.T, name string) (port uint32) {
	t.Helper()
	self, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, self, 0o700); err != nil { //nolint:gosec // a program
		t.Fatal(err)
	}
	cmd := exec.Command(path)
	cmd.Env = []string{"DROP_TEST_SERVER=1"}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = cmd.Wait() })
	if _, err := fmt.Fscan(out, &port); err != nil {
		t.Fatal(err)
	}
	return port
}

func TestDesktop(t *testing.T) {
	person := isPerson(uint32(os.Geteuid())) //nolint:gosec // G115: an id
	for name, known := range map[string]bool{"Xvnc": true, "qemu-system-x86_64": false} {
		r := ofDesktop(t.Context(), &v2pb.DropDesktop{Protocol: "vnc", Port: runServer(t, name)})
		if r.GetProgram() != name {
			t.Errorf("%s: %v", name, r)
		}
		if sure := person && known; r.GetSure() != sure || !sure && (r.GetWhy() != whyServer || r.GetPlace().GetFolder() != "") {
			t.Errorf("%s: %v", name, r)
		}
		for _, p := range r.GetPeople() {
			if p.GetUser() == "root" {
				t.Errorf("%s: root is proposed", name)
			}
		}
	}
	if r := ofDesktop(t.Context(), &v2pb.DropDesktop{Protocol: "vnc", Port: 1}); r.GetSure() {
		t.Errorf("nobody listens: %v", r)
	}
}

func TestListener(t *testing.T) {
	const head = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	line := func(address, state string, uid, inode int) string {
		return fmt.Sprintf("   0: %s:170C 00000000:0000 %s 00000000:00000000 00:00000000 00000000  %d        0 %d 1 0 100 0 0 10 0\n", address, state, uid, inode)
	}
	const port = 0x170c
	for name, tc := range map[string]struct {
		table string
		uid   uint32
		inode string
	}{
		"on all addresses":            {line("00000000", "0A", 1001, 5), 1001, "5"},
		"on this host goes first":     {line("00000000", "0A", 1001, 5) + line(thisHost, "0A", 1002, 6), 1002, "6"},
		"on this host, IPv6":          {line("0000000000000000FFFF0000"+thisHost, "0A", 1002, 6), 1002, "6"},
		"on all addresses, IPv6":      {line("00000000000000000000000000000000", "0A", 1001, 5), 1001, "5"},
		"on another address":          {line("0A7F0001", "0A", 1001, 5), 0, ""},
		"a connection and no program": {line(thisHost, "01", 1001, 5), 0, ""},
	} {
		uid, inode, found := listener(head+tc.table, port)
		if uid != tc.uid || inode != tc.inode || found != (tc.inode != "") {
			t.Errorf("%s: %d %q %v", name, uid, inode, found)
		}
		if _, _, found := listener(head+tc.table, port+1); found {
			t.Errorf("%s: found at another port", name)
		}
	}
}

func TestDownloads(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".config/user-dirs.dirs")
	if got := downloads(home); got != home+"/Downloads" {
		t.Error(got)
	}
	if got := downloads(home + "/none"); got != "" {
		t.Error("without a home:", got)
	}
	if err := os.Mkdir(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		"# comment\nXDG_DESKTOP_DIR=\"$HOME/桌面\"\nXDG_DOWNLOAD_DIR=\"$HOME/下载\"\n": home + "/下载",
		`XDG_DOWNLOAD_DIR="/data/a \"b\" \$c"`:                                     `/data/a "b" $c`,
		`XDG_DOWNLOAD_DIR="$HOME"`:                                                 home,
		`XDG_DOWNLOAD_DIR="$HOMER/x"`:                                              home + "/Downloads",
		`XDG_DOWNLOAD_DIR="relative"`:                                              home + "/Downloads",
		`XDG_DOWNLOAD_DIR=""`:                                                      home + "/Downloads",
	} {
		if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := downloads(home); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(config, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := downloads(home); got != home+"/Downloads" { // and does not wait
		t.Error("a pipe:", got)
	}
}
