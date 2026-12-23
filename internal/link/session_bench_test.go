package link

import (
	"io"
	"testing"
)

// BenchmarkSessionTransfer sends a file's worth of data through one stream
// of an encrypted link over TCP on this machine.
func BenchmarkSessionTransfer(b *testing.B) {
	server, _, atAgent := budgetPair(b)
	near, far := openBoth(b, server, atAgent)
	chunk := make([]byte, 256<<10)
	b.SetBytes(int64(len(chunk)))
	b.ReportAllocs()
	b.ResetTimer()
	go func() {
		for range b.N {
			if _, err := near.Write(chunk); err != nil {
				return
			}
		}
	}()
	if _, err := io.CopyN(io.Discard, far, int64(b.N)*int64(len(chunk))); err != nil {
		b.Fatal(err)
	}
}
