package ending

import (
	"os/signal"
	"syscall"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Where a file can be made but not written, as on a full disk, a stop that is
// refused leaves nothing that keeps the agent from starting later.
func TestStopOnAFullDisk(t *testing.T) {
	h := newTestHost(t, supervisor{})
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(syscall.SIGXFSZ)
	defer signal.Reset(syscall.SIGXFSZ)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 0, Max: was.Max}); err != nil {
		t.Fatal(err)
	}
	r := h.do(ask(v2pb.AgentEndRequest_ACTION_STOP))
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	if stopped := Stopped(h.Data) != ""; stopped != (r.GetError() == "") {
		t.Errorf("answer %v, but stopped: %v", r, stopped)
	}
}
