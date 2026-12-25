package metrics

import "github.com/prometheus/client_golang/prometheus"

// Why a row of the activity log was lost.
const (
	ActivityQueueFull   = "queue_full"
	ActivityRefused     = "refused"
	ActivityServerEnded = "server_ended"
)

var (
	activityLost = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "activity", Name: "lost_total",
		Help: "Rows missing in the activity log, by reason: queue_full (the database was busy or away for too long), refused (the database does not take the row), server_ended.",
	}, []string{"reason"})
	activityLostChildren = preCreate(activityLost, []string{ActivityQueueFull, ActivityRefused, ActivityServerEnded})
)

// ActivityLost counts one row that is not in the activity log.
func ActivityLost(reason string) { pick(activityLostChildren, reason).Inc() }
