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
	// fewBytes is what parts may add up to before there is a second row.
	fewBytes = 1 << 20
	// maxPartReads bounds what partReads keeps.
	maxPartReads = 4096
)

// PartRead records that the caller reads a part of the file at path, once in
// partReadWindow for the same reader and file, and once more when it
// becomes much: small parts must not hide that the whole file went out. asked is the length asked for, 0 for all to
// the end; contentRange is the part, as in the header Content-Range.
func (a *TransferAudit) PartRead(host *storage.Host, path string, asked int64, contentRange string) {
	if a == nil || a.caller == nil || !a.parts.count(a.partKey(host.ID, path), asked, time.Now()) {
		return
	}
	a.Access(host, "download.file", path, "", map[string]any{"range": contentRange})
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
	bytes int64 // asked for since
	much  bool  // there is a row for that too
}

// first reports whether key has no row of the last partReadWindow, and
// remembers now as its row.
func (p *partReads) first(key [sha256.Size]byte, now time.Time) bool {
	return p.count(key, 1, now)
}

// count is first for a read of asked bytes, 0 for all to the end. It also
// reports true once when they become much. When full it forgets everything,
// which costs further rows but never loses one.
func (p *partReads) count(key [sha256.Size]byte, asked int64, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	row, known := p.rows[key]
	if known = known && now.Sub(row.at) < partReadWindow; !known {
		row = partRow{at: now}
	}
	if row.much {
		return false
	}
	if row.much = asked <= 0 || asked > fewBytes-row.bytes; !row.much {
		row.bytes += asked
	}
	if p.rows == nil || !known && len(p.rows) >= maxPartReads {
		p.rows = map[[sha256.Size]byte]partRow{}
	}
	p.rows[key] = row
	return !known || row.much
}
