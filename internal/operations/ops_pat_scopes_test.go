package operations

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// patCaller is base calling with a personal access token.
func patCaller(base *Caller, origin Origin, scopes ...string) *Caller {
	c := *base
	c.Token, c.TokenID, c.Limits = true, "tok-1", &storage.TokenProjects{All: true}
	c.Scopes, c.Origin = scopes, origin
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
		c := patCaller(operator, origin, "hosts:read", "hosts:exec")
		if err := f.call("exec", c, f.dbA); !allowed(err) {
			t.Errorf("%s: scoped operator token exec: %v", origin, err)
		}
		// The token lacks the scope: refused, whatever the role.
		c = patCaller(operator, origin, "hosts:read")
		if err := f.call("exec", c, f.dbA); allowed(err) {
			t.Errorf("%s: token without hosts:exec could exec", origin)
		}
		if err := f.call("list_processes", c, f.dbA); !allowed(err) {
			t.Errorf("%s: token with hosts:read could not read: %v", origin, err)
		}
		// The token carries the scope, the project role lacks it.
		c = patCaller(viewer, origin, "hosts:read", "hosts:exec")
		if err := f.call("exec", c, f.dbA); allowed(err) {
			t.Errorf("%s: viewer's token could exec", origin)
		}
		// Not a member of B: the scope does not open it.
		if err := f.call("exec", patCaller(operator, origin, "hosts:exec"), f.dbB); allowed(err) {
			t.Errorf("%s: token reached a project its owner is not in", origin)
		}
	}
}

// A token without scopes, which v2.0.0-rc.1 could make, does nothing.
func TestPATWithoutScopesDoesNothing(t *testing.T) {
	f := newFixture(t)
	for _, origin := range []Origin{OriginREST, OriginMCP} {
		for _, op := range []string{"exec", "list_processes"} {
			if err := f.call(op, patCaller(f.callers["operator"], origin), f.dbA); allowed(err) {
				t.Errorf("%s: %s with a token without scopes", origin, op)
			}
		}
	}
}
