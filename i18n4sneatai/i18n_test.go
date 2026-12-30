package i18n4sneatai

import (
	"testing"
)

func TestPick(t *testing.T) {
	cases := []struct {
		msg, user, space, want string
	}{
		{"en", "", "", "en"},
		{"EN-us", "", "", "en"},
		{"ru-RU", "", "", "ru"},
		{"", "ru_RU", "", "ru"},
		{"", "", "en_US", "en"},
		{"", "", "RU", "ru"},
		{"de", "fr", "es", "en"},
		{"", "", "", "en"},
	}
	for _, tc := range cases {
		if got := Pick(tc.msg, tc.user, tc.space); got != tc.want {
			t.Errorf("Pick(%q, %q, %q) = %q, want %q", tc.msg, tc.user, tc.space, got, tc.want)
		}
	}
}

func TestWeekday(t *testing.T) {
	// English cases
	if got := Weekday(EN, "fr", "acc"); got != "on Friday" {
		t.Errorf("expected 'on Friday', got %q", got)
	}
	if got := Weekday(EN, "fr", "every"); got != "every Friday" {
		t.Errorf("expected 'every Friday', got %q", got)
	}
	if got := Weekday(EN, "fr", "nom"); got != "Friday" {
		t.Errorf("expected 'Friday', got %q", got)
	}

	// Russian cases
	if got := Weekday(RU, "fr", "acc"); got != "в пятницу" {
		t.Errorf("expected 'в пятницу', got %q", got)
	}
	if got := Weekday(RU, "fr", "every"); got != "каждую пятницу" {
		t.Errorf("expected 'каждую пятницу', got %q", got)
	}
	if got := Weekday(RU, "fr", "nom"); got != "пятница" {
		t.Errorf("expected 'пятница', got %q", got)
	}
}

func TestT(t *testing.T) {
	if got := T(EN, "summary.buy", "apples", "groceries"); got != "Add apples to groceries" {
		t.Errorf("unexpected EN T: %q", got)
	}
	if got := T(RU, "summary.buy", "яблоки", "продукты"); got != "Добавить яблоки в продукты" {
		t.Errorf("unexpected RU T: %q", got)
	}
	// Fallback to EN if key missing in RU
	ruKey := "test.fallback.key"
	en[ruKey] = "fallback %s"
	defer delete(en, ruKey)
	if got := T(RU, ruKey, "ok"); got != "fallback ok" {
		t.Errorf("expected fallback ok, got %q", got)
	}
	// Return key when not found in either
	if got := T(EN, "unknown.missing.key"); got != "unknown.missing.key" {
		t.Errorf("expected key return, got %q", got)
	}
}

func TestJoin(t *testing.T) {
	if got := Join(EN, nil); got != "" {
		t.Errorf("expected empty string for nil items, got %q", got)
	}
	if got := Join(EN, []string{"apple"}); got != "apple" {
		t.Errorf("expected 'apple', got %q", got)
	}
	if got := Join(EN, []string{"apple", "banana"}); got != "apple and banana" {
		t.Errorf("expected 'apple and banana', got %q", got)
	}
	if got := Join(RU, []string{"яблоко", "банан", "груша"}); got != "яблоко, банан и груша" {
		t.Errorf("expected 'яблоко, банан и груша', got %q", got)
	}
}

func TestAC7_OccurrenceEditsPausedTranslationExistsInAllLanguages(t *testing.T) {
	tables := map[string]map[string]string{
		EN: en,
		RU: ru,
	}
	for lang, table := range tables {
		raw, ok := table[KeyOccurrenceEditsPaused]
		if !ok || raw == "" {
			t.Errorf("missing or empty %q translation for language %q", KeyOccurrenceEditsPaused, lang)
		}
		got := T(lang, KeyOccurrenceEditsPaused)
		if got == "" || got == KeyOccurrenceEditsPaused {
			t.Errorf("T(%q, %q) = %q, want translated message", lang, KeyOccurrenceEditsPaused, got)
		}
	}
}
