package link

import (
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// The other side takes no questions: who sends goes on, and the budget gets
// everything back.
func TestArrivals_QuestionsNotRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		near, far := net.Pipe()
		defer func() { _ = far.Close() }()
		b := newBudget()
		a := &arrivals{budget: b, open: func() (net.Conn, error) { return near, nil }}
		start := time.Now()
		for range 3 {
			if !b.take(1000) {
				t.Fatal("no place in the budget")
			}
		}
		for range 3 {
			a.ask(1000, time.Now(), func() {})
		}
		synctest.Wait()
		if took := time.Since(start); took > 2*answerWait {
			t.Errorf("held up for %s", took)
		}
		if b.used != 0 {
			t.Errorf("%d bytes are never given back", b.used)
		}
	})
}
