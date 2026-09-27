package actionspec

import (
	"reflect"
	"testing"
)

func TestModelHelpers(t *testing.T) {
	// IsKnownKind
	for _, k := range KnownKinds {
		if !IsKnownKind(k) {
			t.Fatalf("expected known kind %s", k)
		}
	}
	if IsKnownKind("unknown") {
		t.Fatal("expected false for unknown kind")
	}

	// ContactRef.Key
	cID := ContactRef{ContactID: "c123"}
	if cID.Key() != "id:c123" {
		t.Fatalf("unexpected key: %s", cID.Key())
	}
	cMention := ContactRef{Mention: "  Alice  "}
	if cMention.Key() != "mention:alice" {
		t.Fatalf("unexpected key: %s", cMention.Key())
	}

	// Slot.Key
	sDate := Slot{Date: "2026-10-01"}
	if sDate.Key() != "2026-10-01" {
		t.Fatalf("unexpected key: %s", sDate.Key())
	}
	sWk := Slot{Weekday: "mo"}
	if sWk.Key() != "mo" {
		t.Fatalf("unexpected key: %s", sWk.Key())
	}

	// Exception.Key
	eDate := Exception{Date: "2026-10-02"}
	if eDate.Key() != "2026-10-02" {
		t.Fatalf("unexpected key: %s", eDate.Key())
	}
	eWk := Exception{Weekday: "tu"}
	if eWk.Key() != "tu" {
		t.Fatalf("unexpected key: %s", eWk.Key())
	}

	// InferKind
	sExplicit := Semantic{Kind: KindClear}
	if sExplicit.InferKind() != KindClear {
		t.Fatalf("expected KindClear, got %s", sExplicit.InferKind())
	}
	sEmpty := Semantic{}
	if sEmpty.InferKind() != "" {
		t.Fatalf("expected empty kind, got %s", sEmpty.InferKind())
	}
	sBday := Semantic{Birthday: &Birthday{}}
	if sBday.InferKind() != KindBirthday {
		t.Fatalf("expected KindBirthday, got %s", sBday.InferKind())
	}
	sSched := Semantic{Schedule: &Schedule{}}
	if sSched.InferKind() != KindSchedule {
		t.Fatalf("expected KindSchedule, got %s", sSched.InferKind())
	}
	sBuy := Semantic{Operations: []Operation{{}}}
	if sBuy.InferKind() != KindBuy {
		t.Fatalf("expected KindBuy, got %s", sBuy.InferKind())
	}
}

