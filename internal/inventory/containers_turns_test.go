package inventory

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A Docker with more than there is time for hides neither what is in Podman nor
// that crictl is missing.
func TestCollectContainers_InTurn(t *testing.T) {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-turns"
	cursor := func(runtime, after int) string {
		return fmt.Sprintf(`{"runtime":%d,"phase":"Containers","after":"%d"}`, runtime, after)
	}
	docker := 0
	svc := fakePluginAgent(t, host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		var req struct{ Cursor string }
		_ = json.Unmarshal(pc.GetPayload(), &req)
		var at struct{ Runtime int }
		_ = json.Unmarshal([]byte(req.Cursor), &at)
		switch at.Runtime {
		case 0:
			docker++
			return pluginResp(item{"next_cursor": cursor(0, docker), "items": []item{
				{"item": "runtime", "runtime": "docker", "status": "ok"}, containerItem(fmt.Sprint(docker), nil),
			}})
		case 1: // and all of the last one
			return pluginResp(item{"done": true, "items": []item{
				{"item": "runtime", "runtime": "podman", "status": "ok"}, containerItem("p", item{"runtime": "podman"}),
				{"item": "runtime", "runtime": "cri", "status": "missing", "message": "no crictl"},
			}})
		}
		return &v2pb.PluginCallResponse{Error: "asked again"}
	})
	collect := func(pages int, budget time.Duration) ([]string, []string) {
		t.Helper()
		docker = 0
		limits := defaultContainersLimits
		limits.pages, limits.budget = pages, budget
		audit, err := collectContainers(t.Context(), svc, db, host, limits)
		if err != nil {
			t.Fatal(err)
		}
		var told []string
		for _, r := range audit.Runtimes {
			told = append(told, r.Runtime+" "+r.Status)
		}
		return told, audit.IncompleteReasons
	}
	told, missing := collect(4, time.Minute)
	if !slices.Equal(told, []string{"docker ok", "podman ok", "cri missing"}) || docker != 3 ||
		!slices.Equal(missing, []string{"stopped after 4 pages: the containers and images that come after docker container c3 are missing"}) {
		t.Errorf("%q after %d pages of Docker, %q", told, docker, missing)
	}
	told, missing = collect(1, time.Minute)
	if !slices.Equal(told, []string{"docker ok", "podman error", "cri error"}) || len(missing) != 3 {
		t.Errorf("without time: %q, %q", told, missing)
	}
}

// A runtime that takes all the time of a page hides nothing of the others, and
// what it had said before stays.
func TestCollectContainers_SlowRuntime(t *testing.T) {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-slow"
	slow := map[string]bool{}
	svc := fakePluginAgent(t, host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		var req struct{ Cursor string }
		_ = json.Unmarshal(pc.GetPayload(), &req)
		at := struct {
			Runtime int
			Phase   string
		}{Phase: "Containers"}
		_ = json.Unmarshal([]byte(req.Cursor), &at)
		name := containerRuntimes[at.Runtime]
		if slow[name+" "+at.Phase] {
			time.Sleep(time.Duration(pc.GetTimeoutMs()) * time.Millisecond)
			return &v2pb.PluginCallResponse{Error: "context deadline exceeded"}
		}
		if at.Phase == "Containers" {
			return pluginResp(item{"next_cursor": fmt.Sprintf(`{"runtime":%d,"phase":"Images","after":""}`, at.Runtime), "items": []item{
				{"item": "runtime", "runtime": name, "status": "ok"}, containerItem(name, item{"runtime": name}),
			}})
		}
		next := fmt.Sprintf(`{"runtime":%d,"phase":"Containers","after":""}`, at.Runtime+1)
		return pluginResp(item{"done": at.Runtime == 2, "next_cursor": next, "items": []item{}})
	})
	limits := defaultContainersLimits
	limits.pageMS = 200
	for _, tc := range []struct {
		slow              []string
		told              []string
		containers, holes int
	}{
		{[]string{"docker Containers"}, []string{"docker error", "podman ok", "cri ok"}, 2, 1},
		{[]string{"docker Images", "podman Containers"}, []string{"docker ok", "podman error", "cri ok"}, 2, 2},
		{nil, []string{"docker ok", "podman ok", "cri ok"}, 3, 0},
	} {
		clear(slow)
		for _, s := range tc.slow {
			slow[s] = true
		}
		audit, err := collectContainers(t.Context(), svc, db, host, limits)
		if err != nil {
			t.Fatalf("%v: %v", tc.slow, err)
		}
		var told []string
		for _, r := range audit.Runtimes {
			told = append(told, r.Runtime+" "+r.Status)
		}
		if !slices.Equal(told, tc.told) || audit.ContainersTotal != tc.containers || len(audit.IncompleteReasons) != tc.holes {
			t.Errorf("%v: %q, %d containers, %q", tc.slow, told, audit.ContainersTotal, audit.IncompleteReasons)
		}
	}
	for _, name := range containerRuntimes {
		slow[name+" Containers"] = true
	}
	if _, err := collectContainers(t.Context(), svc, db, host, limits); err == nil {
		t.Error("nothing answered, and the last list was replaced")
	}
}
