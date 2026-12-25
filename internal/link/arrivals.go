package link

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// answerWait is how long the other side may take to tell of an arrival.
// Longer than any queue, and like what yamux waits for a ping.
const answerWait = 10 * time.Second

// clockStart is what the clock of this side counts from.
var clockStart = time.Now()

// arrivals asks the other side about each piece that was sent, on a stream
// of its own (STREAM_TYPE_LINK_ARRIVALS). The question waits in the same
// queue as the piece, so it arrives right after it.
type arrivals struct {
	budget *budget
	open   func() (net.Conn, error)

	mu      sync.Mutex
	stream  net.Conn // nil before the first question and after a failure
	pending []sentPiece
	failed  bool // a question could not be sent on stream
}

type sentPiece struct {
	n       int
	at      time.Time
	arrived func()
}

// ask gives n bytes back to the budget when they have arrived, and calls
// arrived then.
func (a *arrivals) ask(n int, sent time.Time, arrived func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stream == nil {
		if a.budget.isOff() { // since this piece was let go
			a.budget.drop(n)
			return
		}
		st, err := a.open()
		if err != nil {
			a.budget.drop(n)
			return
		}
		a.stream = st
		go a.hear(st)
	}
	a.pending = append(a.pending, sentPiece{n, sent, arrived})
	if a.failed {
		return // hear is about to give it back
	}
	if len(a.pending) == 1 {
		_ = a.stream.SetReadDeadline(time.Now().Add(answerWait))
	}
	// The other side may answer and yet take no more questions. Everyone who
	// sends waits for this one, so it has a limit too.
	_ = a.stream.SetWriteDeadline(time.Now().Add(answerWait))
	if _, err := a.stream.Write([]byte{0}); err != nil {
		a.failed = true
		_ = a.stream.SetReadDeadline(time.Unix(1, 0)) // ends hear, which gives everything back
	}
}

// hear reads the answers on st, which come in the order of the questions.
func (a *arrivals) hear(st net.Conn) {
	var clock [8]byte
	for {
		if _, err := io.ReadFull(st, clock[:]); err != nil {
			a.giveUp()
			return
		}
		now := time.Now()
		a.mu.Lock()
		if len(a.pending) == 0 {
			a.mu.Unlock()
			a.giveUp()
			return
		}
		p := a.pending[0]
		a.pending = a.pending[1:]
		deadline := time.Time{}
		if len(a.pending) > 0 {
			deadline = now.Add(answerWait)
		}
		if !a.failed {
			_ = st.SetReadDeadline(deadline)
		}
		a.mu.Unlock()
		p.arrived()
		there := time.Duration(binary.BigEndian.Uint64(clock[:])) //nolint:gosec // G115: any value will do
		a.budget.arrived(p.n, p.at, arrival{trip: now.Sub(p.at), way: there - p.at.Sub(clockStart)})
	}
}

// giveUp turns the budget off for a while: without answers it would stop
// everything.
func (a *arrivals) giveUp() {
	a.budget.unanswered()
	a.mu.Lock()
	lost, st := a.pending, a.stream
	a.pending, a.stream, a.failed = nil, nil, false
	a.mu.Unlock()
	_ = st.Close()
	for _, p := range lost {
		a.budget.drop(p.n)
	}
}

// IsArrivals reports whether a stream is one of the link's own, for
// ServeArrivals.
func IsArrivals(hdr *v2pb.StreamHeader) bool {
	return hdr.GetType() == v2pb.StreamType_STREAM_TYPE_LINK_ARRIVALS
}

// ServeArrivals is the other side of ask. It returns when the stream ends.
func ServeArrivals(st net.Conn) {
	defer func() { _ = st.Close() }()
	questions := make([]byte, 64)
	for {
		n, err := st.Read(questions)
		if err != nil {
			return
		}
		clock := binary.BigEndian.AppendUint64(nil, uint64(time.Since(clockStart))) //nolint:gosec // G115: not negative
		answers := make([]byte, 0, len(clock)*n)
		for range n {
			answers = append(answers, clock...)
		}
		if _, err := st.Write(answers); err != nil {
			return
		}
	}
}

// openArrivals opens the stream for the questions, beside the count of open
// streams: it does not hold up a hand-over (WaitIdle).
func (s *Session) openArrivals() (net.Conn, error) {
	opened, err := s.sess.OpenStream()
	if err != nil {
		return nil, err
	}
	st := s.stream(opened)
	if err := WriteFrame(st, &v2pb.StreamHeader{
		Type: v2pb.StreamType_STREAM_TYPE_LINK_ARRIVALS, LinkSessionId: s.LinkSessionID(),
	}); err != nil {
		_ = st.Close()
		return nil, err
	}
	return st, nil
}
