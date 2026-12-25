package api

import (
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The agent is connected to a. A secret that is chosen, revoked and created
// anew on b reaches its plugin all the same.
func TestPluginSettingsAcrossReplicas(t *testing.T) {
	t.Setenv(cryptobox.EnvVar, strings.Repeat("ab", 32))
	_ = objstoretest.S3(t)
	c := &itCluster{t: t, pgURL: pgtest.NewDatabase(t, ""), secret: []byte("integration-test-replica-secret-0123456789")}
	a, b := c.start("a"), c.start("b")

	const agentID, pluginID = "agent-on-a", "com.example.mailer"
	admin := seedUserForAPITest(t, a.db, "cluster-admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, a.db, "cluster", admin)
	host, err := a.db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m", Fingerprint: "fp", Hostname: "host", OS: "linux", SeenAt: time.Now().UTC(), AgentID: agentID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.db.Hosts().SetAgentSupport(t.Context(), agentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeaturePluginSettings}}); err != nil {
		t.Fatal(err)
	}

	var has atomic.Value // the settings of the plugin
	has.Store("")
	settingsAgent(t, a.links, agentID, &v2pb.PluginInfo{
		Id: pluginID, Version: "1.0.0", Enabled: true, ConfigSchemaJson: []byte(`{"type":"object"}`), ConfigSecretFields: []string{"/password"},
	}, &has)
	itEventually(t, 5*time.Second, "b sees the agent held by a", func() bool {
		_, ok := b.links.Get(agentID)
		return ok
	})
	if _, _, local := b.links.GetLocal(agentID); local {
		t.Fatal("the agent is connected to b itself")
	}

	ops := operations.New(operations.Deps{DB: b.db, Links: b.links})
	caller := &operations.Caller{Origin: operations.OriginREST}
	caller.UserID, caller.Username, caller.Role = admin.ID, admin.Username, user.RoleAdmin
	create := func(value string) string {
		out, err := ops.CreateSecret.Do(t.Context(), caller, &operations.CreateSecretRequest{Project: proj.ID, Name: "mail", Value: value})
		if err != nil {
			t.Fatal(err)
		}
		return out.Secret.SecretID
	}
	gets := func(what, want string) {
		t.Helper()
		itEventually(t, 5*time.Second, what, func() bool { return has.Load() == want })
	}

	id, target := create("value-one"), operations.HostTarget{Project: proj.ID, AgentID: agentID}
	shown, err := ops.GetPluginSettings.Do(t.Context(), caller, &operations.PluginSettingsRequest{HostTarget: target, PluginID: pluginID})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := ops.SavePluginSettings.Do(t.Context(), caller, &operations.SavePluginSettingsRequest{
		HostTarget: target, PluginID: pluginID, Digest: shown.Digest, Settings: map[string]any{"password": map[string]any{"$secret": id}},
	})
	if err != nil || saved.NotSent != "" {
		t.Fatalf("save on b: %+v, %v", saved, err)
	}
	gets("the chosen secret", `{"password":"value-one"}`)

	if _, err := ops.RevokeSecret.Do(t.Context(), caller, &operations.RevokeSecretRequest{Project: proj.ID, SecretID: id}); err != nil {
		t.Fatal(err)
	}
	gets("no settings after the revocation", "")
	create("value-two")
	gets("the secret created anew", `{"password":"value-two"}`)

	rows, err := a.db.HostPluginSettings().OfHost(t.Context(), host.ID)
	if err != nil || len(rows) != 1 || slices.ContainsFunc(rows, func(r *storage.HostPluginSettings) bool { return strings.Contains(string(r.Settings), "value-") }) {
		t.Errorf("the saved settings: %+v, %v", rows, err)
	}
}

// settingsAgent registers an agent with one plugin, whose settings it keeps in has.
func settingsAgent(t *testing.T, links *core.AgentLinkService, agentID string, info *v2pb.PluginInfo, has *atomic.Value) {
	t.Helper()
	srv, agent := itLink(t)
	go func() {
		for {
			hdr, st, err := agent.Accept()
			if err != nil {
				return
			}
			go func(st io.ReadWriteCloser) {
				defer func() { _ = st.Close() }()
				var req v2pb.PluginMgmtRequest
				if hdr.GetType() != v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT || proto.Unmarshal(hdr.GetMetadata(), &req) != nil {
					return
				}
				answer := &v2pb.PluginMgmtResponse{}
				switch {
				case req.GetList() != nil:
					answer.Result = &v2pb.PluginMgmtResponse_List{List: &v2pb.PluginListResponse{Plugins: []*v2pb.PluginInfo{info}}}
				case req.GetConfigure() != nil:
					has.Store(string(req.GetConfigure().GetConfigJson()))
					answer.Result = &v2pb.PluginMgmtResponse_Configure{Configure: &v2pb.PluginConfigureResponse{}}
				default:
					return
				}
				_ = link.WriteFrame(st, answer)
			}(st)
		}
	}()
	links.Register(agentID, srv)
}
