package resumable

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RequiredFeature is the agent feature flag every resumable job needs
// (#406). Typed requests carry the continuation as a proto field that
// an agent built before #404 rejects, so a job on such an agent would
// fail mid-way; refusing it up front gives the operator the reason.
const RequiredFeature = plugincompat.FeatureContinuation

// ErrNeedsAgentUpgrade matches (errors.Is) every *NeedsAgentUpgradeError.
var ErrNeedsAgentUpgrade = errors.New("resumable: needs agent upgrade")

// NeedsAgentUpgradeError says the agent lacks RequiredFeature. Its
// message is the operator-facing reason, e.g.
// "needs agent upgrade: missing feature plugin_continuation".
type NeedsAgentUpgradeError struct {
	AgentID string
	Reason  string
}

func (e *NeedsAgentUpgradeError) Error() string { return e.Reason }

// Is makes errors.Is(err, ErrNeedsAgentUpgrade) work.
func (e *NeedsAgentUpgradeError) Is(target error) bool { return target == ErrNeedsAgentUpgrade }

// checkAgentSupport returns a *NeedsAgentUpgradeError unless the agent
// advertised RequiredFeature. An agent with no host row is unknown and
// treated as legacy.
func (r *Runner) checkAgentSupport(ctx context.Context, agentID string) error {
	s, err := r.db.Hosts().AgentSupportByAgentID(ctx, agentID)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		s = plugincompat.Resolve(nil)
	case err != nil:
		return err
	}
	if v := plugincompat.CheckFeature(RequiredFeature, s); !v.OK() {
		return &NeedsAgentUpgradeError{AgentID: agentID, Reason: v.Reason()}
	}
	return nil
}
