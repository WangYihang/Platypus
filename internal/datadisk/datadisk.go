// Package datadisk watches the disks that the server itself writes to, and
// knows what takes the space on them. Those of the hosts are in hostmetrics.
package datadisk

import (
	"cmp"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/diskfree"
)

// Level is how little room a disk has left.
type Level string

// Levels of a disk; Enough is the zero one.
const (
	Enough   Level = ""
	Low      Level = "low"
	Critical Level = "critical"
)

var worse = []Level{Enough, Low, Critical}

// WorseThan compares levels.
func (l Level) WorseThan(o Level) bool { return slices.Index(worse, l) > slices.Index(worse, o) }

const (
	mb = 1 << 20
	gb = 1 << 30
)

// limits are the free bytes below which a disk of total is low and critical: a
// tenth of it, but at least 1 GB and at most 10 GB, so that a large disk does not
// warn with hundreds of GB free; and 200 MB. On a very small disk both are less,
// as it would warn when it is empty.
func limits(total uint64) (low, critical uint64) {
	low = min(max(total/10, gb), 10*gb, total/4)
	return low, min(200*mb, total/20)
}

func levelOf(free, total uint64) Level {
	switch low, critical := limits(total); {
	case free < critical:
		return Critical
	case free < low:
		return Low
	}
	return Enough
}

// After is the level to tell of when was is the one told before. It gets better only
// with a fifth more room than its limit, so that a disk that goes up and down
// around the limit is told of once.
func (d Disk) After(was Level) Level {
	now := levelOf(d.Free, d.Total)
	if was.WorseThan(now) {
		if held := levelOf(d.Free/6*5, d.Total); held.WorseThan(now) {
			if held.WorseThan(was) {
				return was
			}
			return held
		}
	}
	return now
}

// Disk is a file system that the server writes to.
type Disk struct {
	// Path is the first directory of the server on it.
	Path string
	// Holds are what the server has on it: "data", "database", "recordings".
	Holds       []string
	Free, Total uint64
	// WarnBelow is the free space below which it is low.
	WarnBelow uint64
	Level     Level
}

// Place is a directory that the server writes to.
type Place struct{ Holds, Dir string }

// Part is some of the content of the data directory.
type Part struct {
	Name  string
	Bytes int64
}

// partsFor is how long the sizes are kept: with many recordings it takes a while to
// add them up.
const partsFor = time.Minute

// Disks are those of one server.
type Disks struct {
	places  []Place
	dataDir string
	// parts are the names of parts by what the path in the data directory
	// starts with.
	parts map[string]string

	mu      sync.Mutex
	sizes   []Part
	sizedAt time.Time
}

// New is for the server that writes to places. parts names the content of
// dataDir by what a path in it starts with; the rest is "other".
func New(places []Place, dataDir string, parts map[string]string) *Disks {
	return &Disks{places: places, dataDir: dataDir, parts: parts}
}

// Now returns the disks, each once; one that cannot be asked is left out.
func (d *Disks) Now() []Disk {
	out, _ := d.All()
	return out
}

// All is Now with the directories whose disk cannot be asked.
func (d *Disks) All() (out []Disk, failed []string) {
	at := map[string]int{}
	for _, p := range d.places {
		room, err := diskfree.Of(p.Dir)
		if err != nil || room.Total == 0 {
			failed = append(failed, p.Dir)
			continue
		}
		i, known := at[room.Device]
		if !known {
			i, at[room.Device] = len(out), len(out)
			low, _ := limits(room.Total)
			out = append(out, Disk{Path: p.Dir, Free: room.Free, Total: room.Total, WarnBelow: low, Level: levelOf(room.Free, room.Total)})
		}
		if !slices.Contains(out[i].Holds, p.Holds) {
			out[i].Holds = append(out[i].Holds, p.Holds)
		}
	}
	return out, failed
}

// Parts returns what is in the data directory, the largest first.
func (d *Disks) Parts() []Part {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sizedAt.IsZero() || time.Since(d.sizedAt) > partsFor {
		d.sizes, d.sizedAt = d.sizeParts(), time.Now()
	}
	return d.sizes
}

func (d *Disks) sizeParts() []Part {
	sizes, root := map[string]int64{}, d.dataDir
	// WalkDir does not follow a link, not even at its start.
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	// What cannot be read, or is deleted meanwhile, does not count.
	_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return nil
		}
		if info, err := e.Info(); err == nil {
			rel, _ := filepath.Rel(root, path)
			sizes[d.partOf(filepath.ToSlash(rel))] += info.Size()
		}
		return nil
	})
	out := make([]Part, 0, len(sizes))
	for name, n := range sizes {
		out = append(out, Part{name, n})
	}
	slices.SortFunc(out, func(a, b Part) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), strings.Compare(a.Name, b.Name))
	})
	return out
}

func (d *Disks) partOf(rel string) string {
	for start, name := range d.parts {
		if strings.HasPrefix(rel, start) {
			return name
		}
	}
	return "other"
}
