// Package logship sends the log lines of the agent and its plugins to the
// server.
//
// Handler puts them into a buffer in memory that is limited in lines, bytes
// and rate; the oldest go first, and losses are counted. So logging never
// waits for the link. Serve sends batches on a STREAM_TYPE_LOG_FORWARD stream
// and removes a batch only once it was written: what a lost link cut goes out
// after the next connect.
//
// The server sets the level, warn and above by default, and again when an
// admin changes it.
package logship

import (
	"sync"

	"google.golang.org/protobuf/proto"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// buffer is a FIFO of records bounded by count and bytes. Records
// carry increasing sequence numbers; a sent batch is removed by its
// last sequence number, so evictions while a batch is in flight are
// harmless.
type buffer struct {
	mu         sync.Mutex
	maxRecords int
	maxBytes   int
	records    []*v2pb.LogRecord
	sizes      []int
	bytes      int
	seq        uint64
}

func newBuffer(maxRecords, maxBytes int) *buffer {
	return &buffer{maxRecords: maxRecords, maxBytes: maxBytes}
}

// push appends rec, stamping its sequence number, and evicts the
// oldest records until the bounds hold again. It returns how many
// records were evicted (rec itself when it alone exceeds maxBytes).
func (b *buffer) push(rec *v2pb.LogRecord) (evicted int) {
	size := proto.Size(rec)
	b.mu.Lock()
	defer b.mu.Unlock()
	if size > b.maxBytes {
		return 1
	}
	b.seq++
	rec.Seq = b.seq
	b.records = append(b.records, rec)
	b.sizes = append(b.sizes, size)
	b.bytes += size
	for len(b.records) > b.maxRecords || b.bytes > b.maxBytes {
		b.popFront()
		evicted++
	}
	return evicted
}

func (b *buffer) popFront() {
	b.bytes -= b.sizes[0]
	b.records[0] = nil
	b.records, b.sizes = b.records[1:], b.sizes[1:]
}

// peek returns the oldest records, at most maxRecords of them and
// about maxBytes in total (always at least one when not empty),
// without removing them.
func (b *buffer) peek(maxRecords, maxBytes int) []*v2pb.LogRecord {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, total := 0, 0
	for n < len(b.records) && n < maxRecords {
		if n > 0 && total+b.sizes[n] > maxBytes {
			break
		}
		total += b.sizes[n]
		n++
	}
	return append([]*v2pb.LogRecord(nil), b.records[:n]...)
}

// commit removes every record up to and including sequence seq.
func (b *buffer) commit(seq uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for len(b.records) > 0 && b.records[0].GetSeq() <= seq {
		b.popFront()
	}
}

// len returns the number of buffered records and their size.
func (b *buffer) len() (int, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.records), b.bytes
}
