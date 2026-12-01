// Package actionspec defines the language-independent semantic model of a
// Sneat.ai action and the machine-readable schema that describes it.
//
// The model is what an AI agent submits: a decomposition of an utterance into
// operations, objects, contacts and temporal structure. Text objects keep the
// original wording and language; everything structural (kinds, IDs, dates,
// recurrence, grouping) is language-neutral and authoritative.
//
// The package is deliberately free of persistence and transport concerns so the
// same types serve the HTTP API, the CLI, tests and the skill documentation.
package actionspec

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
)

// Kind enumerates the action kinds supported by the MVP.
type Kind string

const (
	// KindBuy adds shopping items (Listus), optionally for contacts and by a deadline.
	KindBuy Kind = "buy"
	// KindSchedule creates or amends a one-off or recurring happening (Calendarius).
	KindSchedule Kind = "schedule"
	// KindBirthday records a contact's birthday (Contactus + Calendarius).
	KindBirthday Kind = "birthday"
	// KindClear removes every item from a Listus list. Destructive and never
	// inferred: only an explicit "clear <list>" produces it.
	KindClear Kind = "clear"
)

// KnownKinds lists every supported kind, in documentation order.
var KnownKinds = []Kind{KindBuy, KindSchedule, KindBirthday, KindClear}

// IsKnownKind reports whether k is supported.
func IsKnownKind(k Kind) bool {
	for _, known := range KnownKinds {
		if known == k {
			return true
		}
	}
	return false
}

// Semantic is the full semantic candidate of one action. Exactly one of the
// kind-specific sections is meaningful for a given Kind; the others are
// ignored by validation and commit.
type Semantic struct {
	Kind Kind `json:"kind,omitempty"`
	// Operations carries the grouped objects/contacts/deadline of a buy action.
	// Grouping is preserved: "shoes for Alice and a basketball for Vasilisa" is
	// two operations, "shoes and socks for Alice and Vasilisa" is one.
	Operations []Operation `json:"operations,omitempty"`
	Schedule   *Schedule   `json:"schedule,omitempty"`
	Birthday   *Birthday   `json:"birthday,omitempty"`
	// Overrides lists validation issue codes the user explicitly accepted
	// (e.g. "duplicate_happening" after "add it anyway"). Union-merged.
	Overrides []string `json:"overrides,omitempty"`
}

// Text is a semantic object in the user's own words. Text and Language are
// authoritative; Localized is derived and may be imperfect.
type Text struct {
	Text      string            `json:"text"`
	Language  string            `json:"language,omitempty"`
	Localized map[string]string `json:"localized,omitempty"`
	// Quantity and Unit are only meaningful for shopping objects.
	Quantity float64 `json:"quantity,omitempty"`
	Unit     string  `json:"unit,omitempty"`
}

// ContactRef references a person. The agent supplies Mention (and optionally
// Relation); Sneat resolves ContactID from the Space's relationship graph.
// An agent may also pass ContactID directly when it already knows it.
type ContactRef struct {
	Mention string `json:"mention,omitempty"`
	// Relation is a relationship word when the mention is one: mother, father,
	// spouse, child, self. The resolver also detects these from Mention.
	Relation  string `json:"relation,omitempty"`
	ContactID string `json:"contactID,omitempty"`
	// Title is filled by resolution (display name); agents never need to set it.
	Title string `json:"title,omitempty"`
}

// Key returns the identity used when merging patches: the contact ID when
// known, otherwise the normalized mention.
func (c ContactRef) Key() string {
	if c.ContactID != "" {
		return "id:" + c.ContactID
	}
	return "mention:" + strings.ToLower(strings.TrimSpace(c.Mention))
}

// DateRef is a point or bound in time as extracted from language. Exactly one
// of Date, Weekday, Relative, Before or Text should be set; Sneat resolves it
// to an absolute Resolved date using the Space timezone and "now".
type DateRef struct {
	// Date is an absolute ISO date YYYY-MM-DD.
	Date string `json:"date,omitempty"`
	// Weekday is a two-letter code mo|tu|we|th|fr|sa|su meaning the next such
	// day (today counts if still ahead).
	Weekday string `json:"weekday,omitempty"`
	// Relative is one of today|tomorrow|end_of_week|end_of_month|end_of_year.
	Relative string `json:"relative,omitempty"`
	// Before anchors the date to another entity (cross-domain deadlines).
	Before *Anchor `json:"before,omitempty"`
	// Text is a free-form fallback ("до пятницы") when the agent could not
	// structure the date; Sneat parses a small bilingual vocabulary.
	Text string `json:"text,omitempty"`
	// Resolved is filled by validation: the absolute date, never set by agents.
	Resolved string `json:"resolved,omitempty"`
}

// IsZero reports whether no date information is present.
func (d *DateRef) IsZero() bool {
	return d == nil || (d.Date == "" && d.Weekday == "" && d.Relative == "" && d.Before == nil && d.Text == "")
}

// Anchor is a cross-domain temporal anchor.
type Anchor struct {
	// BirthdayOf resolves to the contact's next birthday (from their DoB or a
	// birthday happening).
	BirthdayOf *ContactRef `json:"birthdayOf,omitempty"`
	// NextOccurrenceOf resolves to the next occurrence of a matching happening.
	NextOccurrenceOf *OccurrenceRef `json:"nextOccurrenceOf,omitempty"`
}

