package link

import (
	"errors"
	"sync/atomic"
)

// ClientState is the agent side's link state, reported to the
// observer installed with SetClientObserver.
type ClientState string

// Client link states.
const (
	StateDisconnected ClientState = "disconnected"
	StateConnecting   ClientState = "connecting"
	StateConnected    ClientState = "connected"
)

// ClientStates lists every ClientState (a fixed metrics label set).
var ClientStates = []ClientState{StateDisconnected, StateConnecting, StateConnected}

// Dial results reported to ClientObserver.Attempt (a fixed set).
const (
	AttemptOK       = "ok"
	AttemptPending  = "pending"
	AttemptRejected = "rejected"
	AttemptDenied   = "denied"
	AttemptError    = "error"
)

// AttemptResults lists every Dial result.
var AttemptResults = []string{AttemptOK, AttemptPending, AttemptRejected, AttemptDenied, AttemptError}

// ClientObserver receives the agent-side link lifecycle: State on
// every transition, Attempt once per Dial with its result. Either may
// be nil. The agent's metrics hook in here.
type ClientObserver struct {
	State   func(ClientState)
	Attempt func(result string)
}

var clientObserver atomic.Pointer[ClientObserver]

// SetClientObserver installs o process-wide (an agent has one link).
func SetClientObserver(o ClientObserver) { clientObserver.Store(&o) }

func notifyState(s ClientState) {
	if o := clientObserver.Load(); o != nil && o.State != nil {
		o.State(s)
	}
}

func notifyAttempt(err error) {
	if o := clientObserver.Load(); o != nil && o.Attempt != nil {
		o.Attempt(AttemptResult(err))
	}
}

// AttemptResult classifies a Dial error into one of AttemptResults.
func AttemptResult(err error) string {
	switch {
	case err == nil:
		return AttemptOK
	case errors.Is(err, ErrPendingApproval):
		return AttemptPending
	case errors.Is(err, ErrApprovalRejected):
		return AttemptRejected
	case errors.Is(err, ErrLinkDenied):
		return AttemptDenied
	}
	return AttemptError
}
