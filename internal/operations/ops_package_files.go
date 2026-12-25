package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// PackageFileCheck is here because the API description resolves it by the
// imports of this file.
type PackageFileCheck = packageaudit.FileCheck

func (s *Service) checkHostPackageFiles(ctx context.Context, c *Call, _ *RefreshRequest) (*PackageFileCheck, error) {
	if err := s.collectTarget(ctx, c); err != nil {
		return nil, err
	}
	if _, busy := s.fileChecks.LoadOrStore(c.Host.ID, true); busy {
		return nil, Errorf(apierror.CodeConflict, "the files of this host are being checked already; the result will be here when it is done")
	}
	defer s.fileChecks.Delete(c.Host.ID)
	// The result is stored also when who asked has left, or a proxy gave up.
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inventory.FileCheckTimeout)
	defer cancel()
	check, err := inventory.CheckPackageFiles(cctx, s.links, s.db, c.Host)
	switch {
	case errors.Is(err, inventory.ErrNotCollected), errors.Is(err, inventory.ErrNoFileCheck):
		return nil, &Error{Kind: apierror.CodeConflict, Msg: err.Error(), Err: err}
	case err != nil:
		return nil, s.collectFailure(ctx, c, storage.InventoryKindPackageAudit, err)
	}
	c.setMeta("changed", check.ChangedTotal)
	c.setMeta("not_read", check.NotRead)
	return check, nil
}