func TestMergeScheduleAndExceptions(t *testing.T) {
	base := Semantic{
		Schedule: &Schedule{
			Activity:        &Text{Text: "Gym"},
			Kind:            ScheduleKindActivity,
			Repeats:         RepeatWeekly,
			DurationMinutes: 60,
			Slots: []Slot{
				{Weekday: "mo", Time: "10:00", DurationMinutes: 45, Repeats: RepeatWeekly, Date: "2026-09-07"},
			},
			Exceptions: []Exception{
				{Weekday: "mo", Date: "2026-09-07", Time: "11:00", Cancel: false, ResolvedDate: "2026-09-07"},
			},
		},
	}
	patch := Semantic{
		Schedule: &Schedule{
			Provider:        &Text{Text: "Coach Bob", Language: "en", Localized: map[string]string{"ru": "Тренер"}},
			Kind:            ScheduleKindAppointment,
			Repeats:         RepeatOnce,
			DurationMinutes: 90,
			Slots: []Slot{
				{Weekday: "mo", Time: "12:00", DurationMinutes: 90, Repeats: RepeatOnce, Date: "2026-09-08"},
			},
			Exceptions: []Exception{
				{Weekday: "mo", Date: "2026-09-14", Time: "12:00", Cancel: true},
				{Weekday: "we", Cancel: true},
			},
		},
	}
	out := Merge(base, patch)
	if out.Schedule.Kind != ScheduleKindAppointment {
		t.Fatalf("expected ScheduleKindAppointment: %s", out.Schedule.Kind)
	}
	if out.Schedule.Repeats != RepeatOnce || out.Schedule.DurationMinutes != 90 {
		t.Fatalf("unexpected defaults: %+v", out.Schedule)
	}
	if out.Schedule.Provider.Text != "Coach Bob" {
		t.Fatalf("unexpected provider: %+v", out.Schedule.Provider)
	}
	if len(out.Schedule.Exceptions) != 3 {
		t.Fatalf("expected 3 exceptions, got %d", len(out.Schedule.Exceptions))
	}
	// Verify clearing resolved on exceptions
	if out.Schedule.Exceptions[0].ResolvedDate != "" {
		t.Fatalf("expected ResolvedDate cleared: %+v", out.Schedule.Exceptions[0])
	}

	// Test mergeSchedule when base.Activity is nil and base.Provider is not nil
	baseNoAct := Semantic{Schedule: &Schedule{Provider: &Text{Text: "Old Provider"}}}
	patchAct := Semantic{Schedule: &Schedule{
		Activity: &Text{Text: "Running"},
		Provider: &Text{Text: "New Provider", Localized: map[string]string{"es": "Nuevo"}},
	}}
	outAct := Merge(baseNoAct, patchAct)
	if outAct.Schedule.Activity.Text != "Running" || outAct.Schedule.Provider.Text != "New Provider" {
		t.Fatalf("unexpected schedule: %+v", outAct.Schedule)
	}

	// Test slot merging with Weekday
	baseSlot := Semantic{Schedule: &Schedule{Slots: []Slot{{Weekday: "tu", Time: "08:00"}}}}
	patchSlot := Semantic{Schedule: &Schedule{Slots: []Slot{{Weekday: "tu", DurationMinutes: 30}}}}
	outSlot := Merge(baseSlot, patchSlot)
	if outSlot.Schedule.Slots[0].DurationMinutes != 30 {
		t.Fatalf("unexpected slot: %+v", outSlot.Schedule.Slots[0])
	}

	// Test slot merging with Date
	baseDateSlot := Semantic{Schedule: &Schedule{Slots: []Slot{{Date: "2026-09-10", Time: "10:00"}}}}
	patchDateSlot := Semantic{Schedule: &Schedule{Slots: []Slot{{Date: "2026-09-10", Time: "11:00"}}}}
	outDateSlot := Merge(baseDateSlot, patchDateSlot)
	if outDateSlot.Schedule.Slots[0].Time != "11:00" {
		t.Fatalf("unexpected date slot: %+v", outDateSlot.Schedule.Slots[0])
	}

	// Test exception matching existing key
	baseEx := Semantic{Schedule: &Schedule{
		Exceptions: []Exception{
			{Date: "2026-09-07", Time: "10:00", Cancel: false},
			{Weekday: "we", Time: "11:00", Cancel: false},
		},
	}}
	patchEx := Semantic{Schedule: &Schedule{
		Exceptions: []Exception{
			{Date: "2026-09-07", Weekday: "mo", Time: "12:00", Cancel: true},
			{Weekday: "we", Time: "13:00", Cancel: true},
		},
	}}
	outEx := Merge(baseEx, patchEx)
	if outEx.Schedule.Exceptions[0].Time != "12:00" || outEx.Schedule.Exceptions[0].Weekday != "mo" || !outEx.Schedule.Exceptions[0].Cancel {
		t.Fatalf("unexpected merged exception: %+v", outEx.Schedule.Exceptions[0])
	}
	if outEx.Schedule.Exceptions[1].Time != "13:00" || !outEx.Schedule.Exceptions[1].Cancel {
		t.Fatalf("unexpected merged exception: %+v", outEx.Schedule.Exceptions[1])
	}
}

func TestMergeTextsAndContacts(t *testing.T) {
	base := Semantic{
		Operations: []Operation{
			{
				Verb:   "add",
				ListID: "groceries",
				Objects: []Text{
					{Text: "Apple", Language: "en", Localized: map[string]string{"fr": "pomme"}, Quantity: 2, Unit: "kg"},
				},
				Contacts: []ContactRef{
					{Mention: "Alice", Relation: "sister", ContactID: "c_alice"},
					{Mention: "Bob"},
				},
			},
		},
	}
	patch := Semantic{
		Operations: []Operation{
			{
				Verb:   "buy",
				ListID: "supermarket",
				Objects: []Text{
					{Text: "apple", Language: "en", Localized: map[string]string{"ru": "яблоко"}, Quantity: 5, Unit: "lbs"},
				},
				Contacts: []ContactRef{
					{Mention: "alice", Relation: "friend"},
					{ContactID: "c_bob", Mention: "Bob"},
				},
			},
		},
	}
	out := Merge(base, patch)
	op := out.Operations[0]
	if op.Verb != "buy" || op.ListID != "supermarket" {
		t.Fatalf("unexpected op verb/list: %+v", op)
	}
	if op.Objects[0].Quantity != 5 || op.Objects[0].Unit != "lbs" {
		t.Fatalf("unexpected object: %+v", op.Objects[0])
	}
	if op.Objects[0].Localized["ru"] != "яблоко" || op.Objects[0].Localized["fr"] != "pomme" {
		t.Fatalf("unexpected localized: %+v", op.Objects[0].Localized)
	}
	if len(op.Contacts) != 2 {
		t.Fatalf("expected 2 contacts: %+v", op.Contacts)
	}

	// Test mergeText when base.Localized == nil
	baseNoLoc := Semantic{Operations: []Operation{{Objects: []Text{{Text: "Orange"}}}}}
	patchLoc := Semantic{Operations: []Operation{{Objects: []Text{{Text: "orange", Localized: map[string]string{"ru": "апельсин"}}}}}}
	outLoc := Merge(baseNoLoc, patchLoc)
	if outLoc.Operations[0].Objects[0].Localized["ru"] != "апельсин" {
		t.Fatalf("unexpected loc: %+v", outLoc.Operations[0].Objects[0])
	}

	// Test sameContact with mismatched ContactIDs
	c1 := ContactRef{ContactID: "id1", Mention: "Same"}
	c2 := ContactRef{ContactID: "id2", Mention: "Same"}
	if sameContact(c1, c2) {
		t.Fatal("expected false for different contact IDs")
	}
}

