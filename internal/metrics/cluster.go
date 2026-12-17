package metrics

import "github.com/prometheus/client_golang/prometheus"

// Multi-replica families (#425). Labels come from fixed sets; no
// family is labelled by agent. The replica id is on
// platypus_cluster_replica_info only (Prometheus' instance label
// already tells replicas apart on every other family).
var (
	clusterReplicaInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace, Subsystem: "cluster", Name: "replica_info",
		Help: "Always 1 on a server running in multi-replica mode; the replica label carries its replica id.",
	}, []string{"replica"})
	clusterLeader = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace, Subsystem: "cluster", Name: "leader",
		Help: "1 while this replica holds the leader lease and runs the singleton work (job runner, schedules, retention, cleanup), else 0.",
	})
	clusterLeaderChanges = prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "cluster", Name: "leader_changes_total",
		Help: "Times this replica gained or lost the leader lease.",
	})
	clusterForwards = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "cluster", Name: "forwarded_streams_total",
		Help: "Agent streams and HTTP requests forwarded between replicas, by direction (out: to the replica holding the agent, in: served for another replica), kind (agent_stream, http) and result (ok, not_here, error).",
	}, []string{"direction", "kind", "result"})
	clusterForwardOpen = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace, Subsystem: "cluster", Name: "forward_open_seconds",
		Help:    "Time to open a forwarded stream on the replica holding the agent, by kind.",
		Buckets: []float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5},
	}, []string{"kind"})
	clusterBusEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "cluster", Name: "bus_events_total",
		Help: "Cross-replica bus events by direction (out, in) and result (ok, error, dropped).",
	}, []string{"direction", "result"})
	clusterReplicasLive = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace, Subsystem: "cluster", Name: "replicas_live",
		Help: "Replicas with a recent heartbeat, as last seen by this replica.",
	})
)

func clusterCollectors() []prometheus.Collector {
	return []prometheus.Collector{
		clusterReplicaInfo, clusterLeader, clusterLeaderChanges, clusterForwards,
		clusterForwardOpen, clusterBusEvents, clusterReplicasLive,
	}
}

// ClusterReplica marks this process as replica id.
func ClusterReplica(id string) { clusterReplicaInfo.WithLabelValues(id).Set(1) }

// ClusterLeader records whether this replica holds the leader lease.
func ClusterLeader(leader bool) {
	v := 0.0
	if leader {
		v = 1
	}
	clusterLeader.Set(v)
	clusterLeaderChanges.Inc()
}

// ClusterForward counts one forwarded stream or request.
func ClusterForward(direction, kind, result string) {
	clusterForwards.WithLabelValues(direction, kind, result).Inc()
}

// ClusterForwardOpen records how long opening a forwarded stream took.
func ClusterForwardOpen(kind string, seconds float64) {
	clusterForwardOpen.WithLabelValues(kind).Observe(seconds)
}

// ClusterBusEvent counts one bus event.
func ClusterBusEvent(direction, result string) {
	clusterBusEvents.WithLabelValues(direction, result).Inc()
}

// ClusterReplicasLive records the number of live replicas.
func ClusterReplicasLive(n int) { clusterReplicasLive.Set(float64(n)) }
