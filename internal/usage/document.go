package usage

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/WangYihang/Platypus/pkg/version"
)

// window is how far back hosts and features count.
const window = 30 * 24 * time.Hour

// other stands for everything that is not in a list of fields.json.
const other = "other"

// WeeklyDocument is what is sent. Its fields are those of fields.json, in the same
// order; a test holds that.
type WeeklyDocument struct {
	Format       int      `json:"format"`
	ID           string   `json:"id"`
	Version      string   `json:"version"`
	System       string   `json:"system"`
	Database     string   `json:"database" enums:"sqlite,postgres"`
	Hosts        string   `json:"hosts"`
	AgentSystems []string `json:"agent_systems"`
	OldestAgent  string   `json:"oldest_agent"`
	Features     []string `json:"features"`
}

// document makes the document of this server as of now, with the given number.
func (s *Service) document(ctx context.Context, id string) (*WeeklyDocument, error) {
	facts, err := s.DB.UsageFacts(ctx, s.now().Add(-window))
	if err != nil {
		return nil, fmt.Errorf("usage: read facts: %w", err)
	}
	replicas, err := s.DB.Replicas().Live(ctx, s.now().Add(-time.Minute))
	if err != nil {
		return nil, fmt.Errorf("usage: read replicas: %w", err)
	}
	d := &WeeklyDocument{
		Format:       Format,
		ID:           id,
		Version:      release(version.Version),
		System:       system(runtime.GOOS + "/" + runtime.GOARCH),
		Database:     s.DB.Dialect.Name(),
		Hosts:        hostRange(facts.Hosts),
		AgentSystems: []string{},
		OldestAgent:  oldest(facts.AgentVersions),
		Features:     []string{},
	}
	for _, agent := range facts.Systems {
		d.AgentSystems = append(d.AgentSystems, system(agent))
	}
	slices.Sort(d.AgentSystems)
	d.AgentSystems = slices.Compact(d.AgentSystems)
	for _, f := range []struct {
		name string
		used bool
	}{
		{"alerts", facts.AlertChannels},
		{"inspections", facts.Inspections},
		{"recordings", facts.Recordings},
		{"mcp", facts.MCP},
		{"mesh", s.Mesh()},
		{"replicas", len(replicas) > 1},
	} {
		if f.used {
			d.Features = append(d.Features, f.name)
		}
	}
	return d, nil
}

// release is a version without its "v" if it is one of a release, or "other".
// Whoever builds their own may write anything into it, such as a name.
func release(v string) string {
	if v = strings.TrimPrefix(v, "v"); patterns["version"].MatchString(v) {
		return v
	}
	return other
}

func system(s string) string {
	if slices.Contains(field("agent_systems").Some, s) {
		return s
	}
	return other
}

func field(name string) *Field {
	return &Fields[slices.IndexFunc(Fields, func(f Field) bool { return f.Name == name })]
}

// oldest is the lowest release among versions, "other" if none is a release
// and "none" if there are none.
func oldest(versions []string) string {
	if len(versions) == 0 {
		return "none"
	}
	low := other
	for _, v := range versions {
		if v = release(v); v != other && (low == other || semver.Compare("v"+v, "v"+low) < 0) {
			low = v
		}
	}
	return low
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
	case n <= 1000:
		return "201-1000"
	}
	return "more"
}
