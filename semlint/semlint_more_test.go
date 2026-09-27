package semlint

import (
	"strings"
	"testing"
	"time"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/ports"
)

func TestValidateNowIsZeroAndClear(t *testing.T) {
	// ctx.Now is zero
	c := ctx("en")
	c.Now = time.Time{}
	v := Validate(c, actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}})
	if !v.CanCommit {
		t.Fatalf("expected CanCommit with zero Now: %+v", v)
	}

	// KindClear defaults
	vClear := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindClear})
	if !vClear.CanCommit || !strings.Contains(vClear.Summary, "Remove every item") {
		t.Fatalf("unexpected clear result: %+v", vClear)
	}

	// KindClear multiple operations
	vClearMulti := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindClear, Operations: []actionspec.Operation{{}, {}}})
	if vClearMulti.CanCommit || !hasCode(vClearMulti, CodeUnsupported) {
		t.Fatalf("expected CodeUnsupported for multi clear: %+v", vClearMulti)
	}

	// KindClear with objects (unsupported)
	vClearObjs := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindClear, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}}}})
	if vClearObjs.CanCommit || !hasCode(vClearObjs, CodeUnsupported) {
		t.Fatalf("expected CodeUnsupported for clear with objects: %+v", vClearObjs)
	}

	// KindClear with explicit ListID
	vClearExplicit := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindClear, Operations: []actionspec.Operation{{ListID: "wishlist"}}})
	if !vClearExplicit.CanCommit || !strings.Contains(vClearExplicit.Summary, "wishlist") {
		t.Fatalf("expected explicit list in summary: %+v", vClearExplicit)
	}
}

func TestLintBuyEdgesAndListTitle(t *testing.T) {
	// Buy with 0 operations
	v0 := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy})
	if v0.CanCommit || !hasCode(v0, CodeMissing) {
		t.Fatalf("expected CodeMissing for 0 operations: %+v", v0)
	}

	// Buy with operation missing objects
	vNoObjs := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{}}})
	if vNoObjs.CanCommit || !hasCode(vNoObjs, CodeMissing) {
		t.Fatalf("expected CodeMissing for empty objects: %+v", vNoObjs)
	}

	// Buy with duplicate item
	vDup := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}}}})
	if !hasCode(vDup, CodeDuplicateItem) {
		t.Fatalf("expected CodeDuplicateItem: %+v", vDup)
	}

	// listTitle helpers
	if got := listTitle(nil, "groceries"); got != "groceries" {
		t.Fatalf("expected groceries, got %s", got)
	}
	if got := listTitle(nil, "buy!groceries"); got != "Groceries" {
		t.Fatalf("expected Groceries, got %s", got)
	}
}

func TestResolveContactAndDateErrors(t *testing.T) {
	// ContactID unknown
	sContact := actionspec.Semantic{
		Kind: actionspec.KindBuy,
		Operations: []actionspec.Operation{{
			Objects:  []actionspec.Text{{Text: "milk"}},
			Contacts: []actionspec.ContactRef{{ContactID: "nonexistent"}},
		}},
	}
	vContact := Validate(ctx("en"), sContact)
	if vContact.CanCommit || !hasCode(vContact, CodeContactUnknown) {
		t.Fatalf("expected CodeContactUnknown: %+v", vContact)
	}

	// Contact relation propagation
	cRel := ctx("en")
	cRel.Space.Contacts = append(cRel.Space.Contacts, ports.Contact{
		ID: "mum", Type: "person", First: "Mother", RelatedAs: "parent",
	})
	sRel := actionspec.Semantic{
		Kind: actionspec.KindBuy,
		Operations: []actionspec.Operation{{
			Objects:  []actionspec.Text{{Text: "milk"}},
			Contacts: []actionspec.ContactRef{{Mention: "mum"}},
		}},
	}
	vRel := Validate(cRel, sRel)
	if !vRel.CanCommit || vRel.Semantic.Operations[0].Contacts[0].Relation != "parent" {
		t.Fatalf("expected parent relation propagated: %+v", vRel.Semantic.Operations[0].Contacts[0])
	}

	// DateRef isZero
	l := &linter{ctx: ctx("en")}
	if l.resolveDate("p", &actionspec.DateRef{}, actionspec.ImportanceOptional) {
		t.Fatal("expected false for zero DateRef")
	}

	// Invalid Date format
	vDate := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}, Deadline: &actionspec.DateRef{Date: "invalid"}}}})
	if vDate.CanCommit || !hasCode(vDate, CodeDateInvalid) {
		t.Fatalf("expected CodeDateInvalid for date: %+v", vDate)
	}

	// Invalid Weekday
	vWd := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}, Deadline: &actionspec.DateRef{Weekday: "invalid"}}}})
	if vWd.CanCommit || !hasCode(vWd, CodeDateInvalid) {
		t.Fatalf("expected CodeDateInvalid for weekday: %+v", vWd)
	}

	// Invalid Relative token
	vRelTok := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}, Deadline: &actionspec.DateRef{Relative: "invalid"}}}})
	if vRelTok.CanCommit || !hasCode(vRelTok, CodeDateInvalid) {
		t.Fatalf("expected CodeDateInvalid for relative: %+v", vRelTok)
	}

	// Unparsed Date text
	vUnparsed := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}, Deadline: &actionspec.DateRef{Text: "unparseable garbage"}}}})
	if !hasCode(vUnparsed, CodeDateUnparsed) {
		t.Fatalf("expected CodeDateUnparsed: %+v", vUnparsed)
	}
}

