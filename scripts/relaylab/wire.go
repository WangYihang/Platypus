//go:build linux

package main

import (
	"errors"
	"flag"
	"math/rand/v2"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// runWire is a slow and lossy line between two networks: two TUN devices, one
// for each end, and between them a rate, a delay, a queue and loss. It works
// on packets, so TCP meets what it meets on a real line.
func runWire(args []string) error {
	fs := flag.NewFlagSet("wire", flag.ExitOnError)
	rate := fs.Float64("mbit", 20, "Mbit/s in each direction")
	delay := fs.Duration("delay", 20*time.Millisecond, "one way")
	queue := fs.Duration("queue", 200*time.Millisecond, "the longest wait before the line drops")
	loss := fs.Float64("loss", 0, "share of packets lost, in percent")
	a := fs.String("a", "srv 10.9.0.1", "network and address of one end")
	b := fs.String("b", "rel1 10.9.0.2", "and of the other")
	_ = fs.Parse(args)
	ta, err := tun("wirea", *a, *b)
	if err != nil {
		return err
	}
	tb, err := tun("wireb", *b, *a)
	if err != nil {
		return err
	}
	l := line{bytesPerSecond: *rate * 1e6 / 8, delay: *delay, queue: *queue, loss: *loss / 100}
	go l.carry(tb, ta)
	l.carry(ta, tb)
	return errors.New("the line ended")
}

// tun makes a TUN device in the network of end, for traffic to peer.
func tun(name, end, peer string) (*os.File, error) {
	f, err := os.OpenFile("/dev/net/tun", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	var req [40]byte
	copy(req[:16], name)
	*(*uint16)(unsafe.Pointer(&req[16])) = syscall.IFF_TUN | syscall.IFF_NO_PI
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TUNSETIFF, uintptr(unsafe.Pointer(&req[0]))); errno != 0 {
		return nil, errno
	}
	ns, addr, _ := strings.Cut(end, " ")
	_, peerAddr, _ := strings.Cut(peer, " ")
	for _, c := range [][]string{
		{"link", "set", name, "netns", ns},
		{"-n", ns, "addr", "add", addr, "peer", peerAddr, "dev", name},
		{"-n", ns, "link", "set", name, "mtu", "1400", "up"},
	} {
		if out, err := exec.Command("ip", c...).CombinedOutput(); err != nil {
			return nil, errors.New(strings.Join(c, " ") + ": " + string(out))
		}
	}
	return f, nil
}

type line struct {
	bytesPerSecond float64
	delay, queue   time.Duration
	loss           float64
}

type packet struct {
	b  []byte
	at time.Time
}

func (l line) carry(from, to *os.File) {
	under := make(chan packet, 1<<14)
	go func() {
		for p := range under {
			time.Sleep(time.Until(p.at))
			_, _ = to.Write(p.b)
		}
	}()
	free := time.Now() // when the line has sent what waits
	buf := make([]byte, 1<<16)
	for {
		n, err := from.Read(buf)
		if err != nil {
			close(under)
			return
		}
		now := time.Now()
		if free.Before(now) {
			free = now
		}
		if free.Sub(now) > l.queue || rand.Float64() < l.loss { //nolint:gosec // G404: weather, not a secret
			continue
		}
		free = free.Add(time.Duration(float64(n) / l.bytesPerSecond * float64(time.Second)))
		under <- packet{append([]byte(nil), buf[:n]...), free.Add(l.delay)}
	}
}
