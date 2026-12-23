package storage

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
)

// storedService is a ServiceUsage in the services column, with short names
// and whole numbers of 1/diskScale.
type storedService struct {
	Name      string `json:"n"`
	Container int64  `json:"i,omitempty"`
	CPU       int64  `json:"c,omitempty"`
	Memory    int64  `json:"m,omitempty"`
}

// encodeServices is nil for none.
func encodeServices(all []ServiceUsage) (any, error) {
	if len(all) == 0 {
		return nil, nil //nolint:nilnil // NULL
	}
	out := make([]storedService, len(all))
	for i, s := range all {
		out[i] = storedService{
			Name: s.Name, Container: boolInt(s.Container),
			CPU: int64(math.Round(s.CPU * diskScale)), Memory: int64(math.Round(s.Memory * diskScale)),
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("host usage: encode services: %w", err)
	}
	return string(raw), nil
}

func decodeServices(raw string) ([]ServiceUsage, error) {
	var stored []storedService
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return nil, fmt.Errorf("host usage: decode services: %w", err)
	}
	out := make([]ServiceUsage, len(stored))
	for i, s := range stored {
		out[i] = ServiceUsage{Name: s.Name, Container: s.Container != 0, CPU: float64(s.CPU) / diskScale, Memory: float64(s.Memory) / diskScale}
	}
	return out, nil
}

// joinServices adds more to all, which it does not change: of a service in
// both, the most it used.
func joinServices(all, more []ServiceUsage) []ServiceUsage {
	if len(more) == 0 {
		return all
	}
	out := slices.Clone(all)
	for _, s := range more {
		i := slices.IndexFunc(out, func(o ServiceUsage) bool { return o.Name == s.Name && o.Container == s.Container })
		if i < 0 {
			out = append(out, s)
			continue
		}
		out[i].CPU, out[i].Memory = max(out[i].CPU, s.CPU), max(out[i].Memory, s.Memory)
	}
	return out
}
