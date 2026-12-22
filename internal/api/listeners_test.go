package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestREST_Listeners(t *testing.T) {
	_, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(context.Background(), proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(context.Background(), `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-a", host.ID); err != nil {
		t.Fatal(err)
	}
	agent := func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return &v2pb.PluginCallResponse{Payload: []byte(`{"totalCount":2,"listeners":[
			{"proto":"tcp","localAddr":"0.0.0.0","localPort":22},
			{"proto":"tcp","localAddr":"127.0.0.1","localPort":631}]}`)}
	}
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-a", agent)))
	get := func(who *user.User, query string, want int, out any) {
		t.Helper()
		w := probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/listeners"+query, mintSessionForTest(t, db, who), nil)
		if w.Code != want {
			t.Fatalf("%q: %d %s; want %d", query, w.Code, w.Body, want)
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}

	var got operations.HostListeners
	if get(admin, "?port=22", 200, &got); got.Total != 1 || got.Listeners[0].Port != 22 || got.OwnersSupported {
		t.Errorf("port 22: %+v", got)
	}
	var refused struct{ Code apierror.Code }
	for _, query := range []string{"?port=0", "?port=65536", "?port=-1", "?port=ssh", "?exposure=lan"} {
		if get(admin, query, 400, &refused); refused.Code != apierror.CodeInvalidArgument {
			t.Errorf("%s: code %q", query, refused.Code)
		}
	}
	if get(viewer, "", 403, &refused); refused.Code != apierror.CodeForbidden {
		t.Errorf("viewer: code %q", refused.Code)
	}
}
