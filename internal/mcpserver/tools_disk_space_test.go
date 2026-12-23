package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
)

// A model gets one level of the tree at a time.
func TestViewDiskSpace(t *testing.T) {
	entry := func(name string, entries ...operations.DiskSpaceTree) operations.DiskSpaceTree {
		return operations.DiskSpaceTree{DiskSpaceEntry: operations.DiskSpaceEntry{Name: name, Bytes: 5}, Entries: entries}
	}
	raw, err := json.Marshal(viewDiskSpace(nil, &operations.HostDiskSpace{Result: &operations.DiskSpaceResult{Tree: entry("/", entry("var", entry("log")))}}))
	if got := string(raw); err != nil || !strings.Contains(got, `"entries":[{"name":"var","bytes":5}]`) || strings.Contains(got, `"log"`) {
		t.Errorf("view = %s, %v", got, err)
	}
	if v := viewDiskSpace(nil, &operations.HostDiskSpace{HostID: "h"}); v.Result != nil || v.HostID != "h" {
		t.Errorf("list = %+v", v)
	}
}
