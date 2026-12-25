package operations

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The time of a line of a file. There is no common form, so these are the usual
// ones, looked for at the start of the line, as in log_search.sh.

const logTimeWithin = 200

var (
	isoTime    = regexp.MustCompile(`(\d{4})[-/](\d\d)[-/](\d\d)[T ](\d\d:\d\d:\d\d)(?:[.,](\d{1,9}))?\s?(Z|UTC|GMT|[+-]\d\d:?\d\d)?`)
	accessTime = regexp.MustCompile(`\d\d/[A-Z][a-z]{2}/\d{4}:\d\d:\d\d:\d\d [+-]\d{4}`)
	syslogTime = regexp.MustCompile(`^(?:<\d+>)?([A-Z][a-z]{2} [ \d]\d \d\d:\d\d:\d\d)`)
	epochTime  = regexp.MustCompile(`^(\d{10})(?:\.(\d{1,9}))?\s`)
)

// logTime is the time that a line of a file begins with, or zero. Zone is that
// of the host, for a line that names none, and now completes one without a year.
func logTime(line string, zone *time.Location, now time.Time) time.Time {
	line = line[:min(len(line), logTimeWithin)]
	if m := epochTime.FindStringSubmatch(line); m != nil {
		return unixTime(m[1], m[2])
	}
	if m := syslogTime.FindStringSubmatch(line); m != nil {
		t, err := time.ParseInLocation("2006 Jan _2 15:04:05", strconv.Itoa(now.In(zone).Year())+" "+m[1], zone)
		if err == nil && t.After(now.Add(24*time.Hour)) {
			t = t.AddDate(-1, 0, 0)
		}
		return known(t, err)
	}
	if m := accessTime.FindString(line); m != "" {
		return known(time.Parse("02/Jan/2006:15:04:05 -0700", m))
	}
	m := isoTime.FindStringSubmatch(line)
	if m == nil {
		return time.Time{}
	}
	at, form := m[1]+"-"+m[2]+"-"+m[3]+" "+m[4]+"."+(m[5]+"0"), "2006-01-02 15:04:05.999999999"
	switch m[6] {
	case "":
	case "Z", "UTC", "GMT":
		zone = time.UTC
	default:
		at, form = at+strings.ReplaceAll(m[6], ":", ""), form+"-0700"
	}
	return known(time.ParseInLocation(form, at, zone))
}

func known(t time.Time, err error) time.Time {
	if err != nil {
		return time.Time{}
	}
	return t
}

// unixTime is the time of seconds since 1970 and the digits after their point.
func unixTime(seconds, fraction string) time.Time {
	s, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return time.Time{}
	}
	ns, _ := strconv.ParseInt((fraction + "000000000")[:9], 10, 64)
	return time.Unix(s, ns)
}
