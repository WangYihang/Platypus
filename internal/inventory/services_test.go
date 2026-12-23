package inventory

import (
	"encoding/json"
	"testing"
)

// The first six states are of systemd 255 in a virtual machine, the last is
// made up.
func TestServiceLastGoodRun(t *testing.T) {
	for name, tc := range map[string]struct {
		state string
		want  int64
	}{
		"ended well":         {`{"active":"inactive","sub":"dead","result":"success","restarts":0,"exit_code":0,"exited_at_unix":1798008617}`, 1798008617},
		"stays active":       {`{"active":"active","sub":"exited","result":"success","restarts":0,"exit_code":0,"exited_at_unix":1798008588}`, 1798008588},
		"failed":             {`{"active":"failed","sub":"failed","result":"exit-code","restarts":0,"exit_code":1,"exited_at_unix":1798008617}`, 0},
		"after reset-failed": {`{"active":"inactive","sub":"dead","result":"success","restarts":0,"exit_code":1,"exited_at_unix":1798008617}`, 0},
		"killed":             {`{"active":"failed","sub":"failed","result":"signal","restarts":0,"signal":11,"exited_at_unix":1798008615}`, 0},
		"not run":            {`{"active":"inactive","sub":"dead","result":"success","restarts":0}`, 0},
		"runs":               {`{"active":"activating","sub":"start","result":"success","restarts":0}`, 0},
		"ExecStopPost runs":  {`{"active":"deactivating","sub":"stop-post","result":"success","exit_code":0,"exited_at_unix":1798008617}`, 0},
	} {
		var s ServiceState
		if err := json.Unmarshal([]byte(tc.state), &s); err != nil {
			t.Fatal(err)
		}
		if got := s.LastGoodRun(); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}
