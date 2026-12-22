package api

import (
	"time"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// sharedLoginMaxRows bounds the table of failed sign-ins, so made-up user
// names cannot fill the database.
const sharedLoginMaxRows = 100_000

// sharedLoginLimits are the limits of loginThrottle, for the count that
// replicas share.
func sharedLoginLimits() authn.LoginLimits {
	return authn.LoginLimits{
		Window: loginRateWindow, MaxFailures: loginRateMaxFailures,
		FreeFailures: userFreeFailures, LockFor: userLockFor, ForgetAfter: userForgetAfter,
		Now: time.Now, MaxRows: sharedLoginMaxRows,
	}
}

// ShareLoginThrottle counts failed sign-ins together with the other
// replicas, which hold the same clusterSecret (#505). Call at startup.
func (h *AuthHandler) ShareLoginThrottle(db *storage.DB, clusterSecret []byte) *AuthHandler {
	h.deps.LoginThrottle = authn.NewSharedLoginThrottle(db, clusterSecret, sharedLoginLimits(), h.deps.LoginThrottle)
	h.ops = operations.New(h.deps)
	return h
}
