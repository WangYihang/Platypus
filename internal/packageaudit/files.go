package packageaudit

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// FileCheck is the last comparison of installed programs and libraries with
// their packages (#476). It reads every installed file, so it only runs when
// someone asks for it.
type FileCheck struct {
	Manager      string `json:"manager"`
	CheckedUnix  int64  `json:"checked_at_unix"`
	ChangedTotal int    `json:"changed_total" jsonschema:"Also those that are not listed."`
	NotRead      int    `json:"not_read" jsonschema:"Programs and libraries the agent may not read, so nobody knows."`
}

type ChangedFile struct {
	Path string `json:"path"`
}

// Changed is the answer of sys-pkg-linux, changed_files.
type Changed struct {
	Manager string `json:"manager"`
	// Unknown says why it is not known; then nothing else is to be used.
	Unknown    string   `json:"unknown"`
	Files      []string `json:"files"`
	FilesTotal int      `json:"files_total"`
	NotRead    int      `json:"not_read"`
}

// What the plugin lists at most. It is held to it here too: each later audit of
// the host carries the list along.
const (
	maxChangedFiles = 200
	maxChangedPath  = 1000
)

// bound cuts what a host can make as long as it likes.
func (c *Changed) bound() {
	c.Manager = hostaudit.OneLine(c.Manager)
	seen := map[string]bool{}
	c.Files = slices.DeleteFunc(c.Files, func(path string) bool {
		if len(seen) == maxChangedFiles || len(path) > maxChangedPath || seen[path] {
			return true
		}
		seen[path] = true
		return false
	})
	c.FilesTotal, c.NotRead = max(c.FilesTotal, len(c.Files)), max(c.NotRead, 0)
}

// Items are those of the types OnDemand.
func (c *Changed) Items(now time.Time) (*FileCheck, []*storage.AuditItem) {
	c.bound()
	check := &FileCheck{Manager: c.Manager, CheckedUnix: now.Unix(), ChangedTotal: c.FilesTotal, NotRead: c.NotRead}
	out := []*storage.AuditItem{stored("", &Item{Type: TypeFileCheck, FileCheck: check})}
	for _, path := range c.Files {
		out = append(out, stored(path, &Item{Type: TypeChanged, Changed: &ChangedFile{Path: path}}))
	}
	for _, it := range out {
		v := it.Item.(*Item)
		v.Flags = v.judge(now)
		it.Flags = v.Flags
	}
	return check, out
}

// Restore makes items from the database what they were when they were saved.
func Restore(items []*storage.AuditItem) error {
	for _, it := range items {
		v := &Item{}
		if err := json.Unmarshal(it.Item.(json.RawMessage), v); err != nil {
			return fmt.Errorf("read a stored item: %w", err)
		}
		it.Seq, it.Item, it.Flags = 0, v, v.Flags
	}
	return nil
}
