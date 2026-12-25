package operations

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// partReadWindow is how long further reads of parts of a file share the
	// activity row of the first: a player asks for a part at every seek.
	partReadWindow = 5 * time.Minute
	// largePart is from where on a part has a row apart from the smaller ones.
	largePart = 1 << 20
	// maxPartReads bounds what partReads keeps.
	maxPartReads = 4096
)

// PartRead records that the caller reads a part of the file at path, once in
// partReadWindow for the same reader and file, and once more for large parts,
// which a small one must not hide. asked is the length asked for, 0 for all to
// the end; contentRange is the part, as in the header Content-Range.
func (a *TransferAudit) PartRead(host *storage.Host, path string, asked int64, contentRange string) {
	if a == nil || a.caller == nil || !a.parts.first(a.partKey(host.ID, path, asked), time.Now()) {
		return
	}
	a.Access(host, "download.file", path, "", map[string]any{"range": contentRange})
}

func (a *TransferAudit) partKey(hostID, path string, asked int64) [sha256.Size]byte {
	large := asked == 0 || asked > largePart
	return readKey(a.caller, hostID, path, a.as, strconv.FormatBool(large))
}

// readKey is a hash, so that a long path takes no more memory.
func readKey(caller *Caller, hostID string, what ...string) [sha256.Size]byte {
	madeBy := ""
	if caller.Grant != nil {
		madeBy = caller.Grant.MadeBy
	}
	return sha256.Sum256(fmt.Appendf(nil, "%q", append([]string{caller.UserID, madeBy, caller.TokenID, caller.IP, hostID}, what...)))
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
