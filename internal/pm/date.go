package pm

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Dates are stored as plain "YYYY-MM-DD" strings and breakdown times as
// "YYYY-MM-DDTHH:MM", exactly as an HTML date or datetime-local input gives
// them. They are read as wall-clock times with no zone: India and the
// Philippines have no daylight saving, so a day is always 24 hours and the
// arithmetic below is exact.
const (
	dateLayout  = "2006-01-02"
	stampLayout = "2006-01-02T15:04"
)

// ParseDate reads a YYYY-MM-DD date.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse(dateLayout, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date in the form YYYY-MM-DD", s)
	}
	return t, nil
}

// ParseStamp reads a YYYY-MM-DDTHH:MM time, with or without seconds.
func ParseStamp(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{stampLayout, "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a date and time in the form YYYY-MM-DDTHH:MM", s)
}

// FormatDate writes a date back in the stored form.
func FormatDate(t time.Time) string { return t.Format(dateLayout) }

// FormatStamp writes a time back in the stored form.
func FormatStamp(t time.Time) string { return t.Format(stampLayout) }

// Today is the current wall-clock date, with the time of day dropped.
func Today() string { return FormatDate(time.Now()) }

// Now is the current wall-clock time in the stored form.
func Now() string { return FormatStamp(time.Now()) }

// addDays moves a stored date by n days.
func addDays(date string, n int) string {
	t, err := ParseDate(date)
	if err != nil {
		return ""
	}
	return FormatDate(t.AddDate(0, 0, n))
}

// daysBetween is b minus a in whole days.
func daysBetween(a, b string) int {
	ta, errA := ParseDate(a)
	tb, errB := ParseDate(b)
	if errA != nil || errB != nil {
		return 0
	}
	return int(math.Round(tb.Sub(ta).Hours() / 24))
}

// round1 rounds hours to one decimal place, the precision of a typical hour
// meter, so 0.1+0.2 style noise never reaches the screen or a comparison.
func round1(x float64) float64 { return math.Round(x*10) / 10 }

// round2 is for ratios shown as percentages.
func round2(x float64) float64 { return math.Round(x*100) / 100 }

func ptrF(x float64) *float64 { return &x }
func ptrI(x int) *int         { return &x }
