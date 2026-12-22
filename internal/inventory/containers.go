package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/containers"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The container collector (#446), for Linux only.
const (
	ContainersPluginID = "com.platypus.sys-containers-linux"
	containersMethod   = "collect_containers"
)

var containersPlugins = map[string]string{"": ContainersPluginID}

// containersLimits bound one collection.
type containersLimits struct {
	gatherLimits
	containers, images int
}

var defaultContainersLimits = containersLimits{gatherLimits: defaultGatherLimits, containers: 5000, images: 5000}

type containersState struct {
	gathered
	audit      *containers.Audit
	containers []*storage.Container
	images     []*storage.ContainerImage
	limits     containersLimits
}

func (s *containersState) addItem(item string, raw json.RawMessage) error {
	switch item {
	case "runtime":
		if err := appendItem(raw, &s.audit.Runtimes); err != nil {
			return err
		}
		if r := s.audit.Runtimes[len(s.audit.Runtimes)-1]; r.Message != "" && r.Status != containers.StatusMissing {
			s.cover.Missing(fmt.Sprintf("the containers and images of %s: %s", r.Runtime, r.Message))
		}
		return nil
	case "container":
		if len(s.containers) >= s.limits.containers {
			s.drop(fmt.Sprintf("containers left out, over %d on the host", s.limits.containers))
			return nil
		}
		if !s.fits(raw) {
			return nil
		}
		if err := appendItem(raw, &s.containers); err != nil {
			return err
		}
		c := s.containers[len(s.containers)-1]
		s.audit.States[c.State]++
		s.last = c.Runtime + " container " + c.Name
		return nil
	case "image":
		if len(s.images) >= s.limits.images {
			s.drop(fmt.Sprintf("images left out, over %d on the host", s.limits.images))
			return nil
		}
		if !s.fits(raw) {
			return nil
		}
		if err := appendItem(raw, &s.images); err != nil {
			return err
		}
		img := s.images[len(s.images)-1]
		s.last = img.Runtime + " image " + img.ID
		return nil
	}
	s.unknown(item)
	return nil
}

// CollectContainers collects the containers and images on the host and
// stores them with their findings, under the rules of CollectAutostart. A
// runtime that cannot be asked is part of the result, not a failure.
func CollectContainers(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (*containers.Audit, error) {
	return collectContainers(ctx, svc, db, host, defaultContainersLimits)
}

func collectContainers(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, limits containersLimits,
) (*containers.Audit, error) {
	if host == nil || host.AgentID == "" {
		return nil, ErrNoAgent
	}
	s := &containersState{
		audit: &containers.Audit{
			Coverage:     hostaudit.Coverage{CollectedAtUnix: time.Now().UTC().Unix(), Warnings: []hostaudit.Warning{}},
			RulesVersion: containers.RulesVersion, Runtimes: []containers.Runtime{}, States: map[string]int{},
		},
		limits: limits,
	}
	s.gathered = gathered{cover: &s.audit.Coverage, limits: limits.gatherLimits, what: "containers and images", add: s.addItem}
	if err := s.gather(ctx, svc, host.AgentID, pluginForOS(containersPlugins, host.OS), containersMethod, nil); err != nil {
		return nil, err
	}
	containers.Sort(s.containers, s.images)
	containers.CountUse(s.containers, s.images)
	findings := containers.Evaluate(s.audit.Runtimes, s.containers)
	s.audit.ContainersTotal, s.audit.ImagesTotal = len(s.containers), len(s.images)
	s.audit.ItemsDigest = contentHash([]any{s.containers, s.images})
	undated := *s.audit
	undated.CollectedAtUnix = 0
	snap, err := auditSnapshot(host, s.audit.CollectedAtUnix, s.audit, &undated)
	if err != nil {
		return nil, err
	}
	return s.audit, db.Containers().Save(ctx, snap, s.containers, s.images, findings)
}

func containersStatusWarnings(a *containers.Audit) []string {
	if a == nil {
		return nil
	}
	return statusWarnings(a.Notes(), "see Containers")
}
