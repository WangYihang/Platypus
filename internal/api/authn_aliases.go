package api

import "github.com/WangYihang/Platypus/internal/authn"

// The authentication layer lives in internal/authn; these aliases keep
// the names the HTTP adapter and its wiring in cmd/ have always used.
type (
	// TokenVerifier is authn.TokenVerifier.
	TokenVerifier = authn.TokenVerifier
	// CAPool is authn.CAPool.
	CAPool = authn.CAPool
)

// SessionIdleWindow is authn.SessionIdleWindow.
const SessionIdleWindow = authn.SessionIdleWindow

var (
	// NewTokenVerifier is authn.NewTokenVerifier.
	NewTokenVerifier = authn.NewTokenVerifier
	// NewCAPool is authn.NewCAPool.
	NewCAPool = authn.NewCAPool
	// ProjectsCAPool is authn.ProjectsCAPool.
	ProjectsCAPool = authn.ProjectsCAPool
	// ProjectCA is authn.ProjectCA.
	ProjectCA = authn.ProjectCA
)
