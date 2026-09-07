package actionspec

import "testing"

func TestMergeCorrectsScalarsAndKeysSlots(t *testing.T) {
	base := Semantic{Kind: KindSchedule, Schedule: &Schedule{
		Activity: &Text{Text: "basketball", Language: "en"},
		Contacts: []ContactRef{{Mention: "Vasilisa"}},
		Slots:    []Slot{{Weekday: "fr", Time: "18:00"}},
	}}
	patch := Semantic{Schedule: &Schedule{Slots: []Slot{{Weekday: "fr", Time: "19:00", Repeats: RepeatWeekly}, {Weekday: "sa", Time: "10:00"}}}}
	out := Merge(base, patch)
	if len(out.Schedule.Slots) != 2 {
		t.Fatalf("slots: %+v", out.Schedule.Slots)
	}
	if out.Schedule.Slots[0].Time != "19:00" || out.Schedule.Slots[0].Repeats != RepeatWeekly {
		t.Fatalf("fr slot not corrected: %+v", out.Schedule.Slots[0])
	}
	if base.Schedule.Slots[0].Time != "18:00" {
		t.Fatal("base mutated")
	}
	if out.Schedule.Activity.Text != "basketball" || out.Schedule.Contacts[0].Mention != "Vasilisa" {
		t.Fatal("base data lost")
	}
}

func TestMergeContactsAndObjects(t *testing.T) {
	base := Semantic{Kind: KindBuy, Operations: []Operation{{Objects: []Text{{Text: "shoes"}}}}}
	out := Merge(base, Semantic{Operations: []Operation{{Contacts: []ContactRef{{Mention: "Vasilisa"}}, Deadline: &DateRef{Weekday: "fr"}}}})
	op := out.Operations[0]
	if len(op.Objects) != 1 || len(op.Contacts) != 1 || op.Deadline.Weekday != "fr" {
		t.Fatalf("%+v", op)
	}
	out = Merge(out, Semantic{Operations: []Operation{{Contacts: []ContactRef{{Mention: "vasilisa", ContactID: "c1"}}, Objects: []Text{{Text: "socks"}}}}})
	op = out.Operations[0]
	if len(op.Contacts) != 1 || op.Contacts[0].ContactID != "c1" || len(op.Objects) != 2 {
		t.Fatalf("%+v", op)
	}
	if out.Kind != KindBuy {
		t.Fatal(out.Kind)
	}
}

func TestMergeInfersKindAndClearsResolved(t *testing.T) {
	base := Semantic{Birthday: &Birthday{Contact: &ContactRef{Mention: "Vanya", Title: "Ivan"}, Date: &DateRef{Weekday: "fr", Resolved: "2026-09-11"}}}
	out := Merge(base, Semantic{Birthday: &Birthday{Year: 2015}})
	if out.Kind != KindBirthday || out.Birthday.Year != 2015 || out.Birthday.Date.Resolved != "" || out.Birthday.Contact.Title != "" {
		t.Fatalf("%+v", out.Birthday)
	}
}

func TestParseSemanticRejectsUnknownFields(t *testing.T) {
	if _, err := ParseSemantic([]byte(`{"kind":"buy","foo":1}`)); err == nil {
		t.Fatal("expected error")
	}
	s, err := ParseSemantic([]byte(`{"operations":[{"objects":[{"text":"молоко","language":"ru"}]}]}`))
	if err != nil || s.InferKind() != KindBuy {
		t.Fatal(err, s)
	}
}

func TestSchemaExamplesAreConsistent(t *testing.T) {
	sch := CurrentSchema()
	if len(sch.Fields) == 0 || len(sch.Examples) < 10 {
		t.Fatal("schema too small")
	}
	for _, ex := range sch.Examples {
		if ex.Semantic.Kind == "" && ex.Note == "" {
			t.Errorf("example %q: kind-less examples must be patches with a note", ex.Utterance)
		}
	}
}

func TestIdentityIgnoresResolution(t *testing.T) {
	a := Semantic{Kind: KindBuy, Operations: []Operation{{Objects: []Text{{Text: "shoes"}}, Contacts: []ContactRef{{Mention: "Vasilisa"}}}}}
	b := a.Clone()
	b.Operations[0].Contacts[0].ContactID, b.Operations[0].Contacts[0].Title = "v1", "Vasilisa"
	b.Operations[0].ListID = ""
	ia, ib := Identity(a), Identity(b)
	if ia.Operations[0].Contacts[0].ContactID != "" || ib.Operations[0].Contacts[0].ContactID != "" {
		t.Fatalf("%+v %+v", ia, ib)
	}
	c := Semantic{Kind: KindBuy, Operations: []Operation{{Objects: []Text{{Text: "shoes"}}, Contacts: []ContactRef{{ContactID: "v1"}}}}}
	if Identity(c).Operations[0].Contacts[0].ContactID != "v1" {
		t.Fatal("an id-only contact must keep its id")
	}
}
