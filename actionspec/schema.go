package actionspec

// Importance grades how much a field matters to the conversation. It drives
// whether validation blocks commit and whether/what the agent should ask.
type Importance string

const (
	// ImportanceRequired blocks commit while missing.
	ImportanceRequired Importance = "required"
	// ImportanceStronglyRecommended blocks commit while missing unless the
	// user explicitly declines to provide it; always asked.
	ImportanceStronglyRecommended Importance = "strongly_recommended"
	// ImportanceRecommended never blocks; asked only when nothing more
	// important is pending, and combined with other questions.
	ImportanceRecommended Importance = "recommended"
	// ImportanceOptional never blocks and is never asked proactively.
	ImportanceOptional Importance = "optional"
)

// Infer states how a missing value may be obtained without asking.
type Infer string

const (
	InferNever   Infer = "never"   // must come from the user
	InferContext Infer = "context" // resolved from Sneat data when unambiguous
	InferDefault Infer = "default" // deterministic default applies
	InferDerived Infer = "derived" // derived from another field/entity
	InferUnsafe  Infer = "unsafe"  // may be guessed but must be confirmed
)

// FieldSpec documents one field of the semantic model for machines (agents,
// CLI `sneat action schema`) and humans. Paths use JSON names; [] marks a
// repeated element.
type FieldSpec struct {
	Path        string     `json:"path"`
	Type        string     `json:"type"`
	Multiple    bool       `json:"multiple,omitempty"`
	Importance  Importance `json:"importance"`
	AskPriority int        `json:"askPriority,omitempty"` // 1 = ask first
	Infer       Infer      `json:"infer,omitempty"`
	Enum        []string   `json:"enum,omitempty"`
	Description string     `json:"description"`
	Applies     []Kind     `json:"applies,omitempty"`
}

// Schema is the machine-readable description of the semantic model.
type Schema struct {
	Version  string       `json:"version"`
	Kinds    []KindSpec   `json:"kinds"`
	Fields   []FieldSpec  `json:"fields"`
	Examples []Example    `json:"examples"`
	Policies SchemaPolicy `json:"policies"`
}

// KindSpec documents one action kind.
type KindSpec struct {
	Kind        Kind   `json:"kind"`
	Summary     string `json:"summary"`
	Commits     string `json:"commits"`
	Description string `json:"description"`
}

// Example maps an utterance to its semantic candidate.
type Example struct {
	Utterance string   `json:"utterance"`
	Language  string   `json:"language"`
	Semantic  Semantic `json:"semantic"`
	Note      string   `json:"note,omitempty"`
}

// SchemaPolicy states the protocol rules an agent must follow.
type SchemaPolicy struct {
	Lifecycle          []string `json:"lifecycle"`
	Patch              string   `json:"patch"`
	Commit             string   `json:"commit"`
	Questions          string   `json:"questions"`
	Language           string   `json:"language"`
	TextObjects        string   `json:"textObjects"`
	ContactResolution  string   `json:"contactResolution"`
	TemporalResolution string   `json:"temporalResolution"`
}

// SchemaVersion is bumped on every incompatible change of the semantic model.
const SchemaVersion = "1"

var weekdays = []string{"mo", "tu", "we", "th", "fr", "sa", "su"}

