package alerts

import (
	"cmp"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/translate"
)

var (
	inZone        = translate.Both("%s (%s)", "%s（%s）")
	fromTo        = translate.Both("%s to %s", "%s 至 %s")
	yearDayFormat = translate.Both("Jan 2, 2006, 15:04", "2006年1月2日 15:04")

	lessThanMinute = translate.Both("less than a minute", "不到 1 分钟")
	someMinutes    = amount{"%d minute", "%d minutes", "%d 分钟"}
	someHours      = amount{"%d hour", "%d hours", "%d 小时"}
	someDays       = amount{"%d day", "%d days", "%d 天"}
)

// clock writes the times of one text in the zone of its channel, which it
// names behind the first of them.
type clock struct {
	language translate.Language
	zone     *time.Location
	now      time.Time
	named    bool
}

func (m message) newClock() *clock {
	return &clock{language: m.language, zone: cmp.Or(m.zone, time.UTC), now: m.now}
}

// at is such as "13:02 (UTC+8)", or "Dec 24, 13:02" when that was not today.
func (c *clock) at(t time.Time) string { return c.name(c.plain(t), t) }

// span is such as "12:31 to 12:37 (UTC+8)".
func (c *clock) span(from, to time.Time) string {
	return c.name(fromTo.In(c.language, c.plain(from), c.plain(to)), to)
}

func (c *clock) plain(t time.Time) string {
	t, now := t.In(c.zone), c.now.In(c.zone)
	switch {
	case t.Year() != now.Year():
		return t.Format(yearDayFormat.In(c.language))
	case t.YearDay() != now.YearDay():
		return t.Format(dayTimeFormat.In(c.language))
	}
	return t.Format("15:04")
}

func (c *clock) name(text string, t time.Time) string {
	if c.named {
		return text
	}
	c.named = true
	return inZone.In(c.language, text, zoneName(t.In(c.zone)))
}

// zoneName is such as UTC, UTC+8 or UTC-3:30.
func zoneName(t time.Time) string {
	_, offset := t.Zone()
	if offset == 0 {
		return "UTC"
	}
	sign := '+'
	if offset < 0 {
		sign, offset = '-', -offset
	}
	name := fmt.Sprintf("UTC%c%d", sign, offset/3600)
	if minutes := offset / 60 % 60; minutes > 0 {
		name += fmt.Sprintf(":%02d", minutes)
	}
	return name
}

// utcTime is a time as utc writes it.
var utcTime = regexp.MustCompile(`\b20\d\d-\d\d-\d\d \d\d:\d\d UTC\b`)

// local has the times that a stored text gives in UTC in the zone.
func (c *clock) local(text string) string {
	out := utcTime.ReplaceAllStringFunc(text, func(s string) string {
		t, err := time.Parse(utcFormat, s)
		if err != nil {
			return s
		}
		return c.at(t)
	})
	if out != text {
		out = strings.ReplaceAll(out, "） ", "）") // the space was behind UTC
	}
	return out
}

// lasted is such as "3 hours 20 minutes".
func lasted(l translate.Language, d time.Duration) string {
	days, hours, minutes := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	two := func(a int, first amount, b int, second amount) string {
		if b == 0 {
			return first.in(l, a)
		}
		return first.in(l, a) + " " + second.in(l, b)
	}
	switch {
	case days >= 3:
		return someDays.in(l, days)
	case days > 0:
		return two(days, someDays, hours, someHours)
	case hours > 0:
		return two(hours, someHours, minutes, someMinutes)
	case minutes > 0:
		return someMinutes.in(l, minutes)
	}
	return lessThanMinute.In(l)
}
