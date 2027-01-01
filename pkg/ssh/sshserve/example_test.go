package sshserve_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/pkg/ssh/sshserve"
)

// The stream is a pipe here. In a program it is, for example, a TLS connection or
// a WebSocket of which you have checked who is at the other end.
func ExampleServe() {
	client, server := net.Pipe()
	done := make(chan error)
	go func() {
		done <- sshserve.Serve(context.Background(), server, sshserve.Options{
			Name: "Example",
			Allow: func(_ context.Context, r sshserve.Request) (sshserve.Watch, error) {
				if r.Kind != sshserve.Command {
					return sshserve.Watch{}, errors.New("only commands, no " + r.Kind.String())
				}
				fmt.Println("starts:", r.Text)
				return sshserve.Watch{Ended: func(e sshserve.End) { fmt.Println("ended with", e.Code) }}, nil
			},
		})
	}()

	// In place of this, people use their own ssh with a ProxyCommand: see package
	// sshconfig.
	conn, channels, requests, err := ssh.NewClientConn(client, "", &ssh.ClientConfig{
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // G106: the key is new for each connection, the stream is what is checked
	})
	if err != nil {
		log.Fatal(err)
	}
	c := ssh.NewClient(conn, channels, requests)
	session, err := c.NewSession()
	if err != nil {
		log.Fatal(err)
	}
	out, err := session.Output("echo hello")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("got:", strings.TrimSpace(string(out)))
	_ = c.Close()
	fmt.Println("error:", <-done)
	// Output:
	// starts: echo hello
	// ended with 0
	// got: hello
	// error: <nil>
}
