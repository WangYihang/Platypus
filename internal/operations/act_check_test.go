package operations

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What a call does on an agent cannot be taken back, so a caller who loses the
// session or the right after the authorization does not get that far.
func TestAnAgentGetsNothingFromAnEndedSession(t *testing.T) {
	onBothDatabases(t, func(t *testing.T, l *lateChange) {
		ctx, db := t.Context(), l.db
		var asked atomic.Int64
		links := core.NewAgentLinkService()
		links.Register("ag-web-a", fakeStreamSession(t, func(_ *v2pb.StreamHeader, s io.ReadWriteCloser) {
			asked.Add(1)
			_ = s.Close()
		}))
		l.use(New(Deps{DB: db, Links: links, Desktops: NewDesktops(db, links, settings.New(db, nil), nil, nil)}))
		s := l.svc
		for _, register := range []func(){
			s.registerExec, s.registerSessions, s.registerFileRPCs, s.registerFileStreams, s.registerTerminal, s.registerDesktops, s.registerPlugins,
			s.registerUpgrades, s.registerControlProof, s.registerHostEnd, s.registerAgentRPCs,
		} {
			register()
		}
		if err := db.Projects().SetDesktopPolicy(ctx, "A", &storage.DesktopPolicy{Enabled: true, Ports: []string{"vnc:5900"}}); err != nil {
			t.Fatal(err)
		}
		if err := db.Hosts().SetAgentSupport(ctx, "ag-web-a", &plugincompat.Advertisement{Features: []string{plugincompat.FeatureTCPConnect}}); err != nil {
			t.Fatal(err)
		}
		if err := db.AdminSettings().Upsert(ctx, settings.KeyDesktopsEnabled, "true", l.callers["global-admin"].UserID, time.Now()); err != nil {
			t.Fatal(err)
		}
		host := HostTarget{Host: l.hostA.ID, Project: "A"}
		publisher, signed := signedBuild(t, 0)
		publisher.trust(t, db)
		build := func(context.Context) (*PluginBuild, error) { return signed, nil }
		type act = func(*Caller) error
		acts := map[string]act{
			"exec": func(c *Caller) error {
				_, err := s.Exec.Do(ctx, c, &ExecRequest{HostTarget: host, Command: "true"})
				return err
			},
			"dispatch": func(c *Caller) error {
				_, err := s.Dispatch.Do(ctx, c, &DispatchRequest{Project: "A", Command: "true"})
				return err
			},
			"mkdir": func(c *Caller) error {
				_, err := s.FsMkdir.Do(ctx, c, &FsMkdirRequest{HostTarget: host, Path: "/x"})
				return err
			},
			"upload": func(c *Caller) error {
				_, err := s.FsUpload.Do(ctx, c, &HostFilesRequest{HostTarget: host})
				return err
			},
			"terminal": func(c *Caller) error {
				_, err := s.OpenTerminal.Do(ctx, c, &TerminalRequest{HostTarget: host})
				return err
			},
			"desktop": func(c *Caller) error {
				_, err := s.OpenDesktop.Do(ctx, c, &DesktopRequest{HostTarget: host, Protocol: "vnc", Port: "5900"})
				return err
			},
			"install": func(c *Caller) error {
				_, err := s.InstallPlugin.Do(ctx, c, &InstallPluginRequest{HostTarget: host, Resolve: build})
				return err
			},
			"enable": func(c *Caller) error {
				_, err := s.EnablePlugin.Do(ctx, c, &EnablePluginRequest{HostTarget: host, PluginID: "p"})
				return err
			},
			"uninstall": func(c *Caller) error {
				_, err := s.UninstallPlugin.Do(ctx, c, &UninstallPluginRequest{HostTarget: host, PluginID: "p"})
				return err
			},
			"upgrade": func(c *Caller) error {
				_, err := s.UpgradeAgent.Do(ctx, c, &UpgradeAgentRequest{HostTarget: host})
				return err
			},
			"proof": func(c *Caller) error {
				_, err := s.RotateControlProof.Do(ctx, c, &GetHostRequest{HostTarget: host})
				return err
			},
			"stop": func(c *Caller) error {
				_, err := s.StopAgent.Do(ctx, c, &HostDecisionRequest{HostTarget: host})
				return err
			},
			"every host": func(c *Caller) error {
				_, err := s.BulkPluginCall.Do(ctx, c, &BulkPluginCallRequest{BulkRequest: BulkRequest{Project: "A", Agents: []string{"ag-web-a"}}, PluginID: "p", Method: "m"})
				return err
			},
			"remove": func(c *Caller) error {
				_, err := s.RemoveHost.Do(ctx, c, &HostDecisionRequest{HostTarget: host})
				return err
			},
		}
		caller := l.signedIn(t, "late", user.RoleAdmin, "")
		refused := func(why string, want apierror.Code) {
			t.Helper()
			for name, do := range acts {
				if err := db.Users().UpdateRole(ctx, "late", user.RoleAdmin, nil); err != nil {
					t.Fatal(err)
				}
				if err := do(caller); KindOf(err) != want {
					t.Errorf("%s %s: %v", name, why, err)
				}
			}
			if n := asked.Load(); n != 0 {
				t.Errorf("%s: the agent was asked %d times", why, n)
			}
		}
		l.between = func() { _ = db.Users().UpdateRole(ctx, "late", user.RoleViewer, nil) }
		refused("without the right", apierror.CodeForbidden)
		l.between = nil
		if err := db.Users().UpdateRole(ctx, "late", user.RoleAdmin, nil); err != nil {
			t.Fatal(err)
		}
		if _ = acts["exec"](caller); asked.Load() != 1 {
			t.Errorf("with the right the agent was asked %d times", asked.Swap(0))
		}
		asked.Store(0)
		if _, err := db.AuthTokens().RevokeAllSessionsForUser(ctx, "late", "", "test", time.Now()); err != nil {
			t.Fatal(err)
		}
		refused("after the session", apierror.CodeUnauthenticated)
		if h, err := db.Hosts().GetByID(ctx, l.hostA.ID); err != nil || h.ArchivedAt != nil {
			t.Errorf("the host was removed: %v %v", h, err)
		}
	})
}
