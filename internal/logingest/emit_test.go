package logingest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestEmitWritesLabelledJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if err := log.Init(log.FileConfig{Path: path}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	// The server's own level does not filter forwarded lines: the
	// project's forwarding level already decided.
	log.SetLevel("error")
	t.Cleanup(func() { log.SetLevel("info") })

	Emit(context.Background(), testLabels.Normalized(), &v2pb.LogRecord{
		Message: "plugin noise", Level: v2pb.LogLevel_LOG_LEVEL_DEBUG,
		Source: v2pb.LogSource_LOG_SOURCE_PLUGIN, PluginId: "com.example.p",
		Attrs: map[string]string{"path": "/etc"},
	})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var line map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &line); err != nil {
		t.Fatalf("not one JSON line: %q", data)
	}
	want := map[string]string{
		"msg": "plugin noise", "level": "DEBUG", "service": "platypus-agent", "source": "plugin",
		"project": "p1", "host_id": "h1", "hostname": "web-01", "agent_version": "1.2.3", "plugin": "com.example.p",
	}
	for k, v := range want {
		if line[k] != v {
			t.Errorf("%s = %v, want %q", k, line[k], v)
		}
	}
	if attrs, _ := line["attrs"].(map[string]any); attrs["path"] != "/etc" {
		t.Errorf("attrs = %v", line["attrs"])
	}
}
