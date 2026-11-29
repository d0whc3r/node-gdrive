package drive

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var timeSpaceRegex = regexp.MustCompile(`^(\d+)([a-zA-Z]+)$`)

var timeUnitMap = map[string]string{
	"s":       "second",
	"second":  "second",
	"seconds": "second",
	"m":       "minute",
	"minute":  "minute",
	"minutes": "minute",
	"h":       "hour",
	"hour":    "hour",
	"hours":   "hour",
	"d":       "day",
	"day":     "day",
	"days":    "day",
	"w":       "week",
	"week":    "week",
	"weeks":   "week",
	"M":       "month",
	"month":   "month",
	"months":  "month",
	"y":       "year",
	"year":    "year",
	"years":   "year",
}

// EscapeDriveQuery escapes backslashes and single quotes for Google Drive q parameters.
func EscapeDriveQuery(value string) string {
	s := strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(s, `'`, `\'`)
}

// ParseTimeSpace parses a duration string like "7d", "1M", "30m" into amount and canonical unit.
func ParseTimeSpace(timeSpace, tag string) (int, string, error) {
	m := timeSpaceRegex.FindStringSubmatch(timeSpace)
	if len(m) != 3 {
		return 0, "", fmt.Errorf(
			"%s Invalid timeSpace %q. Expected \"<number><unit>\" where unit is one of: s, m, h, d, w, M, y, second(s), minute(s), hour(s), day(s), week(s), month(s), year(s).",
			tag, timeSpace,
		)
	}
	unit, ok := timeUnitMap[m[2]]
	if !ok {
		return 0, "", fmt.Errorf(
			"%s Invalid timeSpace %q. Expected \"<number><unit>\" where unit is one of: s, m, h, d, w, M, y, second(s), minute(s), hour(s), day(s), week(s), month(s), year(s).",
			tag, timeSpace,
		)
	}
	amount, err := strconv.Atoi(m[1])
	if err != nil || amount <= 0 {
		return 0, "", fmt.Errorf("%s Invalid timeSpace %q: amount must be a positive integer.", tag, timeSpace)
	}
	return amount, unit, nil
}

// SubtractTimeSpace subtracts amount of canonical unit from now.
func SubtractTimeSpace(now time.Time, amount int, unit string) time.Time {
	switch unit {
	case "second":
		return now.Add(-time.Duration(amount) * time.Second)
	case "minute":
		return now.Add(-time.Duration(amount) * time.Minute)
	case "hour":
		return now.Add(-time.Duration(amount) * time.Hour)
	case "day":
		return now.AddDate(0, 0, -amount)
	case "week":
		return now.AddDate(0, 0, -amount*7)
	case "month":
		return now.AddDate(0, -amount, 0)
	case "year":
		return now.AddDate(-amount, 0, 0)
	default:
		return now
	}
}