func TestResolveAnchorEdges(t *testing.T) {
	// BirthdayOf unknown contact
	vBadContact := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{
		Objects:  []actionspec.Text{{Text: "gift"}},
		Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{BirthdayOf: &actionspec.ContactRef{Mention: "UnknownPerson"}}},
	}}})
	if vBadContact.CanCommit || !hasCode(vBadContact, CodeContactUnknown) {
		t.Fatalf("expected CodeContactUnknown: %+v", vBadContact)
	}

	// BirthdayOf fallback to existing happening with "birthday" in title and slot with Date
	cBdayHap := ctx("en")
	cBdayHap.Happenings = append(cBdayHap.Happenings, ports.Happening{
		ID:         "h_bday",
		Title:      "Alice birthday party",
		ContactIDs: []string{"alice"},
		Slots:      []ports.Slot{{Date: "2026-10-15"}},
	})
	vBdayHap := Validate(cBdayHap, actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{
		Objects:  []actionspec.Text{{Text: "gift"}},
		Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{BirthdayOf: &actionspec.ContactRef{Mention: "Alice"}}},
	}}})
	if !vBdayHap.CanCommit || vBdayHap.Semantic.Operations[0].Deadline.Resolved != "2026-10-15" {
		t.Fatalf("expected 2026-10-15 from birthday happening: %+v", vBdayHap.Semantic.Operations[0].Deadline)
	}

	// BirthdayOf contact without DoB and without happening
	vNoDoB := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{
		Objects:  []actionspec.Text{{Text: "gift"}},
		Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{BirthdayOf: &actionspec.ContactRef{Mention: "Alice"}}},
	}}})
	if !hasCode(vNoDoB, CodeAnchorUnresolved) {
		t.Fatalf("expected CodeAnchorUnresolved for missing birthday: %+v", vNoDoB)
	}

	// NextOccurrenceOf unknown contact
	vOccBadContact := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{
		Objects:  []actionspec.Text{{Text: "gear"}},
		Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{NextOccurrenceOf: &actionspec.OccurrenceRef{Contact: &actionspec.ContactRef{Mention: "Unknown"}}}},
	}}})
	if vOccBadContact.CanCommit || !hasCode(vOccBadContact, CodeContactUnknown) {
		t.Fatalf("expected CodeContactUnknown: %+v", vOccBadContact)
	}

	// NextOccurrenceOf matching via Localized activity and future Date slot
	cFutureSlot := ctx("ru")
	cFutureSlot.Happenings = []ports.Happening{
		{
			ID:         "h_diff_contact",
			Title:      "Плавание",
			ContactIDs: []string{"vanya"},
			Slots:      []ports.Slot{{Date: "2026-09-15"}},
		},
		{
			ID:         "h_future",
			Title:      "Плавание",
			ContactIDs: []string{"alice"},
			Slots:      []ports.Slot{{Date: "2026-09-20"}},
		},
	}
	vFuture := Validate(cFutureSlot, actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{
		Objects: []actionspec.Text{{Text: "очки"}},
		Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{NextOccurrenceOf: &actionspec.OccurrenceRef{
			Activity: &actionspec.Text{Text: "swimming", Localized: map[string]string{"ru": "плавание"}},
			Contact:  &actionspec.ContactRef{Mention: "Alice"},
		}}},
	}}})
	if !vFuture.CanCommit || vFuture.Semantic.Operations[0].Deadline.Resolved != "2026-09-20" {
		t.Fatalf("expected 2026-09-20: %+v", vFuture.Semantic.Operations[0].Deadline)
	}

	// NextOccurrenceOf no matching happening
	vNoHap := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{
		Objects:  []actionspec.Text{{Text: "gear"}},
		Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{NextOccurrenceOf: &actionspec.OccurrenceRef{Activity: &actionspec.Text{Text: "nonexistent activity"}}}},
	}}})
	if !hasCode(vNoHap, CodeAnchorUnresolved) {
		t.Fatalf("expected CodeAnchorUnresolved: %+v", vNoHap)
	}

	// titleMatches with nil activity
	if !titleMatches("Anything", nil) {
		t.Fatal("expected true for nil activity in titleMatches")
	}

	// Anchor with neither BirthdayOf nor NextOccurrenceOf
	l := &linter{ctx: ctx("en")}
	if l.resolveAnchor("p", &actionspec.DateRef{Before: &actionspec.Anchor{}}, actionspec.ImportanceOptional) {
		t.Fatal("expected false for empty Anchor")
	}
}