// OccurrenceRef identifies a happening by activity text and optional contact.
type OccurrenceRef struct {
	Activity *Text       `json:"activity,omitempty"`
	Contact  *ContactRef `json:"contact,omitempty"`
}

// Operation is one grouped unit of a buy action.
type Operation struct {
	// Verb defaults to "buy".
	Verb     string       `json:"verb,omitempty"`
	Objects  []Text       `json:"objects,omitempty"`
	Contacts []ContactRef `json:"contacts,omitempty"`
	Deadline *DateRef     `json:"deadline,omitempty"`
	// ListID is the Listus list key ("buy!groceries"); inferred when absent.
	ListID string `json:"listID,omitempty"`
}

// ScheduleKind enumerates happening kinds the MVP creates.
type ScheduleKind string

const (
	ScheduleKindActivity    ScheduleKind = "activity"
	ScheduleKindAppointment ScheduleKind = "appointment"
	ScheduleKindEvent       ScheduleKind = "event"
)

// Schedule describes a happening: an activity/appointment/event with one or
// more time slots and the contacts it is for.
type Schedule struct {
	Activity *Text        `json:"activity,omitempty"`
	Kind     ScheduleKind `json:"kind,omitempty"`
	Contacts []ContactRef `json:"contacts,omitempty"`
	// Provider is a free-text service provider ("dentist") when it is not a
	// contact; it becomes part of the title.
	Provider *Text `json:"provider,omitempty"`
	// Repeats is a default applied to slots that do not state their own.
	Repeats string `json:"repeats,omitempty"`
	// DurationMinutes is a default for slots without their own.
	DurationMinutes int    `json:"durationMinutes,omitempty"`
	Slots           []Slot `json:"slots,omitempty"`
	// Exceptions are per-date deviations of a recurring schedule
	// ("not this Saturday", "this Saturday at 11").
	Exceptions []Exception `json:"exceptions,omitempty"`
}

// Repeat values.
const (
	RepeatOnce   = "once"
	RepeatWeekly = "weekly"
)

// Slot is one time slot. Weekday XOR Date identifies it inside a schedule.
type Slot struct {
	Weekday string `json:"weekday,omitempty"`
	Date    string `json:"date,omitempty"`
	// Time is HH:MM (24h). Sneat also accepts "6pm", "4:30pm", "18".
	Time            string `json:"time,omitempty"`
	DurationMinutes int    `json:"durationMinutes,omitempty"`
	// Repeats is once|weekly. Empty means unknown, which validation asks about
	// when the slot is given by weekday.
	Repeats string `json:"repeats,omitempty"`
	// Resolved fields are filled by validation.
	ResolvedDate string `json:"resolvedDate,omitempty"`
	ResolvedTime string `json:"resolvedTime,omitempty"`
}

// Key returns the slot identity used for merging and for Calendarius slot IDs.
func (s Slot) Key() string {
	if s.Date != "" {
		return s.Date
	}
	return s.Weekday
}

// Exception is a per-date deviation from a recurring slot.
type Exception struct {
	// Weekday selects the slot; Date (or Relative "this_week") selects the
	// occurrence. When only Weekday is given the next occurrence is meant.
	Weekday string `json:"weekday,omitempty"`
	Date    string `json:"date,omitempty"`
	Cancel  bool   `json:"cancel,omitempty"`
	Time    string `json:"time,omitempty"`
	// ResolvedDate is filled by validation.
	ResolvedDate string `json:"resolvedDate,omitempty"`
}

// Key returns the exception identity used for merging.
func (e Exception) Key() string {
	if e.Date != "" {
		return e.Date
	}
	return e.Weekday
}

// Birthday records a contact's birthday.
type Birthday struct {
	Contact *ContactRef `json:"contact,omitempty"`
	Date    *DateRef    `json:"date,omitempty"`
	// Year is the birth year when the user stated it (or an age).
	Year int `json:"year,omitempty"`
}

// ParseSemantic decodes JSON into a Semantic, rejecting unknown fields so
// model drift surfaces as an error instead of silently dropped data.
func ParseSemantic(data []byte) (Semantic, error) {
	var s Semantic
	dec := jsontext.NewDecoder(strings.NewReader(string(data)))
	if err := json.UnmarshalDecode(dec, &s, jsonv1.DefaultOptionsV1(), json.RejectUnknownMembers(true)); err != nil {
		return Semantic{}, fmt.Errorf("semantic JSON is not valid: %w", err)
	}
	return s, nil
}

// Clone returns a deep copy.
func (s Semantic) Clone() Semantic {
	data, _ := json.Marshal(s, jsonv1.DefaultOptionsV1())
	var out Semantic
	_ = json.Unmarshal(data, &out, jsonv1.DefaultOptionsV1())
	return out
}

// InferKind guesses the kind from which sections are populated when the agent
// did not state it.
func (s Semantic) InferKind() Kind {
	if s.Kind != "" {
		return s.Kind
	}
	switch {
	case s.Birthday != nil:
		return KindBirthday
	case s.Schedule != nil:
		return KindSchedule
	case len(s.Operations) > 0:
		return KindBuy
	}
	return ""
}
