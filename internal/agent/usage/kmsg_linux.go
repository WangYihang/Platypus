package usage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// readKernelLog returns what the kernel itself wrote to its log, the
// oldest entry first.
func readKernelLog() ([]logRecord, error) {
	// Not with os.Open, which waits for new entries at the end.
	fd, err := unix.Open("/dev/kmsg", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(fd) }()
	var now unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &now); err != nil {
		return nil, err
	}
	boot := bootID(procDir)
	var out []logRecord
	buf := make([]byte, 16<<10) // more than an entry can have
	for {
		n, err := unix.Read(fd, buf)
		switch {
		case errors.Is(err, unix.EPIPE), errors.Is(err, unix.EINTR):
			continue // EPIPE: entries were overwritten; the next is the oldest left
		case errors.Is(err, unix.EAGAIN), err == nil && n == 0:
			return out, nil
		case err != nil:
			return nil, err
		}
		if seq, at, text, ok := parseLogRecord(string(buf[:n])); ok {
			out = append(out, logRecord{boot: boot, seq: seq, age: time.Duration(now.Nano()) - at, text: text})
		}
	}
}

// bootID is another one each time the host starts.
func bootID(proc string) string {
	raw, _ := os.ReadFile(filepath.Join(proc, "sys/kernel/random/boot_id")) //nolint:gosec // G304: a constant name
	return strings.TrimSpace(string(raw))
}
