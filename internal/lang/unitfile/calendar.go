package unitfile

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	calendarNames = strings.Fields("minutely hourly daily monthly weekly yearly annually quarterly semiannually biannually semi-annually bi-annually")
	// zone is a time zone of the tz database, by its name: a region and a place, or one of the old names with no region.
	zone = regexp.MustCompile(`^((?i:utc)|[A-Z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+)+|[CEMW]ET|CST6CDT|EST5EDT|MST7MDT|PST8PDT|EST|MST|HST|PRC|ROC|ROK|GB|NZ|` +
		`GMT[+-]?0?|UCT|Universal|Zulu|Greenwich|Cuba|Egypt|Eire|GB-Eire|Hongkong|Iceland|Iran|Israel|Jamaica|Japan|Kwajalein|Libya|NZ-CHAT|` +
		`Navajo|Poland|Portugal|Singapore|Turkey|W-SU)$`)
	calendarPart = regexp.MustCompile(`^(?:\*|([0-9]+(?:\.[0-9]{1,6})?)(?:\.\.([0-9]+(?:\.[0-9]{1,6})?))?(?:/([0-9]+(?:\.[0-9]{1,6})?))?)$`)
	twoDigits    = regexp.MustCompile(`\b\d{1,2}\b`)
	epoch        = regexp.MustCompile(`^@\d+$`)
)

// isCalendar reports a calendar event of systemd.time(7): a name (daily), or weekdays, a date, a time and a time zone, each of
// which may be left out.
func isCalendar(s string) bool {
	if slices.Contains(calendarNames, strings.ToLower(s)) {
		return true
	}
	fs := strings.Fields(s)
	if n := len(fs); n > 1 && zone.MatchString(fs[n-1]) {
		fs = fs[:n-1]
	}
	if len(fs) == 1 && epoch.MatchString(fs[0]) {
		return true
	}
	if len(fs) > 0 && isWeekdays(fs[0]) {
		fs = fs[1:]
		if len(fs) == 0 {
			return true
		}
	}
	if len(fs) > 0 && strings.ContainsAny(fs[0], "-~") {
		if !isDate(fs[0]) {
			return false
		}
		fs = fs[1:]
		if len(fs) == 0 {
			return true
		}
	}
	return len(fs) == 1 && isClock(fs[0])
}

// isWeekdays reports a list of days and of spans of them, Monday the first of a week: Mon..Wed,Fri.
func isWeekdays(s string) bool {
	for _, one := range strings.Split(strings.TrimSuffix(s, ","), ",") {
		a, b, two := strings.Cut(one, "..")
		if !two {
			a, b, two = strings.Cut(one, "-")
		}
		first, last := weekday(a), weekday(b)
		if first < 0 || two && last < first {
			return false
		}
	}
	return true
}

// weekday is the place in the week of a day by its name or the first three letters of it, -1 for none.
func weekday(s string) int {
	return slices.IndexFunc([]string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}, func(day string) bool {
		s := strings.ToLower(s)
		return s == day || s == day[:3]
	})
}

// isYears is within for years: one of two digits is of 1970 to 2069.
func isYears(s string) bool {
	return within(twoDigits.ReplaceAllStringFunc(s, func(y string) string {
		if len(y) == 1 {
			y = "0" + y
		}
		if y < "70" {
			return "20" + y
		}
		return "19" + y
	}), 1970, 2199, false)
}

func isDate(s string) bool {
	last := strings.LastIndexAny(s, "-~")
	day, rest := s[last+1:], s[:last]
	if y, m, ok := strings.Cut(rest, "-"); ok {
		if !isYears(y) {
			return false
		}
		rest = m
	}
	return within(rest, 1, 12, false) && within(day, 1, 31, false)
}

func isClock(s string) bool {
	h, rest, ok := strings.Cut(s, ":")
	m, sec, seconds := strings.Cut(rest, ":")
	return ok && within(h, 0, 23, false) && within(m, 0, 59, false) && (!seconds || within(sec, 0, 59.999999, true))
}

// within reports a list of numbers from low to high, spans of them (1..5) and steps from one on (0/15); a star has no step, and
// a step that leads past high from the first number is none.
func within(s string, low, high float64, fraction bool) bool {
	for _, one := range strings.Split(s, ",") {
		m := calendarPart.FindStringSubmatch(one)
		if m == nil || !fraction && strings.Contains(strings.ReplaceAll(one, "..", ""), ".") {
			return false
		}
		if one == "*" {
			continue
		}
		var n [3]float64 // the first, the last, the step
		for i, digits := range m[1:] {
			if digits == "" {
				continue
			}
			v, err := strconv.ParseFloat(digits, 64)
			if err != nil {
				return false
			}
			n[i] = v
		}
		if n[0] < low || n[0] > high || m[2] != "" && (n[1] < n[0] || n[1] > high) || m[3] != "" && (n[2] <= 0 || n[0]+n[2] > high) {
			return false
		}
	}
	return true
}
