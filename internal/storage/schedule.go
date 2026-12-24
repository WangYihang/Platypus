package storage

import "encoding/json"

// How often something runs by itself.
const (
	EveryDay  = "day"
	EveryWeek = "week"
)

// Schedule says when something runs by itself; empty: never. internal/schedule
// checks it and says when it is due.
type Schedule struct {
	Every string `json:"every,omitempty" enums:"day,week"`
	// Weekday is for every week.
	Weekday string `json:"weekday,omitempty" enums:"monday,tuesday,wednesday,thursday,friday,saturday,sunday"`
	// At is a time of the day, such as 03:00, in TimeZone.
	At string `json:"at,omitempty"`
	// TimeZone is a name of the IANA database, such as Europe/Berlin.
	TimeZone string `json:"time_zone,omitempty"`
}

// column is the schedule as it is stored.
func (s Schedule) column() (string, error) {
	if s == (Schedule{}) {
		return "", nil
	}
	raw, err := json.Marshal(s)
	return string(raw), err
}
