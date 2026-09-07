package semlint

import (
	"strings"
	"testing"
	"time"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/resolve"
)

var monday = time.Date(2026, 9, 7, 10, 0, 0, 0, time.UTC)

func ctx(lang string) Context {
	return Context{
		Now:      monday,
		Language: lang,
		Space: resolve.Space{MeContactID: "me", Contacts: []ports.Contact{
			{ID: "me", Type: "person", First: "Alexander", Gender: "male"},
			{ID: "vasilisa", Type: "person", First: "Vasilisa", Gender: "female"},
			{ID: "alice", Type: "person", First: "Alice", Gender: "female"},
			{ID: "vanya", Type: "person", First: "Ivan", Nick: "Vanya", Gender: "male", DoB: "2015-09-11"},
		}},
		Lists: []ports.ListBrief{{ID: "buy!groceries", Type: "buy", Title: "Groceries"}},
		ListItems: func(listID string) []ports.ListItem {
			return []ports.ListItem{{ID: "i1", Title: "milk"}}
		},
		Happenings: []ports.Happening{{ID: "h1", Type: "recurring", Title: "Swimming", ContactIDs: []string{"alice"},
			Slots: []ports.Slot{{ID: "tu", Repeats: "weekly", Weekdays: []string{"tu"}, Start: "17:00"}}}},
	}
}

func TestBuyPlainCommits(t *testing.T) {
	v := Validate(ctx("en"), actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes", Language: "en"}}}}})
	if !v.CanCommit || v.Status != StatusValidated {
		t.Fatalf("%+v", v)
	}
	if v.Semantic.Operations[0].ListID != DefaultListID || v.Semantic.Kind != actionspec.KindBuy {
		t.Fatalf("%+v", v.Semantic)
	}
	if !strings.Contains(v.Summary, "shoes") {
		t.Fatal(v.Summary)
	}
}

func TestBuyForContactsAndDeadlineRU(t *testing.T) {
	s := actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{
		Objects:  []actionspec.Text{{Text: "ботинки", Language: "ru"}, {Text: "носки", Language: "ru"}},
		Contacts: []actionspec.ContactRef{{Mention: "Алисы"}, {Mention: "Василисы"}},
		Deadline: &actionspec.DateRef{Relative: "end_of_month"},
	}}}
	v := Validate(ctx("ru"), s)
	if !v.CanCommit {
		t.Fatalf("%+v", v.Issues)
	}
	op := v.Semantic.Operations[0]
	if op.Contacts[0].ContactID != "alice" || op.Contacts[1].ContactID != "vasilisa" || op.Deadline.Resolved != "2026-09-30" {
		t.Fatalf("%+v", op)
	}
	if !strings.Contains(v.Summary, "Alice") || !strings.Contains(v.Summary, "2026-09-30") {
		t.Fatal(v.Summary)
	}
}

func TestBuyAmbiguousContactAsks(t *testing.T) {
	c := ctx("en")
	c.Space.Contacts = append(c.Space.Contacts, ports.Contact{ID: "alice2", Type: "person", First: "Alice", Last: "B", Gender: "female"})
	v := Validate(c, actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}, Contacts: []actionspec.ContactRef{{Mention: "Alice"}}}}})
	if v.CanCommit || v.Status != StatusNeedsInput || len(v.Questions) != 1 || len(v.Questions[0].Options) != 2 {
		t.Fatalf("%+v", v)
	}
}

func TestBuyUnknownContactAsks(t *testing.T) {
	v := Validate(ctx("en"), actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}, Contacts: []actionspec.ContactRef{{Mention: "Bob"}}}}})
	if v.CanCommit || v.Issues[len(v.Issues)-1].Code != CodeContactUnknown && !hasCode(v, CodeContactUnknown) {
		t.Fatalf("%+v", v)
	}
}

