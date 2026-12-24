package operations

import (
	"crypto/sha256"
	"fmt"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// partReadWindow is how long further reads of parts of a file share the
	// activity row of the first: a player asks for a part at every seek.
	partReadWindow = 5 * time.Minute
	// maxPartReads bounds what partReads keeps.
	maxPartReads = 4096
)

// PartRead records that caller reads a part of the file at path, once in
// partReadWindow for the same caller, address, host and file. contentRange is
// the first part, as in the header Content-Range.
func (a *TransferAudit) PartRead(caller *Caller, host *storage.Host, path, contentRange string) {
	if a == nil || a.rec == nil || caller == nil {
		return
	}
	now := time.Now().UTC()
	if !a.parts.first(partReadKey(caller, host.ID, path), now) {
		return
	}
	in := activity.Input{
		ProjectID:   &host.ProjectID,
		Category:    storage.CategoryFile,
		Action:      "download.file",
		TargetType:  "host",
		TargetID:    host.ID,
		TargetLabel: path,
		At:          now,
		Meta:        map[string]any{"range": contentRange},
	}
	setActor(&in, caller)
	a.rec.Record(in)
}

// partReadKey is a hash, so that a long path takes no more memory.
func partReadKey(caller *Caller, hostID, path string) [sha256.Size]byte {
	return sha256.Sum256(fmt.Appendf(nil, "%q", []string{caller.UserID, caller.TokenID, caller.IP, hostID, path}))
}

// partReads remembers when a row was written for a key. The zero value is
// ready to use.
type partReads struct {
	mu   sync.Mutex
	rows map[[sha256.Size]byte]time.Time
}

// first reports whether key has no row of the last partReadWindow, and
// remembers now as its row. When full it forgets everything, which costs
// further rows but never loses one.
func (p *partReads) first(key [sha256.Size]byte, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if at, ok := p.rows[key]; ok && now.Sub(at) < partReadWindow {
		return false
	}
	if p.rows == nil || len(p.rows) >= maxPartReads {
		p.rows = map[[sha256.Size]byte]time.Time{}
	}
	p.rows[key] = now
	return true
}
