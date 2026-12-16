package agentmetrics

import (
	"context"
	"errors"
	"testing"

	dto "github.com/prometheus/client_model/go"

	pluginrt "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/link"
)

func family(t *testing.T, m *Metrics, name string) *dto.MetricFamily {
	t.Helper()
	mfs, err := m.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() == name {
			return mf
		}
	}
	return nil
}

func labelsOf(mf *dto.MetricFamily, label string) map[string]float64 {
	out := map[string]float64{}
	for _, m := range mf.GetMetric() {
		for _, lp := range m.GetLabel() {
			if lp.GetName() == label {
				out[lp.GetValue()] = m.GetGauge().GetValue() + m.GetCounter().GetValue()
			}
		}
	}
	return out
}

func TestFamiliesAndLinkState(t *testing.T) {
	m := New("9.9.9")
	for _, name := range []string{"platypus_agent_build_info", "platypus_agent_link_state", "platypus_agent_link_attempts_total", "go_goroutines", "process_cpu_seconds_total"} {
		if family(t, m, name) == nil {
			t.Errorf("family %s missing", name)
		}
	}
	m.SetLinkState(link.StateConnected)
	states := labelsOf(family(t, m, "platypus_agent_link_state"), "state")
	if states["connected"] != 1 || states["disconnected"] != 0 || states["connecting"] != 0 {
		t.Errorf("link states = %v; want only connected=1", states)
	}
}

func TestPluginCallsBounded(t *testing.T) {
	m := New("v")
	var forwarded int
	audit := m.Auditor(func(pluginrt.AuditRecord) { forwarded++ })
	audit(pluginrt.AuditRecord{PluginID: "com.platypus.sys-files", Method: "list_dir", ElapsedMS: 3})
	audit(pluginrt.AuditRecord{PluginID: "com.platypus.sys-files", Method: "list_dir", Error: "call: boom"})
	audit(pluginrt.AuditRecord{PluginID: "attacker-id-1", Method: "x", Error: "plugin_not_installed: attacker-id-1"})
	audit(pluginrt.AuditRecord{PluginID: "com.platypus.sys-files", Method: "made-up", Error: "method_not_declared: made-up"})
	if forwarded != 4 {
		t.Errorf("next auditor saw %d records; want 4", forwarded)
	}
	plugins := labelsOf(family(t, m, "platypus_agent_plugin_calls_total"), "plugin")
	if _, leaked := plugins["attacker-id-1"]; leaked {
		t.Errorf("uninstalled plugin id became a label: %v", plugins)
	}
	methods := labelsOf(family(t, m, "platypus_agent_plugin_calls_total"), "method")
	if _, leaked := methods["made-up"]; leaked {
		t.Errorf("undeclared method became a label: %v", methods)
	}
	results := labelsOf(family(t, m, "platypus_agent_plugin_calls_total"), "result")
	if _, ok := results["error"]; !ok {
		t.Errorf("results = %v; want an error series", results)
	}
}

// A failed Dial walks connecting -> disconnected and counts an attempt.
func TestLinkObserverOnDialFailure(t *testing.T) {
	m := New("v")
	link.SetClientObserver(m.LinkObserver())
	t.Cleanup(func() { link.SetClientObserver(link.ClientObserver{}) })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := link.Dial(ctx, link.DialOptions{URL: "wss://127.0.0.1:1/api/v1/agent/link"}); err == nil {
		t.Fatal("Dial succeeded")
	}
	states := labelsOf(family(t, m, "platypus_agent_link_state"), "state")
	if states["disconnected"] != 1 {
		t.Errorf("link states = %v; want disconnected", states)
	}
	attempts := labelsOf(family(t, m, "platypus_agent_link_attempts_total"), "result")
	if attempts["error"] != 1 {
		t.Errorf("attempts = %v; want error=1", attempts)
	}
}

func TestAttemptResult(t *testing.T) {
	cases := map[error]string{
		nil:                      link.AttemptOK,
		link.ErrPendingApproval:  link.AttemptPending,
		link.ErrApprovalRejected: link.AttemptRejected,
		link.ErrLinkDenied:       link.AttemptDenied,
		errors.New("x"):          link.AttemptError,
	}
	for err, want := range cases {
		if got := link.AttemptResult(err); got != want {
			t.Errorf("AttemptResult(%v) = %s; want %s", err, got, want)
		}
	}
}

func TestServeOff(t *testing.T) {
	if err := New("v").Serve(context.Background(), ""); err != nil {
		t.Errorf("Serve(\"\") = %v; want nil (off)", err)
	}
}

func TestPluginPoolFamilies(t *testing.T) {
	m := New("v")
	buckets := make([]uint64, len(pluginrt.PoolWaitBuckets))
	for i := range buckets {
		buckets[i] = 3
	}
	m.ObservePluginPools(func() []pluginrt.PoolStats {
		return []pluginrt.PoolStats{{
			PluginID: "com.platypus.sys-files-read", Max: 4, Instances: 2, InUse: 1,
			WaitBuckets: buckets, WaitCount: 3, WaitSum: 0.002,
		}}
	})
	for name, want := range map[string]float64{
		"platypus_agent_plugin_pool_max_instances": 4,
		"platypus_agent_plugin_pool_instances":     2,
		"platypus_agent_plugin_pool_in_use":        1,
	} {
		got := labelsOf(family(t, m, name), "plugin")
		if got["com.platypus.sys-files-read"] != want {
			t.Errorf("%s = %v; want %v", name, got, want)
		}
	}
	wait := family(t, m, "platypus_agent_plugin_pool_wait_seconds")
	if wait == nil || wait.GetMetric()[0].GetHistogram().GetSampleCount() != 3 {
		t.Errorf("pool wait histogram = %v; want 3 samples", wait)
	}
}
