package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/pkg/options"
)

// The agent logger tees every line at or above the forwarding level
// (warn by default) into the shipper.
func TestSetupLoggingTeesIntoShipper(t *testing.T) {
	logger, shipper := setupLogging(io.Discard, "text", "test-host")
	logger.Info("not forwarded at the default level")
	log.L.Warn("forwarded")
	if got := shipper.Stats().Buffered; got != 1 {
		t.Fatalf("buffered %d lines, want 1", got)
	}
}

// Every line has the ID of the enrolled agent, once however often it
// connects, and the new ID after it enrolled again.
func TestLogHasTheAgentID(t *testing.T) {
	t.Cleanup(func() { logAgentID.Store(nil) })
	var out bytes.Buffer
	logger, _ := setupLogging(&out, "json", "test-host")
	root := t.TempDir()
	promoteAgentID(root)
	logger.Info("before the enrollment")
	if strings.Contains(out.String(), "agent_id") {
		t.Errorf("an ID before the enrollment: %s", &out)
	}
	for range 2 {
		key := enrollTestIdentity(t, root, time.Now().Add(time.Hour))
		want := fmt.Sprintf(`"agent_id":"agent-%x"`, key.Public().(ed25519.PublicKey)[:4])
		promoteAgentID(root)
		promoteAgentID(root) // a reconnect
		out.Reset()
		logger.Info("the logger from the start")
		log.L.With("a", 1).Info("the one of the packages")
		for line := range strings.Lines(out.String()) {
			if strings.Count(line, "agent_id") != 1 || !strings.Contains(line, want) {
				t.Errorf("want %s once in %s", want, line)
			}
		}
	}
}

// Agents do not join the mesh yet, whatever their options say.
func TestEnrolledAgentDoesNotJoinTheMesh(t *testing.T) {
	root := t.TempDir()
	enrollTestIdentity(t, root, time.Now().Add(time.Hour))
	opts := &options.Options{MeshListen: "127.0.0.1:0", MeshDiscoveryLAN: true}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if node := tryStartMesh(ctx, quietLogger(), root, []string{"127.0.0.1:1"}, opts); node != nil {
		t.Error("an enrolled agent joined the mesh")
	}
}
