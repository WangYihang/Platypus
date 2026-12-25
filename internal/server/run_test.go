//go:build unix

package server

import (
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// serverEvents are the rows that the server wrote about itself.
func serverEvents(t *testing.T, cfg *config.Options) (actions []string) {
	t.Helper()
	db, err := storage.OpenExisting(cfg.DatabaseDSN())
	if err != nil {
		return nil // not there yet
	}
	defer func() { _ = db.Close() }()
	rows, _, _ := db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Limit: 50})
	for _, r := range rows {
		actions = append(actions, r.Action)
	}
	return actions
}

// The log is written in the background, and the server ends right after.
func TestRunRecordsItsStop(t *testing.T) {
	cfg := &config.Options{DataDir: t.TempDir(), CAKEK: strings.Repeat("7e", 32), Listen: "127.0.0.1:0", ListenPlain: true, ExternalAddr: "127.0.0.1:1", MetricsListen: "off"}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		Run(cfg)
	}()
	for !slices.Contains(serverEvents(t, cfg), "server.start") {
		if t.Context().Err() != nil {
			t.Fatal("did not start")
		}
		time.Sleep(time.Millisecond)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	<-ended
	if got := serverEvents(t, cfg); !slices.Contains(got, "server.stop") {
		t.Errorf("%v", got)
	}
}
