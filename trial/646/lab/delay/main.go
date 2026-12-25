// Holds every packet for a while: the kernel of the test machine has no netem.
// It opens a TUN device, reads what is routed into it, and writes it back later.
package main

import (
	"log"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func main() {
	wait, err := time.ParseDuration(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR, 0)
	if err != nil {
		log.Fatal(err)
	}
	r, _ := unix.NewIfreq(os.Args[1])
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
	b := make([]byte, 65536)
	for {
		n, err := unix.Read(fd, b)
		if err != nil {
			log.Fatal(err)
		}
		q <- held{append([]byte(nil), b[:n]...), time.Now().Add(wait)}
	}
}
