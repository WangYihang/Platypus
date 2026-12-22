package packageaudit

import (
	"encoding/json"
	"fmt"
	"time"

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

// Items are those of the types OnDemand.
func (c *Changed) Items(now time.Time) (*FileCheck, []*storage.AuditItem) {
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
