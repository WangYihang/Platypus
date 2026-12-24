package api

import (
	"context"
	"sync"
)

// TransferCancelRegistry holds the cancel function of every transfer that runs
// on this server. Cancel returns false for an unknown one, so that the route
// can answer 404. WithRemote and CancelAnywhere pass a cancel on to the other
// replicas.
type TransferCancelRegistry struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	// remote, when set (multi-replica, #425), asks the other replicas
	// to cancel a transfer this one does not run.
	remote func(id string)
}

// WithRemote sets the hook that relays a cancel to the other replicas.
func (r *TransferCancelRegistry) WithRemote(fn func(id string)) *TransferCancelRegistry {
	r.remote = fn
	return r
}

// CancelAnywhere cancels id here or, when it runs on another replica
// (inFlight: its row says pending or running), relays the cancel there.
func (r *TransferCancelRegistry) CancelAnywhere(id string, inFlight bool) bool {
	if r.Cancel(id) {
		return true
	}
	if r.remote != nil && inFlight {
		r.remote(id)
		return true
	}
	return false
}

// NewTransferCancelRegistry constructs an empty registry.
func NewTransferCancelRegistry() *TransferCancelRegistry {
	return &TransferCancelRegistry{cancels: map[string]context.CancelFunc{}}
}

// Register stores the cancel func for id. Overwrites any prior
// entry for the same id (transfers SHOULD have unique ids;
// overwriting is just defensive).
func (r *TransferCancelRegistry) Register(id string, cancel context.CancelFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancels[id] = cancel
}

// Unregister removes the entry for id, no-op when absent. The
// owner SHOULD call this from a defer on the streaming goroutine
// so we don't leak entries for completed transfers.
func (r *TransferCancelRegistry) Unregister(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cancels, id)
}

// Cancel triggers the cancel func for id, returning true when an
// entry was found. The entry is left in place; the streaming
// goroutine clears it via Unregister once it observes the cancel.
func (r *TransferCancelRegistry) Cancel(id string) bool {
	r.mu.Lock()
	cancel, ok := r.cancels[id]
	r.mu.Unlock()
	if !ok {
		return false
	}
	cancel()
	return true
}

// Runs says whether transfer id runs on this server.
func (r *TransferCancelRegistry) Runs(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cancels[id] != nil
}

// Active returns the count of in-flight transfers — handy for the
// /info endpoint or unit tests.
func (r *TransferCancelRegistry) Active() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.cancels)
}
