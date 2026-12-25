package operations

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

// summary aggregates the plugin versions held back from each host
// because its agent is too old with each host's build against
// latest. Only affected hosts are listed, and none that latest has no
// agent for: there is nothing to upgrade it to.
func (u *AgentUpgrades) summary(ctx context.Context, reach storage.HostReach, projectID string, latest AgentRelease) (UpgradeSummary, error) {
	out := UpgradeSummary{
		LatestAgentVersion: latest.Version,
		HeldBackPlugins:    []HeldBackPlugin{},
		Hosts:              []UpgradeSummaryHost{},
	}
	hosts, err := u.db.Hosts().ListByProject(ctx, reach, projectID)
	if err != nil {
		return out, err
	}
	blocks, err := u.db.PluginInstallBlocks().ListByProject(ctx, reach, projectID)
	if err != nil {
		return out, err
	}
	byAgent := map[string][]storage.PluginInstallBlock{}
	for _, b := range blocks {
		byAgent[b.AgentID] = append(byAgent[b.AgentID], b)
	}
	agg := heldBackAggregate{plugins: map[heldBackKey]*HeldBackPlugin{}, ids: map[string]bool{}}
	for _, host := range hosts {
		if host.AgentID == "" || !latest.runsOn(host) {
			continue
		}
		row := u.summaryRow(host, latest.Version, byAgent[host.AgentID], &agg)
		if !row.HeldBack && !row.Outdated {
			continue
		}
		out.add(row)
	}
	for _, p := range agg.plugins {
		out.HeldBackPlugins = append(out.HeldBackPlugins, *p)
	}
	sort.Slice(out.HeldBackPlugins, func(i, j int) bool {
		a, b := out.HeldBackPlugins[i], out.HeldBackPlugins[j]
		if a.PluginID != b.PluginID {
			return a.PluginID < b.PluginID
		}
		return a.Version < b.Version
	})
	out.HeldBackPluginCount = len(agg.ids)
	return out, nil
}

func (s *UpgradeSummary) add(row UpgradeSummaryHost) {
	s.AffectedHosts++
	if row.Online {
		s.OnlineAffectedHosts++
	}
	if row.HeldBack {
		s.HeldBackHosts++
	}
	if row.Outdated {
		s.OutdatedHosts++
	}
	s.Hosts = append(s.Hosts, row)
}

type heldBackKey struct{ id, version string }

// heldBackAggregate counts held-back plugin versions across hosts.
type heldBackAggregate struct {
	plugins map[heldBackKey]*HeldBackPlugin
	ids     map[string]bool
}

func (a *heldBackAggregate) add(b storage.PluginInstallBlock) {
	a.ids[b.PluginID] = true
	k := heldBackKey{b.PluginID, b.Version}
	p := a.plugins[k]
	if p == nil {
		p = &HeldBackPlugin{PluginID: b.PluginID, Version: b.Version, Reasons: []string{}}
		a.plugins[k] = p
	}
	p.Hosts++
	if !slices.Contains(p.Reasons, b.Reason) {
		p.Reasons = append(p.Reasons, b.Reason)
	}
}

func (u *AgentUpgrades) summaryRow(host *storage.Host, latest string, blocks []storage.PluginInstallBlock, agg *heldBackAggregate) UpgradeSummaryHost {
	row := UpgradeSummaryHost{
		HostID:       host.ID,
		AgentID:      host.AgentID,
		Hostname:     host.Hostname,
		Online:       HostOnline(host, time.Now()),
		BuildVersion: host.BuildVersion,
		LegacyAgent:  host.AgentSupport == nil,
		Outdated:     AgentVersionOlder(host.BuildVersion, latest),
		Blocks:       []PluginInstallBlock{},
	}
	for _, b := range blocks {
		missing := append([]string{}, b.Missing...)
		row.Blocks = append(row.Blocks, PluginInstallBlock{
			PluginID: b.PluginID, Version: b.Version, Reason: b.Reason, Missing: missing,
			Source: b.Source, CreatedAtMs: b.CreatedAt, UpdatedAtMs: b.UpdatedAt,
		})
		// An "unsupported plugin" block is not fixed by an agent
		// upgrade; it shows on the host but does not count.
		if !strings.HasPrefix(b.Reason, plugincompat.NeedsUpgradePrefix) {
			continue
		}
		row.HeldBack = true
		agg.add(b)
	}
	return row
}
