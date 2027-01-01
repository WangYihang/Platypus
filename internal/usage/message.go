package usage

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/pkg/version"
)

// window is how far back hosts and features count.
const window = 30 * 24 * time.Hour

// Message is what is sent. Its fields are those of fields.json, in the same
// order; a test holds that.
type Message struct {
	Format      int      `json:"format"`
	Version     string   `json:"version"`
	System      string   `json:"system"`
	Database    string   `json:"database"`
	Hosts       string   `json:"hosts"`
	HostSystems []string `json:"host_systems"`
	Age         string   `json:"age"`
	Features    []string `json:"features"`
}

// message makes the message of this server as of now.
func (s *Service) message(ctx context.Context) (*Message, error) {
	facts, err := s.DB.UsageFacts(ctx, s.now().Add(-window))
	if err != nil {
		return nil, fmt.Errorf("usage: read facts: %w", err)
	}
	replicas, err := s.DB.Replicas().Live(ctx, s.now().Add(-time.Minute))
	if err != nil {
		return nil, fmt.Errorf("usage: read replicas: %w", err)
	}
	installed, err := s.DB.InstalledAt(ctx)
	if err != nil {
		return nil, fmt.Errorf("usage: read age: %w", err)
	}
	m := &Message{
		Format: Format,
		// Whoever builds their own may write anything into the version, such as a name.
		Version:     field("version").or(strings.TrimPrefix(version.Version, "v")),
		System:      field("system").or(runtime.GOOS + "/" + runtime.GOARCH),
		Database:    s.DB.Dialect.Name(),
		Hosts:       hostRange(facts.Hosts),
		HostSystems: []string{},
		Age:         ageRange(s.now().Sub(installed)),
		Features:    []string{},
	}
	for _, os := range facts.Systems {
		if os == "darwin" {
			os = "macos"
		}
		m.HostSystems = append(m.HostSystems, field("host_systems").or(os))
	}
	slices.Sort(m.HostSystems)
	m.HostSystems = slices.Compact(m.HostSystems)
	for _, f := range []struct {
		name string
		used bool
	}{
		{"alerts", facts.Alerts},
		{"inspections", facts.Inspections},
		{"remote_desktop", facts.Desktops},
		{"port_forwarding", facts.Tunnels},
		{"mcp", facts.MCP},
		{"relay", facts.Relay},
		{"replicas", len(replicas) > 1},
	} {
		if f.used {
			m.Features = append(m.Features, f.name)
		}
	}
	return m, nil
}

func hostRange(n int) string {
	switch {
	case n == 0:
		return "0"
	case n <= 10:
		return "1-10"
	case n <= 50:
		return "11-50"
	case n <= 200:
		return "51-200"
	}
	return "over 200"
}

func ageRange(age time.Duration) string {
	const day = 24 * time.Hour
	switch {
	case age < 30*day:
		return "under 1 month"
	case age < 182*day:
		return "1-6 months"
	}
	return "over 6 months"
}
