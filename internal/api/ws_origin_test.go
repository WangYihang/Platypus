package api

import (
	"testing"
)

// A browser may open the terminal's WebSocket only from the server's own
// origin. PLATYPUS_DEV relaxes that, for Vite on another port.

func TestWSAcceptOptions_StrictByDefault(t *testing.T) {
	t.Setenv("PLATYPUS_DEV", "")
	opts := wsAcceptOptions("tty")
	if opts.InsecureSkipVerify {
		t.Fatal(
			"wsAcceptOptions returned InsecureSkipVerify=true with PLATYPUS_DEV unset; " +
				"production must enforce same-origin",
		)
	}
	if len(opts.Subprotocols) != 1 || opts.Subprotocols[0] != "tty" {
		t.Errorf("Subprotocols not propagated: got %v, want [tty]", opts.Subprotocols)
	}
}

func TestWSAcceptOptions_DevModeRelaxes(t *testing.T) {
	t.Setenv("PLATYPUS_DEV", "1")
	opts := wsAcceptOptions("tty")
	if !opts.InsecureSkipVerify {
		t.Fatal(
			"wsAcceptOptions returned InsecureSkipVerify=false with PLATYPUS_DEV=1; " +
				"the dev-mode relaxation didn't fire",
		)
	}
}

// PLATYPUS_DEV must be the literal "1" — anything else (even truthy
// strings like "true" / "yes") falls through to strict mode. Pinning
// the env-var contract avoids subtle "I set PLATYPUS_DEV=anything and
// it broke" reports.
func TestWSAcceptOptions_DevModeOnlyOnExactOne(t *testing.T) {
	t.Setenv("PLATYPUS_DEV", "true")
	opts := wsAcceptOptions("tty")
	if opts.InsecureSkipVerify {
		t.Fatal("PLATYPUS_DEV='true' must NOT enable dev-mode; only the literal \"1\" does")
	}
}

// The server turns dev mode on from its resolved --dev option, which
// may come from a flag or config file rather than PLATYPUS_DEV.
func TestWSAcceptOptions_SetDevMode(t *testing.T) {
	t.Setenv("PLATYPUS_DEV", "")
	SetDevMode(true)
	defer SetDevMode(false)
	if !wsAcceptOptions().InsecureSkipVerify {
		t.Fatal("SetDevMode(true) must relax the origin check")
	}
}
