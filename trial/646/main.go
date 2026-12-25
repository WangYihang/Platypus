// A throwaway trial for issue 646: a direct connection between two machines
// behind NAT, and a relay that stands in for the server. Not product code.
// It moves made-up bytes only: it reads no file and runs no command.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"
)

var (
	began = time.Now()
	quiet bool // no events
)

// event prints one line of JSON.
func event(name string, kv ...any) {
	if quiet {
		return
	}
	m := map[string]any{"ms": time.Since(began).Milliseconds(), "event": name}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	fmt.Println(string(b))
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: direct relay|host|client|home [flags]; see README.md")
		os.Exit(2)
	}
	f := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	o := options{}
	f.StringVar(&o.addr, "relay", ":7646", "address of the relay; for the relay: where it listens, TCP and UDP, and UDP on the next port too")
	f.StringVar(&o.secret, "secret", os.Getenv("TRIAL_SECRET"), "the same words on all three, or TRIAL_SECRET")
	f.IntVar(&o.port, "port", 0, "local UDP port, 0 for any")
	f.DurationVar(&o.wait, "wait", 5*time.Second, "how long to try for a direct connection")
	f.DurationVar(&o.keepalive, "keepalive", 15*time.Second, "QUIC keep-alive, 0 for none")
	f.BoolVar(&o.many, "many", false, "also try 256 sockets against random ports, for a hard NAT on one side")
	f.Int64Var(&o.size, "size", 20<<20, "client: bytes to copy")
	f.IntVar(&o.tries, "tries", 5, "home: how often to try")
	f.DurationVar(&o.idle, "idle", 0, "client: pause, then copy the same again")
	f.BoolVar(&o.off, "off", false, "client: only through the relay")
	f.BoolVar(&o.settle, "settle", false, "client: wait for the direct connection before copying")
	f.BoolVar(&o.deaf, "deaf", false, "client: ignore that the relay ended the right, as a changed client would")
	f.DurationVar(&o.revoke, "revoke", 0, "relay: end each right after this time")
	f.DurationVar(&o.lease, "lease", 30*time.Second, "host: end direct connections when the relay is away this long")
	_ = f.Parse(os.Args[2:])
	if o.secret == "" {
		fmt.Fprintln(os.Stderr, "-secret or TRIAL_SECRET is needed")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "relay":
		err = relay(o)
	case "host":
		err = host(o)
	case "client":
		err = client(o)
	case "home":
		err = home(o)
	default:
		err = fmt.Errorf("unknown command %s", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed:", err)
		event("failed", "error", err.Error())
		os.Exit(1)
	}
}

type options struct {
	addr, secret                         string
	port, tries                          int
	wait, keepalive, idle, revoke, lease time.Duration
	many, off, settle, deaf              bool
	size                                 int64
}
