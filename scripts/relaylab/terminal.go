//go:build linux

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// runTerminal opens a terminal of a host as the web UI does, runs a command
// in it and, with -hold, says when and why the terminal ends.
func runTerminal(args []string) error {
	fs := flag.NewFlagSet("terminal", flag.ExitOnError)
	url := fs.String("url", "", "wss://…/terminal/ws")
	token := fs.String("token", "", "session token")
	hold := fs.Duration("hold", 0, "keep it open this long")
	_ = fs.Parse(args)
	ctx, cancel := context.WithTimeout(context.Background(), *hold+20*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // G402: the lab's own server
	ws, resp, err := websocket.Dial(ctx, *url, &websocket.DialOptions{HTTPClient: client, Subprotocols: []string{"tty", "Bearer." + *token}})
	if err != nil {
		return err
	}
	if resp.Body != nil {
		_ = resp.Body.Close()
	}
	defer func() { _ = ws.CloseNow() }()
	for _, m := range []string{`1{"columns":80,"rows":24}`, "0echo in-$((6*7))-terminal\n"} {
		if err := ws.Write(ctx, websocket.MessageBinary, []byte(m)); err != nil {
			return err
		}
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "in-42-terminal") {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return fmt.Errorf("%w after %q", err, seen.String())
		}
		seen.Write(b)
	}
	fmt.Println("terminal: a command ran")
	if *hold == 0 {
		return nil
	}
	begin := time.Now()
	for {
		if _, _, err := ws.Read(ctx); err != nil {
			if ctx.Err() != nil {
				return errors.New("terminal: still open")
			}
			fmt.Printf("terminal: ended after %.1f s: %v\n", time.Since(begin).Seconds(), err)
			return nil
		}
	}
}
