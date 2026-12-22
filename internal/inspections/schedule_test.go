package inspections

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestNext(t *testing.T) {
	day := func(at, zone string) storage.InspectionSchedule {
		return storage.InspectionSchedule{Every: storage.EveryDay, At: at, TimeZone: zone}
	}
	week := func(weekday, at, zone string) storage.InspectionSchedule {
		return storage.InspectionSchedule{Every: storage.EveryWeek, Weekday: weekday, At: at, TimeZone: zone}
	}
	for name, c := range map[string]struct {
		schedule  storage.InspectionSchedule
		now, want string
	}{
		"later today":        {day("03:00", ""), "2026-12-22T01:00:00Z", "2026-12-22T03:00:00Z"},
		"now is not next":    {day("03:00", ""), "2026-12-22T03:00:00Z", "2026-12-23T03:00:00Z"},
		"the day over there": {day("07:30", "Asia/Shanghai"), "2026-12-31T23:40:00Z", "2027-01-01T23:30:00Z"},
		"this week":          {week("friday", "03:00", ""), "2026-12-22T12:00:00Z", "2026-12-25T03:00:00Z"},
		"next week":          {week("tuesday", "03:00", ""), "2026-12-22T12:00:00Z", "2026-12-29T03:00:00Z"},
		"weekday over there": {week("monday", "01:00", "Asia/Shanghai"), "2026-12-22T12:00:00Z", "2026-12-27T17:00:00Z"},
		"summer":             {day("03:30", "Europe/Berlin"), "2026-06-01T12:00:00Z", "2026-06-02T01:30:00Z"},
		// The clocks go from 02:00 to 03:00 on 2026-03-29.
		"skipped":           {day("02:30", "Europe/Berlin"), "2026-03-28T12:00:00Z", "2026-03-29T01:30:00Z"},
		"after the skipped": {day("02:30", "Europe/Berlin"), "2026-03-29T01:30:00Z", "2026-03-30T00:30:00Z"},
		// They go back from 03:00 to 02:00 on 2026-10-25.
		"twice":           {day("02:30", "Europe/Berlin"), "2026-10-24T12:00:00Z", "2026-10-25T01:30:00Z"},
		"after the twice": {day("02:30", "Europe/Berlin"), "2026-10-25T01:30:00Z", "2026-10-26T01:30:00Z"},
		// They go from 24:00 on Thursday to 01:00 on Friday 2026-04-24.
		"midnight skipped": {week("friday", "00:00", "Africa/Cairo"), "2026-04-22T12:00:00Z", "2026-04-23T22:00:00Z"},
	} {
		s, err := NormalizeSchedule(c.schedule)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		now, err := time.Parse(time.RFC3339, c.now)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := Next(s, now); err != nil || got.UTC().Format(time.RFC3339) != c.want {
			t.Errorf("%s: %s, %v; want %s", name, got.UTC().Format(time.RFC3339), err, c.want)
		}
	}
	if got, err := Next(storage.InspectionSchedule{}, time.Now()); err != nil || !got.IsZero() {
		t.Errorf("by hand: %v, %v", got, err)
	}
}

func TestNormalizeSchedule(t *testing.T) {
	for _, s := range []storage.InspectionSchedule{
		{At: "03:00"}, {Every: "month", At: "03:00"}, {Every: "day"}, {Every: "day", At: "24:00"}, {Every: "day", At: "3 am"},
		{Every: "day", At: "03:00", Weekday: "monday"}, {Every: "week", At: "03:00"}, {Every: "week", At: "03:00", Weekday: "Monday"},
		{Every: "day", At: "03:00", TimeZone: "Local"}, {Every: "day", At: "03:00", TimeZone: "Mars/Base"}, {Every: "day", At: "03:00", TimeZone: "../etc"},
	} {
		if got, err := NormalizeSchedule(s); err == nil {
			t.Errorf("%+v became %+v", s, got)
		}
	}
	if got, err := NormalizeSchedule(storage.InspectionSchedule{Every: "day", At: "3:05"}); err != nil || got.At != "03:05" || got.TimeZone != "UTC" {
		t.Errorf("%+v, %v", got, err)
	}
}
