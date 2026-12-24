package agent

import (
	"context"
	"testing"

	"golang.org/x/sys/windows/svc"
)

func TestAgentService(t *testing.T) {
	start := func(run func(ctx context.Context) bool) (chan svc.ChangeRequest, chan svc.Status, chan uint32) {
		requests, status, code := make(chan svc.ChangeRequest), make(chan svc.Status, 8), make(chan uint32, 1)
		go func() {
			_, c := agentService{run}.Execute(nil, requests, status)
			code <- c
		}()
		if s := <-status; s.State != svc.Running || s.Accepts != svc.AcceptStop|svc.AcceptShutdown {
			t.Fatalf("status %+v", s)
		}
		return requests, status, code
	}
	requests, status, code := start(func(ctx context.Context) bool { <-ctx.Done(); return false })
	requests <- svc.ChangeRequest{Cmd: svc.Interrogate, CurrentStatus: svc.Status{State: svc.Running}}
	if s := <-status; s.State != svc.Running {
		t.Errorf("status %+v", s)
	}
	requests <- svc.ChangeRequest{Cmd: svc.Stop}
	if s := <-status; s.State != svc.StopPending {
		t.Errorf("status %+v", s)
	}
	if c := <-code; c != 0 {
		t.Errorf("stopped with %d: Windows would start it again", c)
	}
	_, _, code = start(func(context.Context) bool { return true })
	if c := <-code; c != 0 {
		t.Errorf("stopped from the server with %d: Windows would start it again", c)
	}
	_, _, code = start(func(context.Context) bool { return false })
	if c := <-code; c == 0 {
		t.Error("an agent that ended by itself reports success: Windows would leave it stopped")
	}
}
