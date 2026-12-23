package access

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Every route that says which agents there are asks the distributor of
// this server.
func TestRoutesKnowTheAgentRelease(t *testing.T) {
	const release = "v2.0.0-rc.2"
	oldVersion, dir := version.Version, t.TempDir()
	t.Cleanup(func() { version.Version = oldVersion })
	version.Version = release
	must(t, os.MkdirAll(filepath.Join(dir, "releases", "manifest"), 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "releases", "manifest", "stable.json"),
		[]byte(`{"version":"`+release+`","channel":"stable","artifacts":[{"os":"linux","arch":"amd64","key":"k"}]}`), 0o600))
	s := newAccessServerOn(t, storagetest.OpenDB(t), dir, &config.Options{})
	_, err := s.db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
		ProjectID: s.here.id, MachineID: "m-old", Hostname: "old", OS: "linux", AgentID: "agent-old", BuildVersion: "v2.0.0-rc.1", SeenAt: time.Now().UTC(),
	})
	must(t, err)
	token, project := s.sessionOf(t, s.root.ID), "/api/v1/projects/"+s.here.id

	var offered struct {
		Version   string
		Platforms []struct{ OS, Arch string }
	}
	s.get(t, "/api/v1/install/platforms", token, &offered)
	if offered.Version != release || len(offered.Platforms) != 1 {
		t.Errorf("install/platforms: %+v; want %s for linux/amd64", offered, release)
	}
	var summary operations.UpgradeSummary
	s.get(t, project+"/agent_upgrades/summary", token, &summary)
	if summary.LatestAgentVersion != release || summary.OutdatedHosts != 1 {
		t.Errorf("agent_upgrades/summary: %+v; want one host older than %s", summary, release)
	}
	var list struct{ Hosts []struct{ Hostname string } }
	s.get(t, project+"/hosts?agent=outdated", token, &list)
	if len(list.Hosts) != 1 || list.Hosts[0].Hostname != "old" {
		t.Errorf("outdated hosts: %+v; want old", list.Hosts)
	}
	w := s.do(http.MethodPost, project+"/enrollment-presets/seed", token, "")
	if !strings.Contains(w.Body.String(), `"target_arch":"amd64"`) {
		t.Errorf("seeded presets: %d %s; want one for linux/amd64", w.Code, w.Body)
	}
}
