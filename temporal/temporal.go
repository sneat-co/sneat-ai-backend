// Package temporal resolves the temporal structure extracted by an agent
// (weekday codes, relative tokens, HH:MM times, a small bilingual text
// vocabulary) into absolute dates and normalized times, given "now" and the
// Space's timezone. It is deterministic and language-independent by design:
// the agent turns language into structure; this package turns structure into
// calendar facts.
package temporal

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Weekday codes as used by Calendarius slots.
var weekdayByCode = map[string]time.Weekday{
	"mo": time.Monday, "tu": time.Tuesday, "we": time.Wednesday, "th": time.Thursday,
	"fr": time.Friday, "sa": time.Saturday, "su": time.Sunday,
}

var codeByWeekday = map[time.Weekday]string{
	time.Monday: "mo", time.Tuesday: "tu", time.Wednesday: "we", time.Thursday: "th",
	time.Friday: "fr", time.Saturday: "sa", time.Sunday: "su",
}

// WeekdayCode returns the two-letter code of a Go weekday.
func WeekdayCode(d time.Weekday) string { return codeByWeekday[d] }

// IsWeekdayCode reports whether s is a known two-letter weekday code.
func IsWeekdayCode(s string) bool {
	_, ok := weekdayByCode[strings.ToLower(s)]
	return ok
}

// weekday names, English and Russian (nominative + common oblique forms).
var weekdayNames = map[string]string{
	"monday": "mo", "mon": "mo", "понедельник": "mo", "пн": "mo",
	"tuesday": "tu", "tue": "tu", "tues": "tu", "вторник": "tu", "вт": "tu",
	"wednesday": "we", "wed": "we", "среда": "we", "среду": "we", "ср": "we",
	"thursday": "th", "thu": "th", "thur": "th", "thurs": "th", "четверг": "th", "чт": "th",
	"friday": "fr", "fri": "fr", "пятница": "fr", "пятницу": "fr", "пятницы": "fr", "пт": "fr",
	"saturday": "sa", "sat": "sa", "суббота": "sa", "субботу": "sa", "субботы": "sa", "сб": "sa",
	"sunday": "su", "sun": "su", "воскресенье": "su", "вс": "su",
}

// ParseWeekday accepts a code or an English/Russian weekday name.
func ParseWeekday(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if IsWeekdayCode(s) {
		return s, true
	}
	code, ok := weekdayNames[s]
	return code, ok
}

// Date is a calendar date without time, formatted YYYY-MM-DD.
func Date(t time.Time) string { return t.Format(time.DateOnly) }

// ParseDate parses YYYY-MM-DD.
func ParseDate(s string) (time.Time, error) {
	return time.Parse(time.DateOnly, strings.TrimSpace(s))
}

// NextWeekday returns the next date (today included) that falls on code.
func NextWeekday(now time.Time, code string) (time.Time, error) {
	wd, ok := weekdayByCode[strings.ToLower(code)]
	if !ok {
		return time.Time{}, fmt.Errorf("unknown weekday code %q", code)
	}
	day := startOfDay(now)
	delta := (int(wd) - int(day.Weekday()) + 7) % 7
	return day.AddDate(0, 0, delta), nil
}

// NextWeekdayAfter returns the next date STRICTLY after now on code.
func NextWeekdayAfter(now time.Time, code string) (time.Time, error) {
	d, err := NextWeekday(now.AddDate(0, 0, 1), code)
	return d, err
}

// Relative tokens.
const (
	RelToday      = "today"
	RelTomorrow   = "tomorrow"
	RelEndOfWeek  = "end_of_week"
	RelEndOfMonth = "end_of_month"
	RelEndOfYear  = "end_of_year"
)

// ResolveRelative resolves a relative token to a date.
func ResolveRelative(now time.Time, token string) (time.Time, error) {
	day := startOfDay(now)
	switch strings.ToLower(strings.TrimSpace(token)) {
	case RelToday:
		return day, nil
	case RelTomorrow:
		return day.AddDate(0, 0, 1), nil
	case RelEndOfWeek:
		delta := (int(time.Sunday) - int(day.Weekday()) + 7) % 7
		return day.AddDate(0, 0, delta), nil
	case RelEndOfMonth:
		first := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, day.Location())
		return first.AddDate(0, 1, -1), nil
	case RelEndOfYear:
		return time.Date(day.Year(), 12, 31, 0, 0, 0, 0, day.Location()), nil
	}
	return time.Time{}, fmt.Errorf("unknown relative date token %q", token)
}

