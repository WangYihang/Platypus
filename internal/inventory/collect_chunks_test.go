package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A process larger than a page arrives in chunks that the server joins
// (#521). These tests drive collectEnvProcesses with scripted pages.

type envReq struct {
	AfterPID     int              `json:"after_pid"`
	Continuation *envContinuation `json:"continuation"`
}

// scriptedEnv serves collect_env with page(req, call) and records the
// requests; the file listing is empty.
type scriptedEnv struct {
	mu   sync.Mutex
	reqs []envReq
	page func(req envReq, call int) map[string]any
}

func (s *scriptedEnv) handle(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	if pc.GetMethod() == envFilesMethod {
		return pluginResp(map[string]any{"files": []any{}, "done": true})
	}
	var req envReq
	_ = json.Unmarshal(pc.GetPayload(), &req)
	s.mu.Lock()
	s.reqs = append(s.reqs, req)
	call := len(s.reqs) - 1
	s.mu.Unlock()
	return pluginResp(s.page(req, call))
}

func collectScripted(t *testing.T, page func(req envReq, call int) map[string]any) (*Snapshot, []envReq) {
	t.Helper()
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-chunks"
	s := &scriptedEnv{page: page}
	svc := fakePluginAgent(t, host.AgentID, s.handle)
	snap, err := CollectEnvironment(context.Background(), svc, db, host)
	if err != nil {
		t.Fatal(err)
	}
	return snap, s.reqs
}

func cont(pid int, field string, index, offset int) map[string]any {
	return map[string]any{"pid": pid, "start_ticks": 4242, "digest": "00ff", "field": field, "index": index, "offset": offset}
}

func proc(pid int, extra map[string]any) map[string]any {
	p := map[string]any{"pid": pid, "name": fmt.Sprint("p", pid)}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

// threePages splits pid 2 over three pages: inside its second argument,
// then inside the value of B. second replaces the middle page.
func threePages(second map[string]any) func(envReq, int) map[string]any {
	return func(_ envReq, call int) map[string]any {
		switch call {
		case 0:
			return map[string]any{
				"processes": []any{
					proc(1, map[string]any{"cmdline": []string{"init"}}),
					proc(2, map[string]any{"cmdline": []string{"java", "AAAA"}, "executable": "/usr/bin/java"}),
				},
				"next_after_pid": 2, "continuation": cont(2, contFieldCmdline, 1, 4),
			}
		case 1:
			if second != nil {
				return second
			}
			return map[string]any{
				"processes": []any{proc(2, map[string]any{
					"continued": true, "cmdline": []string{"BBBB", "x"},
					"environment": map[string]string{"A": "1", "B": "22"},
				})},
				"next_after_pid": 2, "continuation": cont(2, contFieldEnvironment, 1, 2),
			}
		default:
			return map[string]any{
				"processes": []any{
					proc(2, map[string]any{"continued": true, "environment": map[string]string{"B": "33", "C": "3"}}),
					proc(3, map[string]any{"cmdline": []string{"sshd"}}),
				},
				"next_after_pid": 3, "done": true,
			}
		}
	}
}

func pids(snap *Snapshot) []int {
	out := make([]int, 0, len(snap.Processes))
	for _, p := range snap.Processes {
		out = append(out, p.PID)
	}
	return out
}

func TestCollectEnvironment_JoinsChunks(t *testing.T) {
	snap, reqs := collectScripted(t, threePages(nil))
	if !slices.Equal(pids(snap), []int{1, 2, 3}) || snap.Truncated || len(snap.Errors) != 0 {
		t.Fatalf("pids %v truncated %v errors %q", pids(snap), snap.Truncated, snap.Errors)
	}
	p := snap.Processes[1]
	if !slices.Equal(p.Cmdline, []string{"java", "AAAABBBB", "x"}) || p.Executable != "/usr/bin/java" {
		t.Fatalf("cmdline %q executable %q", p.Cmdline, p.Executable)
	}
	if p.Environment["A"] != "1" || p.Environment["B"] != "2233" || p.Environment["C"] != "3" || len(p.Environment) != 3 {
		t.Fatalf("environment %v", p.Environment)
	}
	if p.CmdlineTruncated || p.EnvironmentTruncated || p.Continued {
		t.Fatalf("flags %+v", p)
	}
	// The continuation went back as the plugin sent it.
	want := envContinuation{PID: 2, StartTicks: 4242, Digest: "00ff", Field: contFieldEnvironment, Index: 1, Offset: 2}
	if len(reqs) != 3 || reqs[0].Continuation != nil || reqs[2].Continuation == nil || *reqs[2].Continuation != want {
		t.Fatalf("requests %+v", reqs)
	}
	data, _ := json.Marshal(p)
	if strings.Contains(string(data), "continued") {
		t.Fatalf("wire-only flag stored: %s", data)
	}
}

// TestCollectEnvironment_BrokenSequenceKeepsWhatArrived: the plugin
// did not continue pid 2 (it exited): the part collected is kept,
// marked incomplete, with one note, and pid 3 is still collected.
func TestCollectEnvironment_BrokenSequenceKeepsWhatArrived(t *testing.T) {
	exited := "pid 2: exited or its pid was reused between pages; kept what earlier pages collected"
	for _, tc := range []struct {
		name  string
		notes []string
		want  string
	}{
		{"plugin note", []string{exited}, exited},
		{"server note", nil, "pid 2: collected in part only, the agent did not send the rest of it; kept what arrived"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, reqs := collectScripted(t, threePages(map[string]any{
				"processes":      []any{proc(3, map[string]any{"cmdline": []string{"sshd"}})},
				"next_after_pid": 3, "done": true, "truncated": tc.notes != nil, "errors": tc.notes,
			}))
			if !slices.Equal(pids(snap), []int{1, 2, 3}) || !snap.Truncated {
				t.Fatalf("pids %v truncated %v", pids(snap), snap.Truncated)
			}
			p := snap.Processes[1]
			if !p.CmdlineTruncated || !p.EnvironmentTruncated || !slices.Equal(p.Cmdline, []string{"java", "AAAA"}) {
				t.Fatalf("pid 2 = %+v", p)
			}
			if !slices.Equal(snap.Errors, []string{tc.want}) {
				t.Fatalf("errors %q", snap.Errors)
			}
			if len(reqs) != 2 {
				t.Fatalf("%d requests", len(reqs))
			}
		})
	}
}