// CurrentSchema returns the schema of the semantic model in this build.
func CurrentSchema() Schema {
	return Schema{
		Version: SchemaVersion,
		Kinds: []KindSpec{
			{Kind: KindBuy, Summary: "Add things to buy (shopping list)", Commits: "Listus items in a buy list",
				Description: "Objects to buy, optionally for one or more contacts and by a deadline. Preserve grouping: use one operation per (objects, contacts) group."},
			{Kind: KindSchedule, Summary: "Schedule an activity, appointment or event", Commits: "one Calendarius happening (single or recurring with one slot per weekday)",
				Description: "An activity/appointment/event for contacts with one or more slots. Several weekday slots with different times are ONE schedule."},
			{Kind: KindBirthday, Summary: "Record a contact's birthday", Commits: "contact dob (if year known) + a birthday event in the calendar",
				Description: "Birthday of a contact on a date."},
			{Kind: KindClear, Summary: "Remove every item from a list", Commits: "deletion of all items in one Listus list",
				Description: "Only for an explicit instruction to empty a list (\"clear groceries\"). Name the list in operations[0].listID when the user named one; leave it out for the default shopping list. Never use this to remove a single item."},
		},
		Fields: []FieldSpec{
			{Path: "kind", Type: "string", Importance: ImportanceRequired, Enum: []string{"buy", "schedule", "birthday"}, Infer: InferContext, Description: "Action kind; inferred from populated sections when omitted."},
			{Path: "operations[]", Type: "object", Multiple: true, Importance: ImportanceRequired, Applies: []Kind{KindBuy}, Description: "Grouped buy operations."},
			{Path: "operations[].objects[]", Type: "text", Multiple: true, Importance: ImportanceRequired, AskPriority: 1, Infer: InferNever, Applies: []Kind{KindBuy}, Description: "Things to buy in the user's words (text, language, optional localized, quantity, unit)."},
			{Path: "operations[].contacts[]", Type: "contact", Multiple: true, Importance: ImportanceOptional, AskPriority: 2, Infer: InferContext, Applies: []Kind{KindBuy}, Description: "Who the objects are for. Mentions are resolved by Sneat; ambiguity is asked."},
			{Path: "operations[].deadline", Type: "date", Importance: ImportanceOptional, Infer: InferDerived, Applies: []Kind{KindBuy}, Description: "By when: absolute date, weekday, relative token, or an anchor (birthdayOf, nextOccurrenceOf)."},
			{Path: "operations[].listID", Type: "string", Importance: ImportanceOptional, Infer: InferDefault, Applies: []Kind{KindBuy}, Description: "Listus list key; defaults to buy!groceries."},
			{Path: "schedule.activity", Type: "text", Importance: ImportanceRequired, AskPriority: 1, Infer: InferNever, Applies: []Kind{KindSchedule}, Description: "What happens (basketball, dentist)."},
			{Path: "schedule.kind", Type: "string", Importance: ImportanceOptional, Enum: []string{"activity", "appointment", "event"}, Infer: InferContext, Applies: []Kind{KindSchedule}, Description: "Defaults: appointments for providers (dentist, doctor), activity otherwise."},
			{Path: "schedule.contacts[]", Type: "contact", Multiple: true, Importance: ImportanceStronglyRecommended, AskPriority: 2, Infer: InferContext, Applies: []Kind{KindSchedule}, Description: "Who takes part. Asked when unknown and the Space has several people."},
			{Path: "schedule.provider", Type: "text", Importance: ImportanceOptional, Applies: []Kind{KindSchedule}, Description: "Service provider text when not a contact (dentist)."},
			{Path: "schedule.slots[]", Type: "slot", Multiple: true, Importance: ImportanceRequired, AskPriority: 1, Infer: InferNever, Applies: []Kind{KindSchedule}, Description: "One slot per weekday or date. Different times on different weekdays are separate slots of the same schedule."},
			{Path: "schedule.slots[].weekday", Type: "string", Importance: ImportanceRequired, Enum: weekdays, Applies: []Kind{KindSchedule}, Description: "Weekday code (or use date)."},
			{Path: "schedule.slots[].date", Type: "string", Importance: ImportanceRequired, Applies: []Kind{KindSchedule}, Description: "ISO date YYYY-MM-DD (or use weekday)."},
			{Path: "schedule.slots[].time", Type: "string", Importance: ImportanceStronglyRecommended, AskPriority: 3, Infer: InferUnsafe, Applies: []Kind{KindSchedule}, Description: "Start time HH:MM; 6pm, 4:30pm, 18 are accepted. Ambiguous 1-7 without am/pm is treated as afternoon with a warning."},
			{Path: "schedule.slots[].repeats", Type: "string", Importance: ImportanceStronglyRecommended, AskPriority: 3, Enum: []string{"once", "weekly"}, Infer: InferNever, Applies: []Kind{KindSchedule}, Description: "Asked when a slot is given by weekday only: every week or just once. Never inferred."},
			{Path: "schedule.slots[].durationMinutes", Type: "int", Importance: ImportanceOptional, Infer: InferDefault, Applies: []Kind{KindSchedule}, Description: "Defaults to 60."},
			{Path: "schedule.exceptions[]", Type: "exception", Multiple: true, Importance: ImportanceOptional, Applies: []Kind{KindSchedule}, Description: "Per-date deviations of a recurring schedule: cancel this occurrence or move its time."},
			{Path: "birthday.contact", Type: "contact", Importance: ImportanceRequired, AskPriority: 1, Infer: InferContext, Applies: []Kind{KindBirthday}, Description: "Whose birthday."},
			{Path: "birthday.date", Type: "date", Importance: ImportanceRequired, AskPriority: 2, Applies: []Kind{KindBirthday}, Description: "When (weekday, date or relative)."},
			{Path: "birthday.year", Type: "int", Importance: ImportanceRecommended, AskPriority: 9, Infer: InferNever, Applies: []Kind{KindBirthday}, Description: "Birth year if stated; enables the contact's date of birth."},
		},
		Examples: examples(),
		Policies: SchemaPolicy{
			Lifecycle:          []string{"draft", "needs_input", "validated", "committed", "cancelled"},
			Patch:              "`sneat action add <actionID> --json <patch>` merges a semantic patch into the pending action: scalars replace, contacts/objects/slots merge by key. Submit only what the user added or corrected.",
			Commit:             "Commit only when validation says canCommit=true. Sneat, not the agent, decides eligibility. Committing an already committed action is idempotent; patching a committed schedule and committing again amends it.",
			Questions:          "Ask the questions Sneat returns in `questions` (already prioritised and combined); never ask about optional fields on your own.",
			Language:           "Reply in the language of the current message; else the user's preferred language; else English. Keep original wording in text objects; add localized.en (or ru) when you can.",
			TextObjects:        "text = original words, language = its language, localized = derived translations.",
			ContactResolution:  "Send mentions as written (any case/declension, nicknames, mum/dad/мама/папа). Sneat resolves against the Space; when ambiguous it returns candidates to ask about.",
			TemporalResolution: "Send structure (weekday codes, HH:MM, ISO dates, relative tokens); Sneat resolves absolute dates in the Space timezone.",
		},
	}
}

