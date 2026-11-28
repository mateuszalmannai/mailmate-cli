package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

var monthNames = []string{
	"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec",
	"january", "february", "march", "april", "may", "june", "july", "august",
	"september", "october", "november", "december",
}

var dayNames = map[string]bool{"mon": true, "tue": true, "wed": true, "thu": true, "fri": true, "sat": true, "sun": true}

// Zone offsets as HHMM, as in Python's email.utils.
var zoneNames = map[string]int{
	"UT": 0, "UTC": 0, "GMT": 0, "Z": 0,
	"AST": -400, "ADT": -300, "EST": -500, "EDT": -400, "CST": -600, "CDT": -500,
	"MST": -700, "MDT": -600, "PST": -800, "PDT": -700,
}

// ParseDate parses an RFC 2822 Date header as leniently as Python's
// email.utils.parsedate_to_datetime: optional day name, two-digit years,
// missing seconds, US zone names. A date without a usable zone is read as UTC.
func ParseDate(s string) (time.Time, bool) {
	data := strings.Fields(s)
	if len(data) == 0 {
		return time.Time{}, false
	}
	if strings.HasSuffix(data[0], ",") || dayNames[strings.ToLower(data[0])] {
		data = data[1:]
	} else if i := strings.LastIndex(data[0], ","); i >= 0 {
		data[0] = data[0][i+1:]
	}
	if len(data) == 3 { // RFC 850: 01-Jan-99 10:00 GMT
		if stuff := strings.Split(data[0], "-"); len(stuff) == 3 {
			data = append(stuff, data[1:]...)
		}
	}
	if len(data) == 4 {
		s := data[3]
		i := strings.Index(s, "+")
		if i == -1 {
			i = strings.Index(s, "-")
		}
		if i > 0 {
			data = append(data[:3], s[:i], s[i:])
		} else {
			data = append(data, "")
		}
	}
	if len(data) < 5 {
		return time.Time{}, false
	}
	dd, mm, yy, tm, tz := data[0], data[1], data[2], data[3], data[4]
	if dd == "" || mm == "" || yy == "" {
		return time.Time{}, false
	}
	month := monthIndex(mm)
	if month == 0 {
		dd, mm = mm, dd
		if month = monthIndex(mm); month == 0 {
			return time.Time{}, false
		}
	}
	dd = strings.TrimSuffix(dd, ",")
	if strings.Index(yy, ":") > 0 {
		yy, tm = tm, yy
	}
	if strings.HasSuffix(yy, ",") {
		if yy = yy[:len(yy)-1]; yy == "" {
			return time.Time{}, false
		}
	}
	if yy == "" {
		return time.Time{}, false
	}
	if yy[0] < '0' || yy[0] > '9' {
		yy, tz = tz, yy
	}
	tm = strings.TrimSuffix(tm, ",")
	parts := strings.Split(tm, ":")
	if len(parts) == 1 && strings.Contains(parts[0], ".") {
		parts = strings.Split(parts[0], ".")
	}
	if len(parts) == 2 {
		parts = append(parts, "0")
	}
	if len(parts) != 3 {
		return time.Time{}, false
	}
	nums := make([]int, 5)
	for i, v := range []string{yy, dd, parts[0], parts[1], parts[2]} {
		n, err := strconv.Atoi(v)
		if err != nil {
			return time.Time{}, false
		}
		nums[i] = n
	}
	year, day, hour, min, sec := nums[0], nums[1], nums[2], nums[3], nums[4]
	if year < 100 {
		if year > 68 {
			year += 1900
		} else {
			year += 2000
		}
	}
	offset := 0
	tz = strings.ToUpper(tz)
	if v, ok := zoneNames[tz]; ok {
		offset = v
	} else if v, err := strconv.Atoi(tz); err == nil {
		offset = v
	}
	sign := 1
	if offset < 0 {
		sign, offset = -1, -offset
	}
	seconds := sign * ((offset/100)*3600 + (offset%100)*60)

	if year < 1 || year > 9999 || hour > 23 || min > 59 || sec > 59 || hour < 0 || min < 0 || sec < 0 ||
		day < 1 || day > daysIn(year, month) {
		return time.Time{}, false
	}
	return time.Date(year, time.Month(month), day, hour, min, sec, 0, time.FixedZone("", seconds)), true
}

func monthIndex(s string) int {
	s = strings.ToLower(s)
	for i, m := range monthNames {
		if m == s {
			return i%12 + 1
		}
	}
	return 0
}

func daysIn(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// ParseBound parses a date filter: an ISO date or datetime read as local time
// ("2026-10-01", "2026-10-01T09:30", RFC 3339), or an age before now:
// "30d", "8w", "6m", "2y".
func ParseBound(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if n := len(s); n >= 2 {
		if v, err := strconv.Atoi(s[:n-1]); err == nil && v >= 0 {
			switch s[n-1] {
			case 'd':
				return now.AddDate(0, 0, -v), nil
			case 'w':
				return now.AddDate(0, 0, -7*v), nil
			case 'm':
				return now.AddDate(0, -v, 0), nil
			case 'y':
				return now.AddDate(-v, 0, 0), nil
			}
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02", "2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date %q: use an ISO date like 2026-10-01 or an age like 30d, 6m, 2y", s)
}