func TestLintScheduleEdges(t *testing.T) {
	// Schedule == nil
	vNil := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule})
	if vNil.CanCommit || !hasCode(vNil, CodeMissing) {
		t.Fatalf("expected CodeMissing: %+v", vNil)
	}

	// Activity empty
	vNoAct := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{}})
	if vNoAct.CanCommit || !hasCode(vNoAct, CodeMissing) {
		t.Fatalf("expected CodeMissing for activity: %+v", vNoAct)
	}

	// 0 contacts with single person space -> defaults to MeContactID
	cSingle := ctx("en")
	cSingle.Space.Contacts = []ports.Contact{{ID: "me", Type: "person"}}
	vMe := Validate(cSingle, actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "dentist"},
		Slots:    []actionspec.Slot{{Weekday: "fr", Time: "15:00"}},
	}})
	if !vMe.CanCommit || len(vMe.Semantic.Schedule.Contacts) != 1 || vMe.Semantic.Schedule.Contacts[0].ContactID != "me" {
		t.Fatalf("expected MeContactID assigned: %+v", vMe.Semantic.Schedule.Contacts)
	}

	// Slot with invalid weekday
	vBadWd := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "game"},
		Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
		Slots:    []actionspec.Slot{{Weekday: "invalid"}},
	}})
	if vBadWd.CanCommit || !hasCode(vBadWd, CodeDateInvalid) {
		t.Fatalf("expected CodeDateInvalid: %+v", vBadWd)
	}

	// Slot with invalid Date
	vBadDate := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "game"},
		Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
		Slots:    []actionspec.Slot{{Date: "bad-date"}},
	}})
	if vBadDate.CanCommit || !hasCode(vBadDate, CodeDateInvalid) {
		t.Fatalf("expected CodeDateInvalid: %+v", vBadDate)
	}

	// Slot with valid Date and no Weekday (derives Weekday and RepeatsOnce)
	vValidDate := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "game"},
		Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
		Slots:    []actionspec.Slot{{Date: "2026-09-11", Time: "10:00"}},
	}})
	if !vValidDate.CanCommit || vValidDate.Semantic.Schedule.Slots[0].Weekday != "fr" || vValidDate.Semantic.Schedule.Slots[0].Repeats != "once" {
		t.Fatalf("expected weekday fr and repeats once: %+v", vValidDate.Semantic.Schedule.Slots[0])
	}

	// Slot without Date and without Weekday
	vNoSlotKey := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "game"},
		Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
		Slots:    []actionspec.Slot{{Time: "10:00"}},
	}})
	if vNoSlotKey.CanCommit || !hasCode(vNoSlotKey, CodeMissing) {
		t.Fatalf("expected CodeMissing: %+v", vNoSlotKey)
	}

	// Slot with invalid Time
	vBadTime := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "game"},
		Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
		Slots:    []actionspec.Slot{{Weekday: "fr", Time: "29:00"}},
	}})
	if vBadTime.CanCommit || !hasCode(vBadTime, CodeTimeInvalid) {
		t.Fatalf("expected CodeTimeInvalid: %+v", vBadTime)
	}

	// Exception with invalid Date, valid Date without Weekday, and invalid Time
	vEx := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "game"},
		Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
		Slots:    []actionspec.Slot{{Weekday: "fr", Time: "10:00"}},
		Exceptions: []actionspec.Exception{
			{Date: "bad-date"},
			{Date: "2026-09-11", Time: "99:99"},
		},
	}})
	if vEx.CanCommit || !hasCode(vEx, CodeDateInvalid) || !hasCode(vEx, CodeTimeInvalid) {
		t.Fatalf("expected exception errors: %+v", vEx)
	}

	// Duplicate happening where overlaps returns false
	vNoOverlap := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{
		Activity: &actionspec.Text{Text: "swimming"},
		Contacts: []actionspec.ContactRef{{ContactID: "vasilisa"}}, // h1 in ctx is for alice
		Slots:    []actionspec.Slot{{Weekday: "fr", Time: "17:00"}},
	}})
	if hasCode(vNoOverlap, CodeDuplicateHappening) {
		t.Fatalf("expected no duplicate happening when contact does not overlap: %+v", vNoOverlap)
	}
}