func examples() []Example {
	return []Example{
		{Utterance: "Buy shoes", Language: "en", Semantic: Semantic{Kind: KindBuy, Operations: []Operation{{Objects: []Text{{Text: "shoes", Language: "en"}}}}}},
		{Utterance: "Buy shoes and socks for Alice and Vasilisa", Language: "en", Semantic: Semantic{Kind: KindBuy, Operations: []Operation{{
			Objects: []Text{{Text: "shoes", Language: "en"}, {Text: "socks", Language: "en"}}, Contacts: []ContactRef{{Mention: "Alice"}, {Mention: "Vasilisa"}}}}}},
		{Utterance: "Buy shoes for Alice and a basketball for Vasilisa", Language: "en", Note: "grouping preserved: two operations",
			Semantic: Semantic{Kind: KindBuy, Operations: []Operation{
				{Objects: []Text{{Text: "shoes", Language: "en"}}, Contacts: []ContactRef{{Mention: "Alice"}}},
				{Objects: []Text{{Text: "basketball", Language: "en"}}, Contacts: []ContactRef{{Mention: "Vasilisa"}}}}}},
		{Utterance: "Купить Василисе баскетбольные кроссовки до конца месяца", Language: "ru", Semantic: Semantic{Kind: KindBuy, Operations: []Operation{{
			Objects:  []Text{{Text: "баскетбольные кроссовки", Language: "ru", Localized: map[string]string{"en": "basketball shoes"}}},
			Contacts: []ContactRef{{Mention: "Василисе"}}, Deadline: &DateRef{Relative: "end_of_month"}}}}},
		{Utterance: "Buy Vanya a birthday present before his birthday", Language: "en", Semantic: Semantic{Kind: KindBuy, Operations: []Operation{{
			Objects: []Text{{Text: "birthday present", Language: "en"}}, Contacts: []ContactRef{{Mention: "Vanya"}},
			Deadline: &DateRef{Before: &Anchor{BirthdayOf: &ContactRef{Mention: "Vanya"}}}}}}},
		{Utterance: "Vasilisa has basketball every Wednesday at 3pm, Friday at 6pm and Saturday at 10am", Language: "en",
			Semantic: Semantic{Kind: KindSchedule, Schedule: &Schedule{Activity: &Text{Text: "basketball", Language: "en"}, Kind: ScheduleKindActivity,
				Contacts: []ContactRef{{Mention: "Vasilisa"}}, Repeats: RepeatWeekly,
				Slots: []Slot{{Weekday: "we", Time: "15:00"}, {Weekday: "fr", Time: "18:00"}, {Weekday: "sa", Time: "10:00"}}}}},
		{Utterance: "Vasilisa basketball Friday", Language: "en", Note: "incomplete: Sneat asks for time and whether it repeats",
			Semantic: Semantic{Kind: KindSchedule, Schedule: &Schedule{Activity: &Text{Text: "basketball", Language: "en"}, Contacts: []ContactRef{{Mention: "Vasilisa"}}, Slots: []Slot{{Weekday: "fr"}}}}},
		{Utterance: "Every Friday at six", Language: "en", Note: "patch for the action above",
			Semantic: Semantic{Schedule: &Schedule{Slots: []Slot{{Weekday: "fr", Time: "18:00", Repeats: RepeatWeekly}}}}},
		{Utterance: "Actually Saturday is at 11", Language: "en", Note: "patch on the committed basketball action; commit again amends the Saturday slot",
			Semantic: Semantic{Schedule: &Schedule{Slots: []Slot{{Weekday: "sa", Time: "11:00"}}}}},
		{Utterance: "And not this Saturday", Language: "en", Note: "exception on the committed action",
			Semantic: Semantic{Schedule: &Schedule{Exceptions: []Exception{{Weekday: "sa", Cancel: true}}}}},
		{Utterance: "У Василисы стоматолог в пятницу в 16:30", Language: "ru",
			Semantic: Semantic{Kind: KindSchedule, Schedule: &Schedule{Activity: &Text{Text: "стоматолог", Language: "ru", Localized: map[string]string{"en": "dentist"}}, Kind: ScheduleKindAppointment,
				Contacts: []ContactRef{{Mention: "Василисы"}}, Slots: []Slot{{Weekday: "fr", Time: "16:30", Repeats: RepeatOnce}}}}},
		{Utterance: "Dentist Friday", Language: "en", Note: "incomplete: Sneat asks who and what time",
			Semantic: Semantic{Kind: KindSchedule, Schedule: &Schedule{Activity: &Text{Text: "dentist", Language: "en"}, Kind: ScheduleKindAppointment, Slots: []Slot{{Weekday: "fr", Repeats: RepeatOnce}}}}},
		{Utterance: "Vanya's birthday is Friday", Language: "en", Semantic: Semantic{Kind: KindBirthday, Birthday: &Birthday{Contact: &ContactRef{Mention: "Vanya"}, Date: &DateRef{Weekday: "fr"}}}},
		{Utterance: "У Вани в пятницу день рождения", Language: "ru", Semantic: Semantic{Kind: KindBirthday, Birthday: &Birthday{Contact: &ContactRef{Mention: "Вани"}, Date: &DateRef{Weekday: "fr"}}}},
		{Utterance: "Добавь Vasilisa basketball на Friday в 6pm", Language: "mixed", Note: "mixed-language input maps to the same structure",
			Semantic: Semantic{Kind: KindSchedule, Schedule: &Schedule{Activity: &Text{Text: "basketball", Language: "en"}, Contacts: []ContactRef{{Mention: "Vasilisa"}}, Slots: []Slot{{Weekday: "fr", Time: "18:00"}}}}},
	}
}
