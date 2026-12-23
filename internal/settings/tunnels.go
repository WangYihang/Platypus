package settings

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Tunnels are the settings of port forwarding (#491). 0 is no limit.
type Tunnels struct {
	Enabled                              bool
	MaxPerUser, MaxPerHost, MaxPerServer int
	ConnectionIdle, Idle, MaxLife        time.Duration
}

// Tunnels reads them from the database, not from the cache: they decide
// whether what is open may stay open, and an error must not look like a
// default.
func (r *Registry) Tunnels(ctx context.Context) (Tunnels, error) {
	enabled := DefaultTunnelsEnabled
	n := map[string]int{}
	if r.db != nil {
		rows, err := r.db.AdminSettings().All(ctx)
		if err != nil {
			return Tunnels{}, err
		}
		for _, row := range rows {
			var v int
			switch {
			case row.Key == KeyTunnelsEnabled:
				if json.Unmarshal([]byte(row.Value), &enabled) != nil {
					enabled = DefaultTunnelsEnabled
				}
			case IsTunnelKey(row.Key) && json.Unmarshal([]byte(row.Value), &v) == nil:
				n[row.Key] = v
			}
		}
	}
	get := func(key string) int {
		if v, ok := n[key]; ok {
			return max(v, 0)
		}
		return intDefaults[key]
	}
	return Tunnels{
		Enabled:    enabled,
		MaxPerUser: get(KeyTunnelsMaxPerUser), MaxPerHost: get(KeyTunnelsMaxPerHost), MaxPerServer: get(KeyTunnelsMaxPerServer),
		ConnectionIdle: time.Duration(get(KeyTunnelsConnectionIdleMinutes)) * time.Minute,
		Idle:           time.Duration(get(KeyTunnelsIdleMinutes)) * time.Minute,
		MaxLife:        time.Duration(get(KeyTunnelsMaxHours)) * time.Hour,
	}, nil
}

// IsTunnelKey reports whether key is one of the settings of port forwarding.
func IsTunnelKey(key string) bool { return strings.HasPrefix(key, "tunnels.") }