func TestLintBirthdayAndActivityOrHelpers(t *testing.T) {
	// Birthday == nil
	vNilBday := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBirthday})
	if vNilBday.CanCommit || !hasCode(vNilBday, CodeMissing) {
		t.Fatalf("expected CodeMissing: %+v", vNilBday)
	}

	// Birthday contact missing
	vNoContact := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBirthday, Birthday: &actionspec.Birthday{Date: &actionspec.DateRef{Date: "2026-09-11"}}})
	if vNoContact.CanCommit || !hasCode(vNoContact, CodeMissing) {
		t.Fatalf("expected CodeMissing for contact: %+v", vNoContact)
	}

	// Birthday contact with Mention only (unknown contact)
	lBday := &linter{
		lang: "en",
		ctx:  ctx("en"),
		s: &actionspec.Semantic{Birthday: &actionspec.Birthday{
			Contact: &actionspec.ContactRef{Mention: "Boris"},
			Date:    &actionspec.DateRef{Date: "2026-09-11"},
		}},
	}
	sumBday := lBday.lintBirthday()
	if !strings.Contains(sumBday, "Boris") {
		t.Fatalf("expected Boris in summary: %s", sumBday)
	}

	// Birthday date isZero
	vNoDate := Validate(ctx("en"), actionspec.Semantic{Kind: actionspec.KindBirthday, Birthday: &actionspec.Birthday{
		Contact: &actionspec.ContactRef{Mention: "Vanya"},
	}})
	if vNoDate.CanCommit || !hasCode(vNoDate, CodeMissing) {
		t.Fatalf("expected CodeMissing for date: %+v", vNoDate)
	}

	// activityOr in Russian and English
	lRu := &linter{lang: "ru"}
	if got := activityOr(lRu, ""); got != "это" {
		t.Fatalf("expected 'это', got %s", got)
	}
	lEn := &linter{lang: "en"}
	if got := activityOr(lEn, ""); got != "it" {
		t.Fatalf("expected 'it', got %s", got)
	}

	// weekdayFromMessage with nil Schedule
	lNil := &linter{s: &actionspec.Semantic{}}
	if got := weekdayFromMessage(lNil, Issue{}); got != "" {
		t.Fatalf("expected empty weekdayFromMessage, got %s", got)
	}

	// dayOf helper
	now := time.Now()
	d := dayOf(now)
	if d.Hour() != 0 || d.Minute() != 0 || d.Second() != 0 {
		t.Fatalf("expected midnight, got %v", d)
	}

	// contains helper
	if contains([]string{"a"}, "b") {
		t.Fatal("expected false for missing element")
	}
}
