package operations

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// patCaller is base calling with a personal access token.
func patCaller(base *Caller, mode authz.ScopeMode, origin Origin, scopes ...string) *Caller {
	c := *base
	c.Token, c.TokenID, c.Limits = true, "tok-1", &storage.TokenProjects{All: true}
	c.Scopes, c.ScopeMode = scopes, mode
	c.Origin = origin
	return &c
}

// A token's effective permissions in a project are its scopes
// intersected with its owner's role in that project, on REST and MCP
// alike. The owner here is a global viewer who is operator in
// project A.
func TestPATScopesIntersectProjectRole(t *testing.T) {
	f := newFixture(t)
	operator := f.callers["operator"]
	viewer := f.callers["viewer"]
	for _, origin := range []Origin{OriginREST, OriginMCP} {
		// The project role grants exec, the token carries it: allowed,
		// although the owner's global role (viewer) does not hold it.
		c := patCaller(operator, authz.ScopesEverywhere, origin, "hosts:read", "hosts:exec")
		if err := f.call("exec", c, f.dbA); !allowed(err) {
			t.Errorf("%s: scoped operator token exec: %v", origin, err)
		}
		// The token lacks the scope: refused, whatever the role.
		c = patCaller(operator, authz.ScopesEverywhere, origin, "hosts:read")
		if err := f.call("exec", c, f.dbA); allowed(err) {
			t.Errorf("%s: token without hosts:exec could exec", origin)
		}
		if err := f.call("list_processes", c, f.dbA); !allowed(err) {
			t.Errorf("%s: token with hosts:read could not read: %v", origin, err)
		}
		// The token carries the scope, the project role lacks it.
		c = patCaller(viewer, authz.ScopesEverywhere, origin, "hosts:read", "hosts:exec")
		if err := f.call("exec", c, f.dbA); allowed(err) {
			t.Errorf("%s: viewer's token could exec", origin)
		}
		// Not a member of B: the scope does not open it.
		if err := f.call("exec", patCaller(operator, authz.ScopesEverywhere, origin, "hosts:exec"), f.dbB); allowed(err) {
			t.Errorf("%s: token reached a project its owner is not in", origin)
		}
	}
}

// Tokens recorded without scopes keep their owner's full access on
// every surface; tokens issued before #441 keep the behaviour they had:
// scopes bind over MCP only.
func TestPATWithoutBindingScopesKeepOwnerAccess(t *testing.T) {
	f := newFixture(t)
	operator := f.callers["operator"]
	for _, origin := range []Origin{OriginREST, OriginMCP} {
		if err := f.call("exec", patCaller(operator, authz.ScopesNone, origin), f.dbA); !allowed(err) {
			t.Errorf("%s: token without scopes lost its owner's access: %v", origin, err)
		}
		// Still no more than the owner's role.
		if err := f.call("exec", patCaller(f.callers["viewer"], authz.ScopesNone, origin), f.dbA); allowed(err) {
			t.Errorf("%s: token without scopes exceeded its owner's role", origin)
		}
	}
	legacy := patCaller(operator, authz.ScopesMCPOnly, OriginREST, "hosts:read")
	if err := f.call("exec", legacy, f.dbA); !allowed(err) {
		t.Errorf("pre-#441 token over REST: %v", err)
	}
	legacy = patCaller(operator, authz.ScopesMCPOnly, OriginMCP, "hosts:read")
	if err := f.call("exec", legacy, f.dbA); allowed(err) {
		t.Errorf("pre-#441 token over MCP exceeded its scopes")
	}
}
