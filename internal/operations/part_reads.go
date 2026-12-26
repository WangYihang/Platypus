package operations

import (
	"crypto/sha256"
	"fmt"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// partReadWindow is how long further reads of parts of a file share the
	// activity row of the first: a player asks for a part at every seek.
	partReadWindow = 5 * time.Minute
	// fewBytes is what further parts may add up to before there is a second row, or half
	// of a smaller file.
	fewBytes = 1 << 20
	// maxPartReads bounds what partReads keeps.
	maxPartReads = 4096
)

// PartRead records that the caller gets n bytes from byte start on of the file
// at path, which has size bytes: once in partReadWindow for the same reader and
// file, and once more when further parts become much, which the first must not hide.
func (a *TransferAudit) PartRead(host *storage.Host, path string, start, n, size int64) {
	if a == nil || a.caller == nil || !a.parts.count(a.partKey(host.ID, path), n, min(fewBytes, size/2), time.Now()) {
		return
	}
	part := fmt.Sprintf("bytes */%d", size)
	if n > 0 {
		part = fmt.Sprintf("bytes %d-%d/%d", start, start+n-1, size)
	}
	a.Access(host, "download.file", path, "", map[string]any{"range": part})
}

func (a *TransferAudit) partKey(hostID, path string) [sha256.Size]byte {
	return readKey(a.caller, hostID, path, a.as)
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
	rows map[[sha256.Size]byte]partRow
}

type partRow struct {
	at    time.Time
	bytes int64 // sent since, without the first part
	much  bool  // there is a row for that too
}

// first reports whether key has no row of the last partReadWindow, and
// remembers now as its row.
func (p *partReads) first(key [sha256.Size]byte, now time.Time) bool {
	return p.count(key, 0, 0, now)
}

// count is first for a read of n bytes. It also reports true once when the
// further ones add up to more than few. When full it forgets everything,
// which costs further rows but never loses one.
func (p *partReads) count(key [sha256.Size]byte, n, few int64, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	row, known := p.rows[key]
	if known = known && now.Sub(row.at) < partReadWindow; !known {
		row = partRow{at: now}
	}
	if row.much {
		return false
	}
	if known {
		row.bytes += n
		row.much = row.bytes > few
	}
	if p.rows == nil || !known && len(p.rows) >= maxPartReads {
		p.rows = map[[sha256.Size]byte]partRow{}
	}
	p.rows[key] = row
	return !known || row.much
}
