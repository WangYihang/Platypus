package hostmetrics

import (
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	maxServices = 10
	maxKills    = 20
	maxName     = 128 // characters
	maxKillID   = 64
	// maxKillAge is how long a host can have been up: its log goes back
	// to its start.
	maxKillAge = 10 * 365 * 24 * time.Hour
	// maxMemory is more than a host can have, in bytes.
	maxMemory = 1 << 50
)

func cleanServices(all []*v2pb.ServiceUsage) []storage.ServiceUsage {
	var out []storage.ServiceUsage
	for _, s := range all[:min(len(all), maxServices)] {
		cpu, memory := float64(s.GetCpuPercent()), float64(s.GetMemoryPercent())
		if name := cleanName(s.GetName(), maxName); name != "" && within(cpu, maxPercent) && within(memory, maxPercent) {
			out = append(out, storage.ServiceUsage{Name: name, Container: s.GetContainer(), CPU: cpu, Memory: memory})
		}
	}
	return out
}

// cleanKills returns the kills of a sample that ended at end, without
// their host.
func cleanKills(all []*v2pb.OomKill, end, now time.Time) []storage.OomKill {
	var out []storage.OomKill
	for _, k := range all[:min(len(all), maxKills)] {
		id := cleanName(k.GetId(), maxKillID)
		if id == "" || k.GetAgeMs() > uint64(maxKillAge/time.Millisecond) || k.GetMemoryBytes() > maxMemory {
			continue
		}
		out = append(out, storage.OomKill{
			ID: id, At: end.Add(-time.Duration(k.GetAgeMs()) * time.Millisecond), Received: now, //nolint:gosec // G115: checked above
			Process: cleanName(k.GetProcess(), maxName), PID: int64(k.GetPid()), MemoryBytes: int64(k.GetMemoryBytes()), //nolint:gosec // G115: checked above
			Service: cleanName(k.GetService(), maxName), Container: k.GetContainer(), ServiceLimit: k.GetServiceLimit(),
			Kills: int64(k.GetCount()),
		})
	}
	return out
}
