//go:build linux || windows

package runas

// AsAgent runs f with the rights of the agent, also inside Do.
func AsAgent(f func()) {
	if !InDo() {
		f()
		return
	}
	_ = elsewhere(func() error { f(); return nil })
}

// elsewhere runs f in a goroutine of its own and waits for it. A panic goes to
// the caller.
func elsewhere(f func() error) error {
	var (
		err    error
		caught any
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { caught = recover() }()
		err = f()
	}()
	<-done
	if caught != nil {
		panic(caught)
	}
	return err
}
