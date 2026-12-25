// Package schedule says when something that runs by itself, every day or on
// a day of the week, is due.
package schedule

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the server's host may have no time zones

	"github.com/WangYihang/Platypus/internal/storage"
)

const timeOfDay = "15:04"

var weekdays = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

// Normalize checks s and fills in its defaults. Without Every the
// thing runs only by hand, and the rest has to be empty too.
func Normalize(s storage.Schedule) (storage.Schedule, error) {
	switch s.Every {
	case "":
		if s != (storage.Schedule{}) {
			return s, errors.New("schedule: every is required: day or week")
		}
		return s, nil
	case storage.EveryDay:
		if s.Weekday != "" {
			return s, errors.New("schedule: weekday is only for every week")
		}
	case storage.EveryWeek:
		if !slices.Contains(weekdays, s.Weekday) {
			return s, fmt.Errorf("schedule: weekday has to be one of %s", strings.Join(weekdays, ", "))
		}
	default:
		return s, errors.New("schedule: every has to be day or week")
	}
	at, err := time.Parse(timeOfDay, s.At)
	if err != nil {
		return s, errors.New("schedule: at has to be a time such as 03:00")
	}
	s.At = at.Format(timeOfDay)
	if s.TimeZone == "" {
		s.TimeZone = "UTC"
	}
	if err := CheckZone(s.TimeZone); err != nil {
		return s, fmt.Errorf("schedule: %w", err)
	}
	return s, nil
}

// CheckZone refuses what is not the name of a time zone.
func CheckZone(name string) error {
	// Local would be that of whichever server looks, as would "".
	if _, err := time.LoadLocation(name); err != nil || name == "" || name == "Local" {
		return errors.New("time_zone has to be a name such as Europe/Berlin")
	}
	return nil
}

// Next is the first time after now that s, which is normalized, asks for,
// the zero time when it asks for none. A time that a change of the clocks
// skips is moved by that change, and one that comes twice counts once.
func Next(s storage.Schedule, now time.Time) (time.Time, error) {
	if s.Every == "" {
		return time.Time{}, nil
	}
	zone, err := time.LoadLocation(s.TimeZone)
	if err != nil {
		return time.Time{}, err
	}
	at, err := time.Parse(timeOfDay, s.At)
	if err != nil {
		return time.Time{}, err
	}
	today := now.In(zone)
	for day := 0; ; day++ {
		next := time.Date(today.Year(), today.Month(), today.Day()+day, at.Hour(), at.Minute(), 0, 0, zone)
		if next.After(now) && (s.Every == storage.EveryDay || weekdays[(int(today.Weekday())+day)%7] == s.Weekday) {
			return next, nil
		}
		if day > 8 {
			return time.Time{}, fmt.Errorf("schedule: no %q", s.Weekday)
		}
	}
}