func TestMergeBirthdayAndNilBase(t *testing.T) {
	// Base with nil Schedule and Birthday, patch has Schedule and Birthday
	baseEmpty := Semantic{}
	patch := Semantic{
		Schedule: &Schedule{Activity: &Text{Text: "Yoga"}},
		Birthday: &Birthday{
			Contact: &ContactRef{Mention: "Charlie"},
			Date:    &DateRef{Date: "1990-05-15"},
			Year:    1990,
		},
		Overrides: []string{"issue1", "issue2"},
	}
	out := Merge(baseEmpty, patch)
	if out.Schedule == nil || out.Schedule.Activity.Text != "Yoga" {
		t.Fatalf("unexpected schedule: %+v", out.Schedule)
	}
	if out.Birthday == nil || out.Birthday.Contact.Mention != "Charlie" || out.Birthday.Year != 1990 {
		t.Fatalf("unexpected birthday: %+v", out.Birthday)
	}
	if !reflect.DeepEqual(out.Overrides, []string{"issue1", "issue2"}) {
		t.Fatalf("unexpected overrides: %+v", out.Overrides)
	}

	// Duplicate overrides
	patch2 := Semantic{
		Overrides: []string{"issue2", "issue3"},
		Birthday: &Birthday{
			Contact: &ContactRef{Mention: "Charlie", ContactID: "c_charlie"},
			Date:    &DateRef{Date: "1990-05-16"},
			Year:    1991,
		},
	}
	out2 := Merge(out, patch2)
	if len(out2.Overrides) != 3 {
		t.Fatalf("expected 3 overrides, got %+v", out2.Overrides)
	}
	if out2.Birthday.Contact.ContactID != "c_charlie" || out2.Birthday.Year != 1991 || out2.Birthday.Date.Date != "1990-05-16" {
		t.Fatalf("unexpected merged birthday: %+v", out2.Birthday)
	}

	// mergeBirthday with base having nil Contact
	baseBdayNoContact := Semantic{Birthday: &Birthday{}}
	patchBdayContact := Semantic{Birthday: &Birthday{Contact: &ContactRef{Mention: "Dan"}}}
	outBdayNoContact := Merge(baseBdayNoContact, patchBdayContact)
	if outBdayNoContact.Birthday.Contact.Mention != "Dan" {
		t.Fatalf("unexpected birthday: %+v", outBdayNoContact.Birthday)
	}
}

func TestIdentityAllBranches(t *testing.T) {
	s := Semantic{
		Kind: KindBuy,
		Operations: []Operation{
			{
				Deadline: &DateRef{
					Before: &Anchor{
						BirthdayOf: &ContactRef{Mention: "Alice", ContactID: "c_alice"},
						NextOccurrenceOf: &OccurrenceRef{
							Contact: &ContactRef{Mention: "Bob", ContactID: "c_bob"},
						},
					},
				},
			},
		},
		Schedule: &Schedule{
			Contacts: []ContactRef{{Mention: "Carol", ContactID: "c_carol"}},
		},
		Birthday: &Birthday{
			Contact: &ContactRef{Mention: "Dave", ContactID: "c_dave"},
		},
	}
	id := Identity(s)
	if id.Operations[0].Deadline.Before.BirthdayOf.ContactID != "" {
		t.Fatal("expected stripped BirthdayOf ContactID")
	}
	if id.Operations[0].Deadline.Before.NextOccurrenceOf.Contact.ContactID != "" {
		t.Fatal("expected stripped NextOccurrenceOf ContactID")
	}
	if id.Schedule.Contacts[0].ContactID != "" {
		t.Fatal("expected stripped Schedule contact ID")
	}
	if id.Birthday.Contact.ContactID != "" {
		t.Fatal("expected stripped Birthday contact ID")
	}

	// BirthdayOf without Mention (ID only)
	sIDOnly := Semantic{
		Operations: []Operation{
			{
				Deadline: &DateRef{
					Before: &Anchor{
						BirthdayOf: &ContactRef{ContactID: "c_alice"},
					},
				},
			},
		},
	}
	idIDOnly := Identity(sIDOnly)
	if idIDOnly.Operations[0].Deadline.Before.BirthdayOf.ContactID != "c_alice" {
		t.Fatal("expected preserved BirthdayOf ContactID when mention is empty")
	}
}