func TestBuyBeforeBirthdayAndNextOccurrence(t *testing.T) {
	v := Validate(ctx("en"), actionspec.Semantic{Operations: []actionspec.Operation{{
		Objects: []actionspec.Text{{Text: "birthday present"}}, Contacts: []actionspec.ContactRef{{Mention: "Vanya"}},
		Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{BirthdayOf: &actionspec.ContactRef{Mention: "Vanya"}}}}}})
	if !v.CanCommit || v.Semantic.Operations[0].Deadline.Resolved != "2026-09-11" {
		t.Fatalf("%+v %+v", v.Issues, v.Semantic.Operations[0].Deadline)
	}
	v = Validate(ctx("en"), actionspec.Semantic{Operations: []actionspec.Operation{{
		Objects: []actionspec.Text{{Text: "goggles"}}, Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
		Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{NextOccurrenceOf: &actionspec.OccurrenceRef{Activity: &actionspec.Text{Text: "swimming"}, Contact: &actionspec.ContactRef{Mention: "Alice"}}}}}}})
	if !v.CanCommit || v.Semantic.Operations[0].Deadline.Resolved != "2026-09-08" {
		t.Fatalf("%+v %+v", v.Issues, v.Semantic.Operations[0].Deadline)
	}
}

func TestScheduleBasketballThreeSlots(t *testing.T) {
	s := actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "basketball"}, Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}}, Repeats: actionspec.RepeatWeekly,
		Slots: []actionspec.Slot{{Weekday: "we", Time: "3pm"}, {Weekday: "fr", Time: "6pm"}, {Weekday: "sa", Time: "10am"}}}}
	v := Validate(ctx("en"), s)
	if !v.CanCommit {
		t.Fatalf("%+v", v.Issues)
	}
	sl := v.Semantic.Schedule.Slots
	if sl[0].ResolvedTime != "15:00" || sl[1].ResolvedTime != "18:00" || sl[2].ResolvedTime != "10:00" || sl[0].Repeats != "weekly" || sl[0].DurationMinutes != 60 {
		t.Fatalf("%+v", sl)
	}
	if sl[1].ResolvedDate != "2026-09-11" {
		t.Fatal(sl[1].ResolvedDate)
	}
	if v.Semantic.Schedule.Kind != actionspec.ScheduleKindActivity {
		t.Fatal(v.Semantic.Schedule.Kind)
	}
}

func TestScheduleIncompleteAsksCombined(t *testing.T) {
	s := actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "basketball"}, Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}}, Slots: []actionspec.Slot{{Weekday: "fr"}}}}
	v := Validate(ctx("en"), s)
	if v.CanCommit || v.Status != StatusNeedsInput {
		t.Fatalf("%+v", v)
	}
	if len(v.Questions) != 1 || !strings.Contains(v.Questions[0].Text, "What time is basketball on Friday") || !strings.Contains(v.Questions[0].Text, "every week") {
		t.Fatalf("%+v", v.Questions)
	}
	// patch: every Friday at six
	patched := actionspec.Merge(v.Semantic, actionspec.Semantic{Schedule: &actionspec.Schedule{Slots: []actionspec.Slot{{Weekday: "fr", Time: "6", Repeats: "weekly"}}}})
	v2 := Validate(ctx("en"), patched)
	if !v2.CanCommit || v2.Semantic.Schedule.Slots[0].ResolvedTime != "18:00" || !hasCode(v2, CodeTimeAssumed) {
		t.Fatalf("%+v %+v", v2.Issues, v2.Semantic.Schedule.Slots)
	}
	ru := Validate(ctx("ru"), s)
	if !strings.Contains(ru.Questions[0].Text, "Во сколько basketball в пятницу") {
		t.Fatal(ru.Questions[0].Text)
	}
}

func TestDentistFridayAsksWhoAndTime(t *testing.T) {
	// no repeats given: an appointment defaults to once instead of asking
	s := actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "dentist"}, Slots: []actionspec.Slot{{Weekday: "fr"}}}}
	v := Validate(ctx("en"), s)
	if v.CanCommit || v.Semantic.Schedule.Kind != actionspec.ScheduleKindAppointment {
		t.Fatalf("%+v", v)
	}
	if len(v.Questions) != 1 || !strings.Contains(v.Questions[0].Text, "Who is dentist for, and what time") || hasCode(v, CodeRecurrenceUnknown) {
		t.Fatalf("%+v", v.Questions)
	}
	full := actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "стоматолог", Language: "ru"}, Contacts: []actionspec.ContactRef{{Mention: "Василисы"}}, Slots: []actionspec.Slot{{Weekday: "fr", Time: "16:30", Repeats: "once"}}}}
	v = Validate(ctx("ru"), full)
	if !v.CanCommit || v.Semantic.Schedule.Contacts[0].ContactID != "vasilisa" {
		t.Fatalf("%+v", v.Issues)
	}
}

