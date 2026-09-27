package temporal

import (
	"testing"
	"time"
)

var now = time.Date(2026, 9, 7, 10, 0, 0, 0, time.UTC) // Monday

func TestNextWeekday(t *testing.T) {
	d, err := NextWeekday(now, "fr")
	if err != nil || Date(d) != "2026-09-11" {
		t.Fatalf("got %v %v", d, err)
	}
	d, _ = NextWeekday(now, "mo")
	if Date(d) != "2026-09-07" {
		t.Fatalf("today should count: %v", d)
	}
	d, _ = NextWeekdayAfter(now, "mo")
	if Date(d) != "2026-09-14" {
		t.Fatalf("strictly after: %v", d)
	}
}

func TestResolveRelative(t *testing.T) {
	cases := map[string]string{RelToday: "2026-09-07", RelTomorrow: "2026-09-08", RelEndOfWeek: "2026-09-13", RelEndOfMonth: "2026-09-30", RelEndOfYear: "2026-12-31"}
	for tok, want := range cases {
		d, err := ResolveRelative(now, tok)
		if err != nil || Date(d) != want {
			t.Errorf("%s: got %v %v want %s", tok, d, err, want)
		}
	}
}

func TestParseText(t *testing.T) {
	cases := map[string]string{
		"до пятницы": "2026-09-11", "by Friday": "2026-09-11", "friday": "2026-09-11", "в субботу": "2026-09-12",
		"до конца месяца": "2026-09-30", "by the end of the month": "2026-09-30", "завтра": "2026-09-08",
		"2026-10-01": "2026-10-01", "30.09": "2026-09-30", "01.03": "2027-03-01",
	}
	for in, want := range cases {
		d, ok := ParseText(now, in)
		if !ok || Date(d) != want {
			t.Errorf("%q: got %v %v want %s", in, d, ok, want)
		}
	}
	if _, ok := ParseText(now, "whenever"); ok {
		t.Fatal("expected failure")
	}
}

func TestNormalizeTime(t *testing.T) {
	cases := map[string]TimeResolution{
		"18:00": {Time: "18:00"}, "6pm": {Time: "18:00"}, "6 pm": {Time: "18:00"}, "4:30pm": {Time: "16:30"}, "16:30": {Time: "16:30"},
		"10am": {Time: "10:00"}, "10": {Time: "10:00"}, "6": {Time: "18:00", Assumed: true}, "4:30": {Time: "16:30", Assumed: true},
		"6 вечера": {Time: "18:00"}, "3 часа дня": {Time: "15:00"}, "10 утра": {Time: "10:00"}, "12pm": {Time: "12:00"}, "12am": {Time: "00:00"},
	}
	for in, want := range cases {
		got, err := NormalizeTime(in)
		if err != nil || got != want {
			t.Errorf("%q: got %+v %v want %+v", in, got, err, want)
		}
	}
	if _, err := NormalizeTime("noon-ish"); err == nil {
		t.Fatal("expected error")
	}
}

func TestAddMinutesAndAnniversary(t *testing.T) {
	if AddMinutes("23:30", 60) != "00:30" {
		t.Fatal(AddMinutes("23:30", 60))
	}
	if got := AddMinutes("00:15", -30); got != "23:45" {
		t.Fatalf("expected 23:45, got %s", got)
	}
	d, err := NextAnniversary(now, "2015-09-11")
	if err != nil || Date(d) != "2026-09-11" {
		t.Fatal(d, err)
	}
	d, _ = NextAnniversary(now, "2015-01-01")
	if Date(d) != "2027-01-01" {
		t.Fatal(d)
	}
	if _, err := NextAnniversary(now, "invalid"); err == nil {
		t.Fatal("expected error for invalid dob")
	}
}

func TestWeekdayCodeAndParse(t *testing.T) {
	if got := WeekdayCode(time.Wednesday); got != "we" {
		t.Fatalf("expected we, got %s", got)
	}
	code, ok := ParseWeekday("mo")
	if !ok || code != "mo" {
		t.Fatalf("expected mo, true; got %s, %v", code, ok)
	}
	if _, err := NextWeekday(now, "invalid"); err == nil {
		t.Fatal("expected error for unknown weekday code")
	}
	if _, err := ResolveRelative(now, "unknown"); err == nil {
		t.Fatal("expected error for unknown relative token")
	}
}

func TestParseTextEdgeCases(t *testing.T) {
	cases := map[string]string{
		"сегодня":      "2026-09-07",
		"today":        "2026-09-07",
		"end of week":  "2026-09-13",
		"конец недели": "2026-09-13",
		"end of year":  "2026-12-31",
		"конец года":   "2026-12-31",
		"15.08.26":     "2026-08-15",
		"15.08.2026":   "2026-08-15",
	}
	for in, want := range cases {
		d, ok := ParseText(now, in)
		if !ok || Date(d) != want {
			t.Errorf("%q: got %v %v want %s", in, d, ok, want)
		}
	}
}

func TestNormalizeTimeEdgeCases(t *testing.T) {
	if _, err := NormalizeTime("10:99"); err == nil {
		t.Fatal("expected error for invalid minutes")
	}
	if _, err := NormalizeTime("25:00"); err == nil {
		t.Fatal("expected error for invalid hour")
	}
	tr, err := NormalizeTime("12 ночи")
	if err != nil || tr.Time != "00:00" {
		t.Fatalf("expected 00:00, got %+v %v", tr, err)
	}
	tr, err = NormalizeTime("2 ночи")
	if err != nil || tr.Time != "02:00" {
		t.Fatalf("expected 02:00, got %+v %v", tr, err)
	}
}

func TestLoadLocation(t *testing.T) {
	if loc := LoadLocation(""); loc != time.UTC {
		t.Fatalf("expected UTC for empty iana, got %v", loc)
	}
	if loc := LoadLocation("Invalid/Zone_Name"); loc != time.UTC {
		t.Fatalf("expected UTC for invalid iana, got %v", loc)
	}
	if loc := LoadLocation("America/New_York"); loc.String() != "America/New_York" {
		t.Fatalf("expected America/New_York, got %v", loc)
	}
}

func TestNextOccurrence(t *testing.T) {
	if _, ok := NextOccurrence(now, nil); ok {
		t.Fatal("expected false for empty codes")
	}
	if _, ok := NextOccurrence(now, []string{"invalid"}); ok {
		t.Fatal("expected false for all invalid codes")
	}
	d, ok := NextOccurrence(now, []string{"invalid", "fr", "we"})
	if !ok || Date(d) != "2026-09-09" {
		t.Fatalf("expected 2026-09-09 (we), got %v %v", d, ok)
	}
}

