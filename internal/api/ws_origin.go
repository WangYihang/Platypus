package api

import (
	"os"
	"sync/atomic"

	"github.com/coder/websocket"
)

// wsAcceptOptions returns the options of every WebSocket of the browser. The
// Origin must be the server's own, on top of the authentication; with
// PLATYPUS_DEV=1 any is accepted, as the development server of the web UI has
// another port. The subprotocol with the token is not for here, see
// RequireAuthWS.
func wsAcceptOptions(subprotocols ...string) *websocket.AcceptOptions {
	return &websocket.AcceptOptions{
		Subprotocols:       subprotocols,
		InsecureSkipVerify: isDevMode(),
	}
}

// devMode is set by the server from its resolved --dev option, which
// may come from a flag or the config file as well as PLATYPUS_DEV.
var devMode atomic.Bool

// SetDevMode enables the dev-only WebSocket origin relaxation. The
// server calls it once at startup with config.Options.Dev.
func SetDevMode(on bool) { devMode.Store(on) }

// isDevMode reports whether dev mode is on: either SetDevMode(true)
// was called or PLATYPUS_DEV is the literal "1". Only --dev turns on
// the relaxations; nothing else in a container deployment needs it.
func isDevMode() bool {
	return devMode.Load() || os.Getenv("PLATYPUS_DEV") == "1"
}
