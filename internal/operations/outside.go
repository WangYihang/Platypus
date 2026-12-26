package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/storage"
)

// This file is for the operations of an edition, whose code is in another
// module (server.Edition).

// Outside is the request of such an operation: its Body, and what the
// permission is checked on.
type Outside[Body any] struct {
	Body Body
	On   Scope
}

func (r *Outside[Body]) scope() Scope { return r.On }

// Define registers such an operation on s. It gets the same checks and the
// same entry in the activity log as one of this package.
func Define[Body, Res any](s *Service, spec Spec, run RunFunc[Outside[Body], Res]) *Op[Outside[Body], Res] {
	return define(s, spec, run)
}

// NameActors sets the names that readers of the activity log see.
func NameActors(ctx context.Context, db *storage.DB, rows []*storage.Activity) error {
	return nameActors(ctx, db, rows)
}
