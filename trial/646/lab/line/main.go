// A bad line: it holds every packet for a while, loses some, and lets UDP
// through only so fast. The kernel of the test machine has no netem. It opens
// a TUN device, reads what is routed into it, and writes it back later.
package main

import (
	"flag"
	"log"
	"math/rand/v2"
	"time"

	"golang.org/x/sys/unix"
)

func main() {
	name := flag.String("dev", "hold", "the TUN device")
	delay := flag.Duration("delay", 10*time.Millisecond, "one way")
	jitter := flag.Duration("jitter", 0, "up to this much more; packets keep their order")
	loss := flag.Float64("loss", 0, "per cent")
	udp := flag.Float64("udp", 0, "Mbit/s for all UDP together, 0 for no limit")
	flag.Parse()

	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR, 0)
	if err != nil {
		log.Fatal(err)
	}
	r, _ := unix.NewIfreq(*name)
	r.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, r); err != nil {
		log.Fatal(err)
	}
	type held struct {
		b    []byte
		when time.Time
	}
	q := make(chan held, 1<<15)
	go func() {
		for h := range q {
			time.Sleep(time.Until(h.when))
			_, _ = unix.Write(fd, h.b)
		}
	}()
	const bucket = 64 << 10
	tokens, filled := float64(bucket), time.Now()
	extra, until := time.Duration(0), time.Time{}
	b := make([]byte, 65536)
	for {
		n, err := unix.Read(fd, b)
		if err != nil {
			log.Fatal(err)
		}
		now := time.Now()
		if rand.Float64()*100 < *loss {
			continue
		}
		if *udp > 0 && isUDP(b[:n]) {
			tokens = min(bucket, tokens+now.Sub(filled).Seconds()**udp*1e6/8)
			filled = now
			if tokens < float64(n) {
				continue // policed, as carriers do
			}
			tokens -= float64(n)
		}
		if *jitter > 0 && now.After(until) { // the queue somewhere changes 20 times a second
			extra, until = rand.N(*jitter), now.Add(50*time.Millisecond)
		}
		q <- held{append([]byte(nil), b[:n]...), now.Add(*delay + extra)}
	}
}

func isUDP(b []byte) bool {
	switch {
	case len(b) >= 20 && b[0]>>4 == 4:
		return b[9] == unix.IPPROTO_UDP
	case len(b) >= 40 && b[0]>>4 == 6:
		return b[6] == unix.IPPROTO_UDP
	}
	return false
}
