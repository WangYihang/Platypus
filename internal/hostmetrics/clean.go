package hostmetrics

import (
	"strings"
	"unicode"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What a host sends is not trusted. These are the bounds of what is
// stored.
const (
	maxPercent = 100
	maxLoad    = 1e6
	maxRate    = 1e13 // bytes a second
	maxDisks   = 16
	maxMount   = 128 // characters
)

// clean returns the values of s that can be right, and whether there are
// any.
func clean(s *v2pb.HostMetricsSample) (storage.HostUsage, bool) {
	var u storage.HostUsage
	ok := false
	for kind, v := range map[storage.UsageKind]struct {
		value *v2pb.UsageValue
		limit float64
	}{
		storage.UsageCPU:            {s.GetCpuPercent(), maxPercent},
		storage.UsageMemory:         {s.GetMemoryPercent(), maxPercent},
		storage.UsageSwap:           {s.GetSwapPercent(), maxPercent},
		storage.UsageLoad:           {s.GetLoad1(), maxLoad},
		storage.UsageReceive:        {s.GetReceiveRate(), maxRate},
		storage.UsageTransmit:       {s.GetTransmitRate(), maxRate},
		storage.UsageCPUPressure:    {s.GetCpuPressure(), maxPercent},
		storage.UsageMemoryPressure: {s.GetMemoryPressure(), maxPercent},
		storage.UsageIOPressure:     {s.GetIoPressure(), maxPercent},
	} {
		avg, highest := float64(v.value.GetAvg()), float64(v.value.GetMax())
		if v.value != nil && within(avg, v.limit) && within(highest, v.limit) {
			u.Values[kind] = &storage.UsageValue{Avg: avg, Max: max(avg, highest)}
			ok = true
		}
	}
	u.Disks = cleanDisks(s.GetFileSystems())
	u.Services = cleanServices(s.GetServices())
	return u, ok || u.Disks != nil
}

// within is false for NaN too.
func within(v, limit float64) bool { return v >= 0 && v <= limit }

func cleanDisks(all []*v2pb.FileSystemUsage) map[string]float64 {
	var out map[string]float64
	for _, d := range all[:min(len(all), maxDisks)] {
		mount, used := cleanName(d.GetMountpoint(), maxMount), float64(d.GetUsedPercent())
		if mount == "" || !within(used, maxPercent) {
			continue
		}
		if out == nil {
			out = map[string]float64{}
		}
		out[mount] = used
	}
	return out
}

// cleanName drops what does not print, bytes that are no text and
// characters that change the direction of writing among it, and cuts the rest to most.
func cleanName(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > most {
		s = string(r[:most])
	}
	return s
}
