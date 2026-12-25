package operations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// brokenBody fails as soon as Stop has begun, which takes a while.
type brokenBody struct {
	begun   chan struct{}
	stopped atomic.Bool
}

func (b *brokenBody) Read([]byte) (int, error) {
	<-b.begun
	return 0, io.ErrUnexpectedEOF
}

func (b *brokenBody) Stop() {
	close(b.begun)
	time.Sleep(50 * time.Millisecond)
	b.stopped.Store(true)
}

// The body is the request's: nothing may use it once the part is over.
func TestFileUploads_LeavesTheBodyWhenOver(t *testing.T) {
	sc, ac := net.Pipe()
	server, err := link.NewClientSession(sc)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := link.NewServerSession(ac)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close(); _ = agent.Close() }()
	go func() { _, _, _ = agent.Accept() }()
	files := &HostFiles{sess: server, as: authz.AsAgent(), allowed: map[v2pb.StreamType]bool{v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD: true}}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	body := &brokenBody{begun: make(chan struct{})}
	if _, err := sendUploadPart(ctx, files, uploadPart{id: "u", size: 10}, body); err == nil {
		t.Fatal("no error")
	}
	if !body.stopped.Load() {
		t.Fatal("the part is over, Stop still runs")
	}
}

// The browser computes the chain too: upload-parts.test.ts has the same
// values.
func TestFileUploads_ChainValues(t *testing.T) {
	chain := make([]byte, sha256.Size)
	for _, part := range []string{"abcd", "efgh", "ij"} {
		sum := sha256.Sum256([]byte(part))
		chain = nextChain(chain, sum[:])
	}
	if got, want := hex.EncodeToString(chain), "8257e206ec90e261c85d998c9f1829ee29e9866d53e2bf5986623501b29a4ade"; got != want {
		t.Fatalf("chain %s, want %s", got, want)
	}
}
