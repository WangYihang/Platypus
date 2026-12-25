package access

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Deleting a project ends its agent's link for good and removes the casts; the
// log stays. The project whose CA signs the server's certificate stays, too.
func TestDeleteProject(t *testing.T) {
	dir := t.TempDir()
	s := newAccessServerOn(t, storagetest.OpenDB(t), dir, &config.Options{}).listen(t)
	root := s.sessionOf(t, s.root.ID)
	must(t, s.db.TerminalRecordings().Create(t.Context(), &storage.TerminalRecording{
		ID: "rec", ProjectID: s.here.id, HostID: s.here.host.ID, FilePath: "rec.cast",
		Status: storage.RecordingStatusCompleted, StartedAt: time.Now(),
	}))
	cast := filepath.Join(dir, "objects", "recordings", "rec.cast")
	must(t, os.MkdirAll(filepath.Dir(cast), 0o700))
	must(t, os.WriteFile(cast, []byte("{}\n"), 0o600))

	pub, key, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	must(t, s.db.Hosts().Approve(t.Context(), s.here.host.ID, s.root.ID, "", time.Now()))
	cert, err := pki.New(s.db).IssueAgentCert(t.Context(), pki.IssueInput{ProjectID: s.here.id, AgentID: s.here.host.AgentID, AgentPubKey: pub})
	must(t, err)
	agent, err := s.dial(t, key, []byte(cert.CertPEM))
	must(t, err)
	ended := make(chan struct{})
	go func() {
		serve(agent, func(*v2pb.StreamHeader, io.ReadWriteCloser) {})
		close(ended)
	}()
	for range 100 { // the link writes its session
		if live, err := s.db.Sessions().ListLiveForProject(t.Context(), storage.AllHosts(), s.here.id); err == nil && len(live) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	for _, c := range []struct {
		project string
		want    int
	}{{s.here.id, http.StatusNoContent}, {s.here.id, http.StatusNotFound}, {storage.DefaultProjectID, http.StatusConflict}} {
		if w := s.do(http.MethodDelete, "/api/v1/projects/"+c.project, root, ""); w.Code != c.want {
			t.Fatalf("delete %s: %d %s, want %d", c.project, w.Code, w.Body, c.want)
		}
	}
	var left struct {
		Projects []struct {
			ID    string
			Signs bool `json:"signs_server_certificate"`
		}
	}
	s.get(t, "/api/v1/projects", root, &left)
	for _, p := range left.Projects {
		if p.Signs != (p.ID == storage.DefaultProjectID) {
			t.Errorf("project %s: signs the server's certificate: %v", p.ID, p.Signs)
		}
	}
	within(t, "the agent's link", ended)
	if _, err := s.dial(t, key, []byte(cert.CertPEM)); err == nil {
		t.Error("the agent connected again")
	}
	if _, err := os.Stat(cast); !os.IsNotExist(err) {
		t.Errorf("the cast is still there: %v", err)
	}
	for range 100 { // the log is written in the background
		log, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{ProjectID: &s.here.id, Actions: []string{"project.delete"}})
		must(t, err)
		if len(log) > 0 && log[len(log)-1].TargetLabel == "here" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("the deletion is not in the project's log")
}
