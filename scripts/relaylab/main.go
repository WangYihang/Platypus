//go:build linux

// relaylab holds the experiments behind docs/design/mesh.md: a host
// without a way to the server is managed through a relay. No release builds
// it, and nothing in it is meant to go into the agent as it is.
//
//	lab.sh            a server, relays and hosts in networks of their own, with
//	                  the released kind of binaries: "check" is experiment 1,
//	                  "fleets" is experiment 2
//	relaylab fleet    100 links through one relay over a slow and lossy line,
//	                  as two kinds of relay
//	relaylab heal     30 hosts with internal/relay that find their own way over
//	                  three hops, while hosts, cables and the server fail
//	                  (experiment 3). CI runs it with -small. Start it with
//	                  "unshare --net", or the firewall of Docker is in the way
//
// The other commands are what these are made of.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("relaylab relay | terminal | wire | hosts | fleet | node | watch | heal")
	}
	switch args[0] {
	case "relay":
		return runRelay(args[1:])
	case "terminal":
		return runTerminal(args[1:])
	case "wire":
		return runWire(args[1:])
	case "hosts":
		return runHosts(args[1:])
	case "fleet":
		return runFleet(args[1:])
	case "node":
		return runNode(args[1:])
	case "watch":
		return runWatch(args[1:])
	case "heal":
		return runHeal(args[1:])
	default:
		return fmt.Errorf("no command %q", args[0])
	}
}

func runRelay(args []string) error {
	fs := flag.NewFlagSet("relay", flag.ExitOnError)
	listen := fs.String("listen", ":7420", "where hosts connect")
	r := &relay{open: map[string]int{}, dial: (&net.Dialer{}).DialContext}
	fs.StringVar(&r.server, "server", "", "host:port of the server")
	fs.IntVar(&r.most, "most", 512, "connections at once")
	fs.IntVar(&r.perHost, "per-host", 8, "connections of one address at once")
	one := fs.Bool("one-link", false, "one link to the server for all, in place of a connection for each")
	hostile := fs.String("hostile", "", "flip | stall | record=FILE | to=HOST:PORT")
	_ = fs.Parse(args)
	if *one {
		r.dial = overLink()
	}
	if err := r.turnHostile(*hostile); err != nil {
		return err
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	go func() {
		for range time.Tick(30 * time.Second) {
			slog.Info("relay", "passed", r.passed.Load(), "refused", r.refused.Load())
		}
	}()
	return r.serve(l)
}

type dialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)
