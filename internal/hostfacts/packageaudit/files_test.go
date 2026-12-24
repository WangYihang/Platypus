package packageaudit

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestChangedFilesAreBounded(t *testing.T) {
	c := &Changed{Manager: strings.Repeat("m", 1<<20), Files: []string{"/" + strings.Repeat("p", 1<<20), "/a", "/a"}, FilesTotal: -1, NotRead: -1}
	for i := range 10_000 {
		c.Files = append(c.Files, fmt.Sprintf("/usr/bin/%d", i))
	}
	check, items := c.Items(time.Unix(1, 0))
	if len(items) != 1+maxChangedFiles || items[1].Name != "/a" || items[2].Name != "/usr/bin/0" {
		t.Errorf("%d items", len(items))
	}
	if len(check.Manager) > 1000 || check.ChangedTotal != maxChangedFiles || check.NotRead != 0 {
		t.Errorf("check: %d %d %d", len(check.Manager), check.ChangedTotal, check.NotRead)
	}
}
