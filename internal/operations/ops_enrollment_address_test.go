package operations

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// An address that is new to the server is remembered for who may change its
// settings. Others hear who can.
func TestInstallCommandForANewAddress(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	reg := settings.New(f.db, &config.Options{ExternalAddr: "old.test:443"})
	f.svc = New(Deps{DB: f.db, Settings: reg, Enrollment: enrollment.New(f.db), AgentHostAllowed: func(host string) bool {
		return slices.ContainsFunc(reg.Addresses(ctx), func(a string) bool { return link.NormalizeHost(a) == host })
	}})
	issue := func(caller, addr string) error {
		_, err := f.svc.IssueInstallArtifact.Do(ctx, f.callers[caller], &IssueInstallArtifactRequest{Project: "A", ServerEndpoint: addr})
		return err
	}
	if err := issue("admin", "new.test:443"); KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "admin:settings") {
		t.Fatalf("an administrator of the project: %v", err)
	}
	if got := reg.Addresses(ctx); len(got) != 1 {
		t.Fatalf("refused, but remembered: %v", got)
	}
	if err := issue("global-admin", "new.test:443"); err != nil {
		t.Fatal(err)
	}
	if got := reg.Addresses(ctx); !slices.Equal(got, []string{"old.test:443", "new.test:443"}) {
		t.Fatalf("addresses = %v", got)
	}
	if err := issue("admin", "new.test:443"); err != nil {
		t.Fatalf("an address that is known now: %v", err)
	}
}
