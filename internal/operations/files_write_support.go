package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/pkg/version"
)

// What a host can write in one stream depends on its agent and on its
// sys-files-write. An older pair keeps every frame it received in
// the plugin's 16 MiB of memory, so a stream dies after 11 MiB and leaves
// a cut file; and an older agent writes an append from the start of the
// file. Both are refused before the agent opens, and so empties, the file.

const (
	filesWritePlugin = "com.platypus.sys-files-write"
	// filesWriteFreesSince is the first version that frees the frames
	// itself, so that it takes any size on an older agent too.
	filesWriteFreesSince = "1.0.2"
	// MaxWriteOldAgent is the most an older pair takes in one stream:
	// what fits in the plugin's memory, less a margin.
	MaxWriteOldAgent = 10 << 20
)

// uploadFiles is hostFiles for a write.
func (s *Service) uploadFiles(ctx context.Context, c *Call, req *HostFilesRequest) (*HostFiles, error) {
	h, err := s.hostFiles(ctx, c, req)
	if err != nil {
		return nil, err
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	support := plugincompat.Resolve(h.Host.AgentSupport)
	h.canAppend = support.HasFeature(plugincompat.FeatureFileWriteAppend)
	h.anySize = support.HasFeature(plugincompat.FeatureStreamResultsFreed) || s.pluginFreesFrames(ctx, h.Host.ID)
	return h, nil
}

// pluginFreesFrames reports whether the host last reported a
// sys-files-write that frees the frames it received.
func (s *Service) pluginFreesFrames(ctx context.Context, hostID string) bool {
	if s.db == nil {
		return false
	}
	plugins, err := s.db.HostPlugins().ReportedByHost(ctx, hostID)
	if err != nil {
		log.Warn("file write: plugins of host %s: %v", hostID, err)
	}
	for _, p := range plugins {
		if p.PluginID == filesWritePlugin {
			return version.Compare(p.Version, filesWriteFreesSince) >= 0
		}
	}
	return false
}

// CheckWrite refuses a write the host would do wrong: size bytes, -1 when
// unknown, added to the end of the file with appendMode. Call it before
// opening the stream, which empties the file.
func (h *HostFiles) CheckWrite(size int64, appendMode bool) error {
	switch {
	case appendMode && !h.canAppend:
		return Errorf(apierror.CodeUnsupported, "this agent cannot add to the end of a file; upgrade the agent")
	case h.anySize:
		return nil
	case size < 0:
		return Errorf(apierror.CodeInvalidArgument, "the agent on this host needs to know the size: send Content-Length")
	case size > MaxWriteOldAgent:
		return Errorf(apierror.CodeTooLarge, "the agent on this host takes files up to %d MiB; upgrade the agent to upload larger ones", MaxWriteOldAgent>>20)
	}
	return nil
}
