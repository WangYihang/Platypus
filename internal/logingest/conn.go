package logingest

import (
	"io"
	"sync"
	"sync/atomic"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// conn is the server's end of one log stream: serialised control
// writes and the level last pushed.
type conn struct {
	mu  sync.Mutex
	w   io.Writer
	lvl atomic.Value // logfwd.Level
}

func newConn(w io.Writer, level logfwd.Level) *conn {
	c := &conn{w: w}
	c.lvl.Store(level)
	return c
}

func (c *conn) level() logfwd.Level { return c.lvl.Load().(logfwd.Level) }

// push records level and sends it to the agent.
func (c *conn) push(level logfwd.Level) error {
	c.lvl.Store(level)
	return c.send()
}

// send writes the level in force. Reading it under the write lock
// means concurrent pushes always leave the agent on the newest one.
func (c *conn) send() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return link.WriteFrame(c.w, &v2pb.LogForwardControl{Config: c.level().Config()})
}

// Reject answers a log stream the server will not serve, in the shape
// agents read as a refusal.
func Reject(w io.Writer, code, message string) error {
	return link.WriteFrame(w, &v2pb.LogForwardControl{RejectCode: code, RejectMessage: message})
}