func TestScheduleDuplicateAsksAndOverride(t *testing.T) {
	s := actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "swimming"}, Contacts: []actionspec.ContactRef{{Mention: "Alice"}}, Slots: []actionspec.Slot{{Weekday: "th", Time: "17:00", Repeats: "weekly"}}}}
	v := Validate(ctx("en"), s)
	if v.CanCommit || !hasCode(v, CodeDuplicateHappening) {
		t.Fatalf("%+v", v.Issues)
	}
	s.Overrides = []string{CodeDuplicateHappening}
	if v = Validate(ctx("en"), s); !v.CanCommit {
		t.Fatalf("%+v", v.Issues)
	}
	c := ctx("en")
	c.CommittedHappeningID = "h1"
	s.Overrides = nil
	if v = Validate(c, s); !v.CanCommit {
		t.Fatalf("%+v", v.Issues)
	}
}

func TestScheduleExceptions(t *testing.T) {
	s := actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "basketball"}, Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}}, Repeats: "weekly",
		Slots: []actionspec.Slot{{Weekday: "sa", Time: "10:00"}}, Exceptions: []actionspec.Exception{{Weekday: "sa", Cancel: true}, {Weekday: "mo", Time: "11:00"}}}}
	v := Validate(ctx("en"), s)
	if v.CanCommit || !hasCode(v, CodeExceptionNoSlot) || hasCode(v, CodeUnsupported) {
		t.Fatalf("%+v", v.Issues)
	}
	if v.Semantic.Schedule.Exceptions[0].ResolvedDate != "2026-09-12" {
		t.Fatal(v.Semantic.Schedule.Exceptions[0])
	}
	moved := actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "basketball"}, Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}}, Repeats: "weekly",
		Slots: []actionspec.Slot{{Weekday: "sa", Time: "10:00"}}, Exceptions: []actionspec.Exception{{Weekday: "sa", Time: "11:00"}}}}
	if v = Validate(ctx("en"), moved); !v.CanCommit || v.Semantic.Schedule.Exceptions[0].Time != "11:00" {
		t.Fatalf("%+v", v.Issues)
	}
}

func TestBirthday(t *testing.T) {
	v := Validate(ctx("en"), actionspec.Semantic{Birthday: &actionspec.Birthday{Contact: &actionspec.ContactRef{Mention: "Vanya"}, Date: &actionspec.DateRef{Weekday: "fr"}}})
	if !v.CanCommit || v.Semantic.Birthday.Date.Resolved != "2026-09-11" || v.Semantic.Birthday.Contact.ContactID != "vanya" {
		t.Fatalf("%+v %+v", v.Issues, v.Semantic.Birthday)
	}
	if len(v.Questions) != 1 || v.Questions[0].Blocking {
		t.Fatalf("year should be a non-blocking question: %+v", v.Questions)
	}
	ru := Validate(ctx("ru"), actionspec.Semantic{Birthday: &actionspec.Birthday{Contact: &actionspec.ContactRef{Mention: "Вани"}, Date: &actionspec.DateRef{Text: "в пятницу"}}})
	if !ru.CanCommit || ru.Semantic.Birthday.Date.Resolved != "2026-09-11" {
		t.Fatalf("%+v", ru.Issues)
	}
}

func TestInvalidInputs(t *testing.T) {
	v := Validate(ctx("en"), actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "x"}, Contacts: []actionspec.ContactRef{{Mention: "Alice"}}, Slots: []actionspec.Slot{{Weekday: "someday", Time: "10:00"}}}})
	if v.Status != StatusInvalid {
		t.Fatalf("%+v", v)
	}
	v = Validate(ctx("en"), actionspec.Semantic{})
	if v.Status != StatusInvalid || !hasCode(v, CodeKindUnknown) {
		t.Fatalf("%+v", v)
	}
}

func hasCode(v Validation, code string) bool {
	for _, i := range v.Issues {
		if i.Code == code {
			return true
		}
	}
	return false
}
