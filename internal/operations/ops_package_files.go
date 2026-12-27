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
	var check *PackageFileCheck
	err := s.readNow(ctx, c, c.Host, inventory.ReadPackageFiles, inventory.FileCheckTimeout, func(ctx context.Context) (err error) {
		check, err = inventory.CheckPackageFiles(ctx, s.links, s.db, c.Host)
		return err
	})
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
