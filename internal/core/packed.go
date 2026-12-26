package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
)

const (
	// packedFor is how long an agent stays in memory after its last download,
	// packedMost how many do: about 12 MB each.
	packedFor  = 5 * time.Minute
	packedMost = 2
	// packIn is for the reading and compressing of one.
	packIn = 10 * time.Minute
	// packUpTo is far more than an agent has.
	packUpTo = 256 << 20
)

// packedAgents keeps the compressed agents that many hosts fetch at a time, as
// in an upgrade of all. To compress one takes most of a second of CPU time.
type packedAgents struct {
	mu   sync.Mutex
	byID map[string]*packedAgent // by the SHA-256 of what is compressed
}

type packedAgent struct {
	body   []byte // nil while it is not made
	used   time.Time
	making bool
	forget *time.Timer
}

// get returns the agent with this sum compressed, or nil. The second download
// in packedFor has make read it, so that the next ones find it. Nobody waits
// for that.
func (p *packedAgents) get(ctx context.Context, sum string, open func(context.Context) (io.ReadCloser, error)) []byte {
	if len(sum) != sha256.Size*2 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	a, again := p.byID[sum]
	if !again {
		if a = p.place(sum); a == nil {
			return nil
		}
	}
	a.used = time.Now()
	a.forget.Reset(packedFor)
	if again && a.body == nil && !a.making {
		a.making = true
		go p.make(context.WithoutCancel(ctx), sum, a, open)
	}
	return a.body
}

// place makes room for one more, in place of the one unused for longest. There
// is none while all are being made.
func (p *packedAgents) place(sum string) *packedAgent {
	if len(p.byID) >= packedMost {
		oldest := ""
		for id, a := range p.byID {
			if !a.making && (oldest == "" || a.used.Before(p.byID[oldest].used)) {
				oldest = id
			}
		}
		if oldest == "" {
			return nil
		}
		p.byID[oldest].forget.Stop()
		delete(p.byID, oldest)
	}
	a := &packedAgent{}
	a.forget = time.AfterFunc(packedFor, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		// Used since, or replaced, while this waited for the lock.
		if p.byID[sum] == a && !a.making && time.Since(a.used) >= packedFor {
			delete(p.byID, sum)
		}
	})
	if p.byID == nil {
		p.byID = map[string]*packedAgent{}
	}
	p.byID[sum] = a
	return a
}

func (p *packedAgents) make(ctx context.Context, sum string, a *packedAgent, open func(context.Context) (io.ReadCloser, error)) {
	var body []byte
	err := log.Guard("compress an agent", func() (err error) {
		ctx, cancel := context.WithTimeout(ctx, packIn)
		defer cancel()
		body, err = pack(ctx, sum, open)
		return err
	})
	if err != nil {
		log.L.Warn("distributor.pack_failed", "sha256", sum, "error", err.Error(),
			"hint", "agents are sent all the same, each compressed anew")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	a.body, a.making = body, false
	a.used = time.Now() // after a failure the next try is a download later
	a.forget.Reset(packedFor)
}

// pack returns what open reads compressed, if its SHA-256 is sum.
func pack(ctx context.Context, sum string, open func(context.Context) (io.ReadCloser, error)) ([]byte, error) {
	r, err := open(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(zw, h), io.LimitReader(r, packUpTo+1))
	if err != nil {
		return nil, err
	}
	if n > packUpTo {
		return nil, fmt.Errorf("it has more than %d bytes", packUpTo)
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, sum) {
		return nil, fmt.Errorf("its SHA-256 is %s", got)
	}
	return bytes.Clone(out.Bytes()), nil
}
