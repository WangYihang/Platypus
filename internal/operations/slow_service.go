package operations

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The plugin gives systemctl 10 seconds. systemd goes on with a service that
// takes longer, so the server looks at the unit until systemd is done.

const (
	serviceLookEvery = 5 * time.Second
	serviceLooks     = 12

	// bulkCodeStillWorking: the host was still at it when the server last looked.
	bulkCodeStillWorking = "still_working"
)

var errStillWorking = errors.New("the service manager is still at it")

// awaitServices puts the end into the replies of units whose action a took
// longer than the plugin waits.
func (s *Service) awaitServices(ctx context.Context, c *Call, req *BulkPluginCallRequest, a serviceAction, replies []BulkReply) {
	if _, tells := systemPluginRules[req.PluginID]["show_unit"]; !tells || !slices.Contains([]string{"start", "stop", "restart"}, a.Action) {
		return
	}
	var wg sync.WaitGroup
	for i := range replies {
		if r := &replies[i]; ranOutOfTime(r) {
			wg.Go(func() { s.awaitService(ctx, c, req.PluginID, a, r) })
		}
	}
	wg.Wait()
}

func ranOutOfTime(r *BulkReply) bool {
	answer := r.Resp.GetPluginCall()
	return r.Resp != nil && strings.Contains(r.Err+answer.GetError()+string(answer.GetPayload()), "timed out after")
}

func (s *Service) awaitService(ctx context.Context, c *Call, plugin string, a serviceAction, r *BulkReply) {
	said := map[string]any{"ok": false, "still_working": true, "error": errStillWorking.Error()}
	for range serviceLooks {
		select {
		case <-ctx.Done():
		case <-time.After(s.serviceLook):
		}
		if ended, why := s.unitEnded(ctx, c, plugin, a, r.AgentID); ended {
			said = map[string]any{"ok": why == "", "error": why}
			break
		}
		if ctx.Err() != nil {
			break
		}
	}
	raw, _ := json.Marshal(said)
	r.Err = ""
	r.Resp = &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Payload: raw}}}
}

// unitEnded is whether systemd has done a, and why that failed. An answer that
// does not come says nothing.
func (s *Service) unitEnded(ctx context.Context, c *Call, plugin string, a serviceAction, agent string) (ended bool, why string) {
	name, _ := json.Marshal(map[string]string{"name": a.Name})
	res, err := s.fanOut(ctx, c, &BulkRequest{Agents: []string{agent}}, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{PluginId: plugin, Method: "show_unit", Payload: name}},
	})
	var unit struct{ Properties map[string]string }
	if err != nil || len(res.Replies) == 0 || json.Unmarshal(res.Replies[0].Resp.GetPluginCall().GetPayload(), &unit) != nil {
		return false, ""
	}
	state, result := unit.Properties["ActiveState"], unit.Properties["Result"]
	job := cmp.Or(unit.Properties["Job"], "0") // of systemd, that waits or runs
	if job != "0" || slices.Contains([]string{"", "activating", "deactivating"}, state) {
		return false, ""
	}
	if a.reached(state, result) {
		return true, ""
	}
	return true, fmt.Sprintf("%s is %s: %s", a.Name, state, cmp.Or(result, "no reason given"))
}

// reached is whether a unit in state is as a wanted it.
func (a serviceAction) reached(state, result string) bool {
	switch state {
	case "inactive":
		// What runs once and ends well is done, too.
		return a.Action == "stop" || result == "success"
	case "failed":
		return a.Action == "stop"
	}
	return a.Action != "stop"
}
