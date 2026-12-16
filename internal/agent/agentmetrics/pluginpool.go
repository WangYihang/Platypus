package agentmetrics

import (
	"github.com/prometheus/client_golang/prometheus"

	pluginrt "github.com/WangYihang/Platypus/internal/agent/plugin"
)

// ObservePluginPools exports each loaded plugin's wasm instance pool
// (#429): its cap, live and busy instances, and how long calls and
// streams waited for an instance. Plugin labels are ids of plugins
// loaded on this agent.
func (m *Metrics) ObservePluginPools(stats func() []pluginrt.PoolStats) {
	m.Registry.MustRegister(&pluginPoolCollector{stats: stats})
}

var (
	poolMaxDesc = prometheus.NewDesc(namespace+"_plugin_pool_max_instances",
		"Instance cap of each plugin's wasm instance pool (manifest max_instances or the default, lowered to the memory budget).", []string{"plugin"}, nil)
	poolSizeDesc = prometheus.NewDesc(namespace+"_plugin_pool_instances",
		"Live wasm instances per plugin, idle or in use.", []string{"plugin"}, nil)
	poolInUseDesc = prometheus.NewDesc(namespace+"_plugin_pool_in_use",
		"Wasm instances per plugin serving a call or stream now.", []string{"plugin"}, nil)
	poolWaitDesc = prometheus.NewDesc(namespace+"_plugin_pool_wait_seconds",
		"Time plugin calls and streams waited for a free wasm instance.", []string{"plugin"}, nil)
)

type pluginPoolCollector struct {
	stats func() []pluginrt.PoolStats
}

func (c *pluginPoolCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{poolMaxDesc, poolSizeDesc, poolInUseDesc, poolWaitDesc} {
		ch <- d
	}
}

func (c *pluginPoolCollector) Collect(ch chan<- prometheus.Metric) {
	for _, s := range c.stats() {
		ch <- prometheus.MustNewConstMetric(poolMaxDesc, prometheus.GaugeValue, float64(s.Max), s.PluginID)
		ch <- prometheus.MustNewConstMetric(poolSizeDesc, prometheus.GaugeValue, float64(s.Instances), s.PluginID)
		ch <- prometheus.MustNewConstMetric(poolInUseDesc, prometheus.GaugeValue, float64(s.InUse), s.PluginID)
		buckets := make(map[float64]uint64, len(pluginrt.PoolWaitBuckets))
		for i, le := range pluginrt.PoolWaitBuckets {
			buckets[le] = s.WaitBuckets[i]
		}
		ch <- prometheus.MustNewConstHistogram(poolWaitDesc, s.WaitCount, s.WaitSum, buckets, s.PluginID)
	}
}
