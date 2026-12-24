package readyscripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every script has both languages, says where it was tried, and is one that sh
// can read. No file is left out of the catalog.
func TestCatalog(t *testing.T) {
	if all, err := files.ReadDir("scripts"); err != nil || len(all) != len(All) {
		t.Errorf("%d files for %d scripts, %v", len(all), len(All), err)
	}
	for _, s := range All {
		for _, text := range []string{s.Name.English, s.Name.Chinese, s.About.English, s.About.Chinese, s.Text} {
			if strings.TrimSpace(text) == "" {
				t.Errorf("%s has an empty text", s.ID)
			}
		}
		if len(s.Systems) == 0 {
			t.Errorf("%s was tried nowhere", s.ID)
		}
		if out, err := exec.Command("sh", "-n", "-c", s.Text).CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s", s.ID, err, out)
		}
	}
}

// What deletes only shows it at first. The directory stands in for /var/log.
func TestDeletesNothingAtFirst(t *testing.T) {
	for _, s := range All {
		if strings.HasPrefix(s.ID, "clean-") && !strings.HasPrefix(s.Text, "#!/bin/sh\nDELETE=no ") {
			t.Errorf("%s does not begin with DELETE=no", s.ID)
		}
	}
	dir := t.TempDir()
	logs := map[string]bool{"app.log": true, "app.log.1": false, "app log.2.gz": false, "new.log.1": true}
	for name := range logs {
		file, old := filepath.Join(dir, name), time.Now().AddDate(0, 0, -40)
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if name != "new.log.1" {
			if err := os.Chtimes(file, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	text := ""
	for _, s := range All {
		if s.ID == "clean-old-logs" {
			text = strings.ReplaceAll(s.Text, "/var/log", dir)
		}
	}
	for _, deletes := range []bool{false, true} {
		if deletes {
			text = strings.Replace(text, "DELETE=no", "DELETE=yes", 1)
		}
		out, err := exec.Command("sh", "-c", text).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "app log.2.gz\n") || !strings.Contains(string(out), "2 rotated logs") {
			t.Errorf("delete %v: %v: %s", deletes, err, out)
		}
		for name, stays := range logs {
			if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != (stays || !deletes) {
				t.Errorf("delete %v, %s: %v", deletes, name, err)
			}
		}
	}
}
