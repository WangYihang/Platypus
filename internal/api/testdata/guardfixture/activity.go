package guardfixture

import "github.com/WangYihang/Platypus/internal/activity"

// Activity writes the activity log directly.
func Activity() {
	activity.Record(activity.Input{Action: "x"})
}