// TestCollectEnvironment_DoesNotStitchAnotherProcess: a chunk for
// another pid is not joined on, and a continuation for the same pid
// with another start time (a reused pid) or digest is refused.
func TestCollectEnvironment_DoesNotStitchAnotherProcess(t *testing.T) {
	reused := cont(2, contFieldCmdline, 1, 8)
	reused["start_ticks"] = 9999
	for _, tc := range []struct {
		name   string
		second map[string]any
		note   string
	}{
		{"chunk for another pid", map[string]any{
			"processes":      []any{proc(7, map[string]any{"continued": true, "cmdline": []string{"ZZZ"}})},
			"next_after_pid": 7, "done": true,
		}, "pid 7: a continued chunk arrived with no process to continue; ignored"},
		{"reused pid", map[string]any{
			"processes":      []any{proc(2, map[string]any{"continued": true, "cmdline": []string{"BBBB"}})},
			"next_after_pid": 2, "continuation": reused,
		}, "pid 2: collected in part only, the agent's page cursor was refused (it does not move forward); kept what arrived"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, _ := collectScripted(t, func(req envReq, call int) map[string]any {
				if call == 2 {
					if req.Continuation != nil {
						t.Errorf("a refused continuation was sent back: %+v", req.Continuation)
					}
					return map[string]any{"processes": []any{}, "next_after_pid": 3, "done": true}
				}
				return threePages(tc.second)(req, call)
			})
			p := snap.Processes[1]
			if !p.CmdlineTruncated || !snap.Truncated || !slices.Contains(snap.Errors, tc.note) {
				t.Fatalf("pid 2 %+v; errors %q", p, snap.Errors)
			}
			if slices.ContainsFunc(p.Cmdline, func(a string) bool { return strings.Contains(a, "ZZZ") }) {
				t.Fatalf("stitched another process: %q", p.Cmdline)
			}
		})
	}
}

