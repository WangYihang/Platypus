package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostbackups"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// backupCallTimeout is for a call, and after backupScanBudget none is made, so
	// that both fit in Timeout.
	backupCallTimeout = 45 * time.Second
	backupScanBudget  = 60 * time.Second
	// servicesMaxAge is how old the services may be that a unit is judged by.
	servicesMaxAge = 24 * time.Hour
)

// Backups. sys-files-read looks for the files, and what the kind services
// has stored says when a unit last ended well.
var hostBackups = &auditKind{
	kind: storage.InventoryKindBackups, plugins: map[string]string{"": FilesPluginID}, view: "Backups",
	rulesVersion: hostbackups.RulesVersion,
	access:       true,
	fetch:        fetchBackups,
	also:         recordBackups,
	evaluate:     func([]*storage.AuditItem) []*storage.AuditFinding { return nil },
	problems:     hostbackups.Problems,
	carried:      hostbackups.States,
	merge: func(_ *storage.HostSnapshot, stored, items []*storage.AuditItem) ([]*storage.AuditItem, error) {
		return items, hostbackups.Compare(items, stored)
	},
}

func fetchBackups(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, s *auditState) error {
	checks, err := db.Backups().OfHost(ctx, host.ID)
	if err != nil {
		return err
	}
	var files, units []*storage.BackupCheck
	for _, c := range checks {
		if c.Check.Unit != "" {
			units = append(units, c.Check)
		} else {
			files = append(files, c.Check)
		}
	}
	at := s.audit.CollectedAtUnix
	found, err := lookForBackups(ctx, svc, db, host, files, at)
	if err != nil {
		return err
	}
	ran, err := lookAtUnits(ctx, db, host.ID, units, at)
	if err != nil {
		return err
	}
	for _, b := range append(found, ran...) {
		b.Judge(nil)
		s.list = append(s.list, b.Item())
	}
	return nil
}

// newestFiles has the agent look for files that match the paths, and answers for
// each that it had time for.
func newestFiles(ctx context.Context, svc *core.AgentLinkService, agentID string, paths []string) ([]hostbackups.NewestFiles, error) {
	type wanted struct {
		Path string `json:"path"`
	}
	asked := make([]wanted, len(paths))
	for i, p := range paths {
		asked[i].Path = p
	}
	var found []hostbackups.NewestFiles
	for start := time.Now(); len(found) < len(asked) && time.Since(start) < backupScanBudget; {
		called := time.Now()
		var page hostbackups.NewestFilesPage
		err := callPluginJSON(ctx, svc, agentID, FilesPluginID, "newest_files", uint32(backupCallTimeout.Milliseconds()),
			map[string]any{"checks": asked[len(found):], "max_bytes": pageMaxBytes}, &page)
		if ctx.Err() == nil && err != nil && time.Since(called) >= backupCallTimeout {
			// One huge directory must not hide how the others are.
			page.Items = []hostbackups.NewestFiles{{Status: hostbackups.NewestTooMany, Message: fmt.Sprintf("not read within %s", backupCallTimeout)}}
			err = nil
		}
		if err != nil {
			return nil, err
		}
		if len(page.Items) == 0 || len(page.Items) > len(asked)-len(found) {
			return nil, errors.New("the collector did not answer what was asked")
		}
		found = append(found, page.Items...)
	}
	return found, nil
}

// lookForBackups looks for the files of the checks. An agent whose plugin cannot do
// it, or whose host is look only, is no failed collection: the checks say that nothing is known.
func lookForBackups(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, checks []*storage.BackupCheck, at int64,
) ([]*hostbackups.Backup, error) {
	if len(checks) == 0 {
		return nil, nil
	}
	paths := make([]string, len(checks))
	for i, c := range checks {
		paths[i] = c.Path
	}
	found, err := newestFiles(ctx, svc, host.AgentID, paths)
	why, cannot := "", ""
	switch {
	case err == nil:
	case strings.Contains(err.Error(), "host_look_only"):
		why = hostbackups.WhyLookOnly
	default:
		if err = oldPlugin(FilesPluginID, err); !PluginUnavailable(err) && !strings.HasPrefix(err.Error(), pluginTooOld) {
			return nil, err
		}
		why, cannot = hostbackups.WhyPlugin, err.Error()
	}
	out := make([]*hostbackups.Backup, len(checks))
	for i, c := range checks {
		out[i] = hostbackups.New(c, at)
		switch {
		case why != "":
			out[i].Unknown(why, cannot)
			continue
		case i >= len(found):
			out[i].Unknown(hostbackups.WhyTooMany, "the checks before it took too long")
			continue
		}
		history, _, err := db.Backups().Files(ctx, host.ID, c.ID, storage.PageOpts{Limit: 10})
		if err != nil {
			return nil, err
		}
		out[i].OfFiles(&found[i], history)
	}
	return out, nil
}

// lookAtUnits reads when the units last ended well from the stored services.
func lookAtUnits(ctx context.Context, db *storage.DB, hostID string, checks []*storage.BackupCheck, now int64) ([]*hostbackups.Backup, error) {
	if len(checks) == 0 {
		return nil, nil
	}
	repo := db.HostAudits(storage.InventoryKindServices)
	snap, err := repo.Get(ctx, hostID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, err
	}
	known := snap != nil && now-snap.CollectedAtUnix < int64(servicesMaxAge.Seconds())
	out := make([]*hostbackups.Backup, len(checks))
	for i, c := range checks {
		if !known {
			out[i] = hostbackups.New(c, now).Unknown(hostbackups.WhyNoServices, "")
			continue
		}
		unit, err := storedService(ctx, repo, hostID, c.Unit)
		if err == nil && unit != nil && unit.Triggers != "" {
			// A timer has no result, what it starts has one.
			unit, err = storedService(ctx, repo, hostID, unit.Triggers)
		}
		if err != nil {
			return nil, err
		}
		out[i] = hostbackups.New(c, snap.CollectedAtUnix).OfUnit(unit)
	}
	return out, nil
}

func storedService(ctx context.Context, repo *storage.HostAuditsRepo, hostID, name string) (*hostservices.Service, error) {
	it, err := repo.Named(ctx, hostID, name)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := &hostservices.Service{}
	return s, json.Unmarshal(it.Item.(json.RawMessage), s)
}

func recordBackups(ctx context.Context, db *storage.DB, host *storage.Host, s *auditState) error {
	newest := map[string]storage.BackupFile{}
	for _, it := range s.list {
		if f, ok := it.Item.(*hostbackups.Backup).Newest(); ok {
			newest[it.Name] = f
		}
	}
	return db.Backups().AddFiles(ctx, host.ID, newest)
}