// ParseText resolves a small bilingual free-text vocabulary as a fallback when
// the agent could not structure a date: "friday", "до пятницы", "by the end of
// the month", "к концу месяца", "tomorrow", "завтра", "2026-09-30", "30.09".
func ParseText(now time.Time, text string) (time.Time, bool) {
	t := strings.ToLower(strings.TrimSpace(text))
	t = strings.NewReplacer("до ", "", "к ", "", "by ", "", "before ", "", "the ", "", "on ", "", "в ", "", "во ", "", "next ", "", "this ", "").Replace(t)
	t = strings.TrimSpace(t)
	switch t {
	case "today", "сегодня":
		return startOfDay(now), true
	case "tomorrow", "завтра":
		return startOfDay(now).AddDate(0, 0, 1), true
	case "end of week", "end of the week", "конец недели", "концу недели", "конца недели":
		d, _ := ResolveRelative(now, RelEndOfWeek)
		return d, true
	case "end of month", "end of the month", "конец месяца", "концу месяца", "конца месяца":
		d, _ := ResolveRelative(now, RelEndOfMonth)
		return d, true
	case "end of year", "end of the year", "конец года", "концу года", "конца года":
		d, _ := ResolveRelative(now, RelEndOfYear)
		return d, true
	}
	if code, ok := ParseWeekday(t); ok {
		d, _ := NextWeekday(now, code)
		return d, true
	}
	if d, err := ParseDate(t); err == nil {
		return d, true
	}
	if m := reDMY.FindStringSubmatch(t); m != nil {
		day, _ := strconv.Atoi(m[1])
		month, _ := strconv.Atoi(m[2])
		year := now.Year()
		if m[3] != "" {
			year, _ = strconv.Atoi(m[3])
			if year < 100 {
				year += 2000
			}
		}
		d := time.Date(year, time.Month(month), day, 0, 0, 0, 0, now.Location())
		if m[3] == "" && d.Before(startOfDay(now)) {
			d = d.AddDate(1, 0, 0)
		}
		return d, true
	}
	return time.Time{}, false
}

var reDMY = regexp.MustCompile(`^(\d{1,2})[./](\d{1,2})(?:[./](\d{2,4}))?$`)

// TimeResolution is the outcome of normalizing a time string.
type TimeResolution struct {
	// Time is HH:MM in 24h form.
	Time string
	// Assumed is true when am/pm was missing and an afternoon reading was
	// chosen for an hour between 1 and 7 ("dentist at 4:30" → 16:30). The
	// validator surfaces this as a warning so the user can correct it.
	Assumed bool
}

var reTime = regexp.MustCompile(`^(\d{1,2})(?:[:.](\d{2}))?\s*(am|pm|a\.m\.|p\.m\.|утра|дня|вечера|ночи)?$`)

// NormalizeTime accepts "18:00", "6pm", "4:30pm", "18", "6 вечера", "3 часа дня"
// and returns HH:MM.
func NormalizeTime(s string) (TimeResolution, error) {
	raw := strings.ToLower(strings.TrimSpace(s))
	raw = strings.NewReplacer(" часов", "", " часа", "", " час", "", "в ", "", "at ", "", "o'clock", "").Replace(raw)
	raw = strings.TrimSpace(raw)
	m := reTime.FindStringSubmatch(raw)
	if m == nil {
		return TimeResolution{}, fmt.Errorf("time %q is not recognised; use HH:MM", s)
	}
	hour, _ := strconv.Atoi(m[1])
	minute := 0
	if m[2] != "" {
		minute, _ = strconv.Atoi(m[2])
	}
	if minute < 0 || minute > 59 {
		return TimeResolution{}, fmt.Errorf("time %q has invalid minutes", s)
	}
	res := TimeResolution{}
	switch m[3] {
	case "am", "a.m.", "утра":
		if hour == 12 {
			hour = 0
		}
	case "pm", "p.m.", "дня", "вечера":
		if hour < 12 {
			hour += 12
		}
	case "ночи":
		if hour == 12 {
			hour = 0
		}
	case "":
		// No meridiem: "at 6" for an activity almost always means 18:00, and
		// "4:30" at the dentist means 16:30. Hours 1–7 are read as afternoon
		// with Assumed=true so the caller can warn; 8–23 stay as given.
		if hour >= 1 && hour <= 7 {
			hour += 12
			res.Assumed = true
		}
	}
	if hour < 0 || hour > 23 {
		return TimeResolution{}, fmt.Errorf("time %q has invalid hour", s)
	}
	res.Time = fmt.Sprintf("%02d:%02d", hour, minute)
	return res, nil
}

// AddMinutes returns HH:MM plus minutes, wrapping within the day.
func AddMinutes(hhmm string, minutes int) string {
	parts := strings.SplitN(hhmm, ":", 2)
	h, _ := strconv.Atoi(parts[0])
	m := 0
	if len(parts) == 2 {
		m, _ = strconv.Atoi(parts[1])
	}
	total := (h*60 + m + minutes) % (24 * 60)
	if total < 0 {
		total += 24 * 60
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// LoadLocation returns the IANA location or UTC when unknown/empty.
func LoadLocation(iana string) *time.Location {
	if iana == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(iana)
	if err != nil {
		return time.UTC
	}
	return loc
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// NextOccurrence returns the first date on/after now that matches one of the
// weekly weekday codes; ok is false when codes is empty.
func NextOccurrence(now time.Time, codes []string) (time.Time, bool) {
	var best time.Time
	found := false
	for _, c := range codes {
		d, err := NextWeekday(now, c)
		if err != nil {
			continue
		}
		if !found || d.Before(best) {
			best, found = d, true
		}
	}
	return best, found
}

// NextAnniversary returns the next occurrence (today included) of the
// month/day of dob.
func NextAnniversary(now time.Time, dob string) (time.Time, error) {
	d, err := ParseDate(dob)
	if err != nil {
		return time.Time{}, err
	}
	day := startOfDay(now)
	next := time.Date(day.Year(), d.Month(), d.Day(), 0, 0, 0, 0, day.Location())
	if next.Before(day) {
		next = next.AddDate(1, 0, 0)
	}
	return next, nil
}