// TestCollectEnvironment_RefusesMalformedContinuation: a continuation
// that does not name the page's last process, has an unknown field, is
// on a done page or does not move forward is refused; the process is
// kept as received and marked incomplete, and collection goes on.
func TestCollectEnvironment_RefusesMalformedContinuation(t *testing.T) {
	for _, tc := range []struct {
		name string
		page map[string]any
		why  string
	}{
		{"not the last process", map[string]any{"next_after_pid": 2, "continuation": cont(1, contFieldCmdline, 0, 1)},
			"it names pid 1, not the page's last process"},
		{"unknown field", map[string]any{"next_after_pid": 2, "continuation": cont(2, "argv", 0, 1)},
			`unknown field "argv"`},
		{"negative", map[string]any{"next_after_pid": 2, "continuation": cont(2, contFieldCmdline, -1, 0)},
			"negative position"},
		{"done", map[string]any{"next_after_pid": 2, "done": true, "continuation": cont(2, contFieldCmdline, 0, 1)},
			"the page says the listing is done"},
		{"not moving", map[string]any{"next_after_pid": 2, "continuation": cont(2, contFieldCmdline, 1, 4)},
			"it does not move forward"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, reqs := collectScripted(t, func(req envReq, call int) map[string]any {
				switch call {
				case 0:
					return threePages(nil)(req, 0)
				case 1:
					pg := map[string]any{"processes": []any{proc(2, map[string]any{"continued": true, "cmdline": []string{"BB"}})}}
					for k, v := range tc.page {
						pg[k] = v
					}
					return pg
				default:
					if req.Continuation != nil || req.AfterPID != 2 {
						t.Errorf("request after a refused continuation: %+v", req)
					}
					return map[string]any{"processes": []any{proc(3, nil)}, "next_after_pid": 3, "done": true}
				}
			})
			want := "pid 2: collected in part only, the agent's page cursor was refused (" + tc.why + "); kept what arrived"
			if !slices.Equal(snap.Errors, []string{want}) {
				t.Fatalf("errors %q; want %q", snap.Errors, want)
			}
			p := snap.Processes[1]
			if !p.CmdlineTruncated || !slices.Equal(p.Cmdline, []string{"java", "AAAABB"}) || !snap.Truncated {
				t.Fatalf("pid 2 %+v", p)
			}
			if tc.name != "done" && (!slices.Equal(pids(snap), []int{1, 2, 3}) || len(reqs) != 3) {
				t.Fatalf("pids %v after %d requests", pids(snap), len(reqs))
			}
		})
	}
}

// endlessChunks continues pid 1 forever with chunks of size bytes.
func endlessChunks(size int) func(envReq, int) map[string]any {
	chunk := strings.Repeat("c", size)
	return func(_ envReq, call int) map[string]any {
		p := proc(1, map[string]any{"cmdline": []string{chunk}})
		if call > 0 {
			p = proc(1, map[string]any{"continued": true, "cmdline": []string{chunk}})
		}
		return map[string]any{
			"processes": []any{p}, "next_after_pid": 1,
			"continuation": cont(1, contFieldCmdline, 0, (call+1)*size),
		}
	}
}

// TestCollectEnvironment_ChunkCaps: a process that never ends stops at
// the page cap, or at the snapshot cap when its chunks are large, kept
// as received and noted.
func TestCollectEnvironment_ChunkCaps(t *testing.T) {
	snap, reqs := collectScripted(t, endlessChunks(10))
	if len(reqs) != envMaxPages || len(snap.Processes) != 1 || len(snap.Processes[0].Cmdline[0]) != 10*envMaxPages {
		t.Fatalf("%d requests, %d processes", len(reqs), len(snap.Processes))
	}
	note := fmt.Sprintf("pid 1: collected in part only, the %d-page limit was reached; kept what arrived", envMaxPages)
	if !snap.Truncated || !snap.Processes[0].CmdlineTruncated || !slices.Equal(snap.Errors, []string{note}) {
		t.Fatalf("truncated %v errors %q", snap.Truncated, snap.Errors)
	}

	snap, reqs = collectScripted(t, endlessChunks(envPageMaxBytes-200))
	if n := len(snap.Processes[0].Cmdline[0]); n < envMaxPayloadByte-envPageMaxBytes || n > envMaxPayloadByte+envPageMaxBytes {
		t.Fatalf("kept %d bytes after %d requests", n, len(reqs))
	}
	note = "pid 1: collected in part only, the 16 MiB snapshot cap was reached; kept what arrived"
	if !snap.Processes[0].CmdlineTruncated || !slices.Equal(snap.Errors, []string{note}) {
		t.Fatalf("errors %q", snap.Errors)
	}
}
