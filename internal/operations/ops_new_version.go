package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

// NewVersion is what administrators are told of a newer version.
type NewVersion struct {
	// Version is "" when there is nothing to tell.
	Version string
	// Security: this server is older than the oldest version without a
	// known security problem.
	Security bool
}

// HideNewVersionRequest hides the notice of Version, for all administrators.
type HideNewVersionRequest struct {
	Version string
}

func (*HideNewVersionRequest) scope() Scope { return Scope{Server: true} }

func (s *Service) getNewVersion(ctx context.Context, _ *Call, _ *SettingsRequest) (*NewVersion, error) {
	reg, err := s.needSettings()
	if err != nil {
		return nil, err
	}
	var known storage.NewVersion
	var hidden string
	if !reg.NewVersionNotice() {
		return &NewVersion{}, nil
	}
	if _, err := s.db.State(ctx, storage.StateNewVersion, &known); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the new version", Err: err}
	}
	if _, err := s.db.State(ctx, storage.StateHiddenVersion, &hidden); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the hidden version", Err: err}
	}
	// The answer can be from before an upgrade, or from the open edition: the
	// releases are of that.
	if version.Edition != "" || known.Version == "" || known.Version == hidden || !version.OlderRelease(version.Version, known.Version) {
		return &NewVersion{}, nil
	}
	return &NewVersion{
		Version:  known.Version,
		Security: known.SecureFrom != "" && version.OlderRelease(version.Version, known.SecureFrom),
	}, nil
}

func (s *Service) hideNewVersion(ctx context.Context, c *Call, req *HideNewVersionRequest) (*Done, error) {
	if version.Canonical(req.Version) == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "version is not a version")
	}
	c.setTarget("version", req.Version, req.Version)
	if err := s.db.SetState(ctx, storage.StateHiddenVersion, req.Version); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "hide the version", Err: err}
	}
	return &Done{}, nil
}
