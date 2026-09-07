// Package semlint is the deterministic semantic linter of the Action
// Protocol. Given a semantic candidate and the Space context it resolves
// contacts and dates, finds what is missing or ambiguous, grades each finding
// by importance, composes prioritised (and combined) questions, and decides
// whether the action may be committed. Sneat, not the model, is authoritative
// about commit eligibility.
package semlint

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/i18n4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/resolve"
	"github.com/sneat-co/sneat-ai-backend/temporal"
)

// Severity of an issue.
type Severity string

const (
	SeverityError Severity = "error" // structurally invalid; must be corrected
	SeverityAsk   Severity = "ask"   // missing/ambiguous; a question is composed
	SeverityWarn  Severity = "warn"  // inferred with low confidence; user should be told
	SeverityInfo  Severity = "info"  // deterministic inference worth mentioning
)

// Issue codes.
const (
	CodeKindUnknown        = "kind_unknown"
	CodeMissing            = "missing"
	CodeContactAmbiguous   = "contact_ambiguous"
	CodeContactUnknown     = "contact_unknown"
	CodeDateInvalid        = "date_invalid"
	CodeDateUnparsed       = "date_unparsed"
	CodeTimeInvalid        = "time_invalid"
	CodeTimeAssumed        = "time_assumed"
	CodeRecurrenceUnknown  = "recurrence_unknown"
	CodeDuplicateItem      = "duplicate_item"
	CodeDuplicateHappening = "duplicate_happening"
	CodeAnchorUnresolved   = "anchor_unresolved"
	CodeExceptionNoSlot    = "exception_no_slot"
	CodeDefaultApplied     = "default_applied"
	CodeUnsupported        = "unsupported"
)

// Option is one clarification choice.
type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Issue is one validator finding.
type Issue struct {
	Code       string                `json:"code"`
	Severity   Severity              `json:"severity"`
	Path       string                `json:"path,omitempty"`
	Importance actionspec.Importance `json:"importance,omitempty"`
	Message    string                `json:"message"`
	Options    []Option              `json:"options,omitempty"`
	Priority   int                   `json:"priority,omitempty"`
}

// Question is a user-facing question, possibly covering several issues.
type Question struct {
	Text     string   `json:"text"`
	Paths    []string `json:"paths,omitempty"`
	Options  []Option `json:"options,omitempty"`
	Blocking bool     `json:"blocking"`
}

// Status of a validated action.
type Status string

const (
	StatusInvalid    Status = "invalid"
	StatusNeedsInput Status = "needs_input"
	StatusValidated  Status = "validated"
)

// Validation is the deterministic feedback returned to the agent.
type Validation struct {
	Status    Status     `json:"status"`
	CanCommit bool       `json:"canCommit"`
	Language  string     `json:"language"`
	Issues    []Issue    `json:"issues,omitempty"`
	Questions []Question `json:"questions,omitempty"`
	// Summary states what commit will do, in the response language.
	Summary string `json:"summary,omitempty"`
	// Semantic is the candidate with resolved values filled in.
	Semantic actionspec.Semantic `json:"semantic"`
}

// Context is the Space context validation runs against.
type Context struct {
	Now      time.Time
	Language string // response language (en|ru)
	Space    resolve.Space
	Lists    []ports.ListBrief
	// ListItems gives the active items of a list for duplicate detection; nil-safe.
	ListItems  func(listID string) []ports.ListItem
	Happenings []ports.Happening
	// CommittedHappeningID is set when validating an amendment of an action
	// that already created this happening; it is excluded from duplicate checks.
	CommittedHappeningID string
}

// DefaultListID is the shopping list used when none is stated.
const DefaultListID = "buy!groceries"

// DefaultDurationMinutes applies to slots without a duration.
const DefaultDurationMinutes = 60

var providerWords = []string{"dentist", "doctor", "gp", "vet", "hairdresser", "barber", "physio", "optician", "orthodontist",
	"стоматолог", "зубной", "врач", "доктор", "ветеринар", "парикмахер", "физиотерапевт", "окулист", "ортодонт", "педиатр"}

type linter struct {
	ctx    Context
	lang   string
	issues []Issue
	s      *actionspec.Semantic
}

// Validate lints s against ctx and returns the validation with resolved values.
func Validate(ctx Context, s actionspec.Semantic) Validation {
	if ctx.Now.IsZero() {
		ctx.Now = time.Now()
	}
	lang := i18n4sneatai.Pick(ctx.Language, "", "")
	out := s.Clone()
	l := &linter{ctx: ctx, lang: lang, s: &out}
	out.Kind = out.InferKind()
	summary := ""
	switch out.Kind {
	case actionspec.KindBuy:
		summary = l.lintBuy()
	case actionspec.KindSchedule:
		summary = l.lintSchedule()
	case actionspec.KindBirthday:
		summary = l.lintBirthday()
	case actionspec.KindClear:
		summary = l.lintClear()
	default:
		l.add(Issue{Code: CodeKindUnknown, Severity: SeverityError, Path: "kind", Importance: actionspec.ImportanceRequired, Message: l.t("err.kind"), Priority: 1})
	}
	v := Validation{Language: lang, Issues: l.issues, Semantic: out, Summary: summary}
	v.Questions = composeQuestions(l)
	v.Status, v.CanCommit = decide(l.issues)
	if !v.CanCommit {
		v.Summary = ""
	}
	return v
}

func (l *linter) t(key string, args ...any) string { return i18n4sneatai.T(l.lang, key, args...) }

func (l *linter) add(i Issue) { l.issues = append(l.issues, i) }

func (l *linter) hasOverride(code string) bool {
	for _, o := range l.s.Overrides {
		if o == code {
			return true
		}
	}
	return false
}

// ---- contacts ----

func (l *linter) resolveContacts(path string, refs []actionspec.ContactRef) []actionspec.ContactRef {
	for i := range refs {
		l.resolveContact(fmt.Sprintf("%s[%d]", path, i), &refs[i])
	}
	return refs
}

func (l *linter) resolveContact(path string, ref *actionspec.ContactRef) bool {
	if ref.ContactID != "" {
		for _, c := range l.ctx.Space.Contacts {
			if c.ID == ref.ContactID {
				ref.Title = c.DisplayName()
				return true
			}
		}
		l.add(Issue{Code: CodeContactUnknown, Severity: SeverityAsk, Path: path, Importance: actionspec.ImportanceRequired,
			Message: l.t("ask.contact.unknown", ref.ContactID), Priority: 1})
		return false
	}
	res := resolve.Resolve(l.ctx.Space, ref.Mention, ref.Relation)
	switch res.Outcome {
	case resolve.OutcomeResolved:
		ref.ContactID = res.Contact.ID
		ref.Title = res.Contact.DisplayName()
		if res.Relation != "" && ref.Relation == "" {
			ref.Relation = res.Relation
		}
		return true
	case resolve.OutcomeAmbiguous:
		var opts []Option
		var labels []string
		for _, c := range res.Candidates {
			label := c.Contact.DisplayName()
			if c.Contact.Last != "" {
				label += " " + c.Contact.Last
			}
			opts = append(opts, Option{ID: c.Contact.ID, Label: label})
			labels = append(labels, label)
		}
		l.add(Issue{Code: CodeContactAmbiguous, Severity: SeverityAsk, Path: path, Importance: actionspec.ImportanceRequired,
			Message: l.t("ask.contact.ambiguous", ref.Mention, i18n4sneatai.Join(l.lang, labels)), Options: opts, Priority: 1})
	default:
		l.add(Issue{Code: CodeContactUnknown, Severity: SeverityAsk, Path: path, Importance: actionspec.ImportanceRequired,
			Message: l.t("ask.contact.unknown", ref.Mention), Priority: 1})
	}
	return false
}

func titles(refs []actionspec.ContactRef) []string {
	var out []string
	for _, r := range refs {
		if r.Title != "" {
			out = append(out, r.Title)
		} else if r.Mention != "" {
			out = append(out, r.Mention)
		}
	}
	return out
}

// ---- dates ----

// resolveDate resolves a DateRef in place; returns false when it could not.
func (l *linter) resolveDate(path string, d *actionspec.DateRef, importance actionspec.Importance) bool {
	if d.IsZero() {
		return false
	}
	now := l.ctx.Now
	switch {
	case d.Date != "":
		t, err := temporal.ParseDate(d.Date)
		if err != nil {
			l.add(Issue{Code: CodeDateInvalid, Severity: SeverityError, Path: path + ".date", Importance: importance, Message: l.t("err.date", d.Date), Priority: 2})
			return false
		}
		d.Resolved = temporal.Date(t)
	case d.Weekday != "":
		code, ok := temporal.ParseWeekday(d.Weekday)
		if !ok {
			l.add(Issue{Code: CodeDateInvalid, Severity: SeverityError, Path: path + ".weekday", Importance: importance, Message: l.t("err.weekday", d.Weekday), Priority: 2})
			return false
		}
		d.Weekday = code
		t, _ := temporal.NextWeekday(now, code)
		d.Resolved = temporal.Date(t)
	case d.Relative != "":
		t, err := temporal.ResolveRelative(now, d.Relative)
		if err != nil {
			l.add(Issue{Code: CodeDateInvalid, Severity: SeverityError, Path: path + ".relative", Importance: importance, Message: err.Error(), Priority: 2})
			return false
		}
		d.Resolved = temporal.Date(t)
	case d.Before != nil:
		return l.resolveAnchor(path, d, importance)
	case d.Text != "":
		t, ok := temporal.ParseText(now, d.Text)
		if !ok {
			l.add(Issue{Code: CodeDateUnparsed, Severity: SeverityAsk, Path: path, Importance: importance, Message: l.t("ask.date.unparsed", d.Text), Priority: 2})
			return false
		}
		d.Resolved = temporal.Date(t)
	}
	return d.Resolved != ""
}

func (l *linter) resolveAnchor(path string, d *actionspec.DateRef, importance actionspec.Importance) bool {
	a := d.Before
	if a.BirthdayOf != nil {
		if !l.resolveContact(path+".before.birthdayOf", a.BirthdayOf) {
			return false
		}
		var contact ports.Contact
		for _, c := range l.ctx.Space.Contacts {
			if c.ID == a.BirthdayOf.ContactID {
				contact = c
			}
		}
		if contact.DoB != "" {
			if t, err := temporal.NextAnniversary(l.ctx.Now, contact.DoB); err == nil {
				d.Resolved = temporal.Date(t)
				return true
			}
		}
		// Fall back to a birthday happening created earlier for this contact.
		for _, h := range l.ctx.Happenings {
			if !contains(h.ContactIDs, contact.ID) || !strings.Contains(resolve.Normalize(h.Title), "birthday") && !strings.Contains(strings.ToLower(h.Title), "день рождения") {
				continue
			}
			for _, sl := range h.Slots {
				if sl.Date != "" {
					d.Resolved = sl.Date
					return true
				}
			}
		}
		l.add(Issue{Code: CodeAnchorUnresolved, Severity: SeverityAsk, Path: path, Importance: importance,
			Message: l.t("ask.birthday.date", contact.DisplayName()), Priority: 2})
		return false
	}
	if a.NextOccurrenceOf != nil {
		occ := a.NextOccurrenceOf
		var contactID string
		if occ.Contact != nil {
			if !l.resolveContact(path+".before.nextOccurrenceOf.contact", occ.Contact) {
				return false
			}
			contactID = occ.Contact.ContactID
		}
		activity := ""
		if occ.Activity != nil {
			activity = resolve.Normalize(occ.Activity.Text)
		}
		var best time.Time
		found := false
		for _, h := range l.ctx.Happenings {
			if activity != "" && !titleMatches(h.Title, occ.Activity) {
				continue
			}
			if contactID != "" && !contains(h.ContactIDs, contactID) {
				continue
			}
			for _, sl := range h.Slots {
				var t time.Time
				var ok bool
				if sl.Date != "" {
					if pt, err := temporal.ParseDate(sl.Date); err == nil && !pt.Before(dayOf(l.ctx.Now)) {
						t, ok = pt, true
					}
				} else {
					t, ok = temporal.NextOccurrence(l.ctx.Now, sl.Weekdays)
				}
				if ok && (!found || t.Before(best)) {
					best, found = t, true
				}
			}
		}
		if !found {
			l.add(Issue{Code: CodeAnchorUnresolved, Severity: SeverityAsk, Path: path, Importance: importance,
				Message: l.t("err.deadline.anchor", "no matching happening"), Priority: 2})
			return false
		}
		d.Resolved = temporal.Date(best)
		return true
	}
	return false
}

func titleMatches(title string, activity *actionspec.Text) bool {
	if activity == nil {
		return true
	}
	nt := resolve.Normalize(title)
	if strings.Contains(nt, resolve.Normalize(activity.Text)) {
		return true
	}
	for _, loc := range activity.Localized {
		if strings.Contains(nt, resolve.Normalize(loc)) {
			return true
		}
	}
	return false
}

// ---- buy ----

// lintClear validates a request to empty a list. There is nothing to ask
// for beyond the list itself, which defaults to the shopping list exactly as
// a buy action's does, so a well-formed clear always commits.
func (l *linter) lintClear() string {
	if len(l.s.Operations) == 0 {
		l.s.Operations = []actionspec.Operation{{}}
	}
	if len(l.s.Operations) > 1 {
		l.add(Issue{Code: CodeUnsupported, Severity: SeverityError, Path: "operations", Importance: actionspec.ImportanceRequired, Message: l.t("err.clear.one"), Priority: 1})
		return ""
	}
	op := &l.s.Operations[0]
	if len(op.Objects) > 0 {
		// "clear the milk off the list" is a removal of one item, which this
		// kind cannot express. Refuse rather than empty the whole list.
		l.add(Issue{Code: CodeUnsupported, Severity: SeverityError, Path: "operations[0].objects", Importance: actionspec.ImportanceRequired, Message: l.t("err.clear.objects"), Priority: 1})
		return ""
	}
	if op.ListID == "" {
		op.ListID = DefaultListID
		l.add(Issue{Code: CodeDefaultApplied, Severity: SeverityInfo, Path: "operations[0].listID", Importance: actionspec.ImportanceOptional, Message: l.t("info.list.default", listTitle(l.ctx.Lists, op.ListID))})
	}
	return l.t("summary.clear", listTitle(l.ctx.Lists, op.ListID))
}

func (l *linter) lintBuy() string {
	if len(l.s.Operations) == 0 {
		l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: "operations", Importance: actionspec.ImportanceRequired, Message: l.t("ask.buy.objects"), Priority: 1})
		return ""
	}
	var parts []string
	for i := range l.s.Operations {
		op := &l.s.Operations[i]
		path := fmt.Sprintf("operations[%d]", i)
		if op.Verb == "" {
			op.Verb = "buy"
		}
		if len(op.Objects) == 0 {
			l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: path + ".objects", Importance: actionspec.ImportanceRequired, Message: l.t("ask.buy.objects"), Priority: 1})
		}
		if op.ListID == "" {
			op.ListID = DefaultListID
			l.add(Issue{Code: CodeDefaultApplied, Severity: SeverityInfo, Path: path + ".listID", Importance: actionspec.ImportanceOptional, Message: l.t("info.list.default", listTitle(l.ctx.Lists, op.ListID))})
		}
		op.Contacts = l.resolveContacts(path+".contacts", op.Contacts)
		if op.Deadline != nil {
			l.resolveDate(path+".deadline", op.Deadline, actionspec.ImportanceOptional)
		}
		if l.ctx.ListItems != nil {
			existing := l.ctx.ListItems(op.ListID)
			for _, o := range op.Objects {
				for _, it := range existing {
					if !it.Done && strings.EqualFold(strings.TrimSpace(it.Title), strings.TrimSpace(o.Text)) {
						l.add(Issue{Code: CodeDuplicateItem, Severity: SeverityInfo, Path: path + ".objects", Message: l.t("info.duplicate.item", o.Text)})
					}
				}
			}
		}
		objs := make([]string, 0, len(op.Objects))
		for _, o := range op.Objects {
			objs = append(objs, o.Text)
		}
		var part string
		if ts := titles(op.Contacts); len(ts) > 0 {
			part = l.t("summary.buy.for", i18n4sneatai.Join(l.lang, objs), i18n4sneatai.Join(l.lang, ts), listTitle(l.ctx.Lists, op.ListID))
		} else {
			part = l.t("summary.buy", i18n4sneatai.Join(l.lang, objs), listTitle(l.ctx.Lists, op.ListID))
		}
		if op.Deadline != nil && op.Deadline.Resolved != "" {
			part += l.t("summary.buy.by", op.Deadline.Resolved)
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

func listTitle(lists []ports.ListBrief, id string) string {
	for _, lb := range lists {
		if lb.ID == id && lb.Title != "" {
			return lb.Title
		}
	}
	if i := strings.Index(id, "!"); i > 0 {
		return strings.ToUpper(id[i+1:i+2]) + id[i+2:]
	}
	return id
}

// ---- schedule ----

func (l *linter) lintSchedule() string {
	sc := l.s.Schedule
	if sc == nil {
		l.s.Schedule = &actionspec.Schedule{}
		sc = l.s.Schedule
	}
	activity := ""
	if sc.Activity == nil || strings.TrimSpace(sc.Activity.Text) == "" {
		l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: "schedule.activity", Importance: actionspec.ImportanceRequired, Message: l.t("ask.schedule.activity"), Priority: 1})
	} else {
		activity = sc.Activity.Text
	}
	if sc.Kind == "" {
		sc.Kind = actionspec.ScheduleKindActivity
		if sc.Provider != nil || isProviderWord(activity) {
			sc.Kind = actionspec.ScheduleKindAppointment
		}
	}
	sc.Contacts = l.resolveContacts("schedule.contacts", sc.Contacts)
	people := 0
	for _, c := range l.ctx.Space.Contacts {
		if c.Type == "" || c.Type == "person" {
			people++
		}
	}
	whoMissing := false
	if len(sc.Contacts) == 0 {
		if people <= 1 && l.ctx.Space.MeContactID != "" {
			sc.Contacts = []actionspec.ContactRef{{ContactID: l.ctx.Space.MeContactID, Relation: "self"}}
			l.resolveContacts("schedule.contacts", sc.Contacts)
		} else {
			whoMissing = true
			l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: "schedule.contacts", Importance: actionspec.ImportanceStronglyRecommended,
				Message: l.t("ask.schedule.who", activityOr(l, activity)), Priority: 2})
		}
	}
	if len(sc.Slots) == 0 {
		l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: "schedule.slots", Importance: actionspec.ImportanceRequired, Message: l.t("ask.schedule.when", activityOr(l, activity)), Priority: 2})
	}
	var timeMissing, repeatsMissing []string
	var when []string
	for i := range sc.Slots {
		sl := &sc.Slots[i]
		path := fmt.Sprintf("schedule.slots[%d]", i)
		if sl.Weekday != "" {
			code, ok := temporal.ParseWeekday(sl.Weekday)
			if !ok {
				l.add(Issue{Code: CodeDateInvalid, Severity: SeverityError, Path: path + ".weekday", Importance: actionspec.ImportanceRequired, Message: l.t("err.weekday", sl.Weekday), Priority: 2})
				continue
			}
			sl.Weekday = code
		}
		if sl.Date != "" {
			t, err := temporal.ParseDate(sl.Date)
			if err != nil {
				l.add(Issue{Code: CodeDateInvalid, Severity: SeverityError, Path: path + ".date", Importance: actionspec.ImportanceRequired, Message: l.t("err.date", sl.Date), Priority: 2})
				continue
			}
			sl.Date = temporal.Date(t)
			if sl.Weekday == "" {
				sl.Weekday = temporal.WeekdayCode(t.Weekday())
			}
			sl.ResolvedDate = sl.Date
			if sl.Repeats == "" {
				sl.Repeats = actionspec.RepeatOnce
			}
		} else if sl.Weekday != "" {
			t, _ := temporal.NextWeekday(l.ctx.Now, sl.Weekday)
			sl.ResolvedDate = temporal.Date(t)
		} else {
			l.add(Issue{Code: CodeMissing, Severity: SeverityError, Path: path, Importance: actionspec.ImportanceRequired, Message: l.t("err.slot.key"), Priority: 2})
			continue
		}
		if sl.Repeats == "" && sc.Repeats != "" {
			sl.Repeats = sc.Repeats
		}
		if sl.Repeats == "" && sc.Kind == actionspec.ScheduleKindAppointment {
			// An appointment is a one-off unless the user says otherwise; asking
			// "does the dentist repeat weekly?" is a low-value question.
			sl.Repeats = actionspec.RepeatOnce
			l.add(Issue{Code: CodeDefaultApplied, Severity: SeverityInfo, Path: path + ".repeats", Importance: actionspec.ImportanceOptional, Message: "repeats=once (appointment)"})
		}
		if sl.Repeats == "" {
			repeatsMissing = append(repeatsMissing, sl.Weekday)
		}
		if sl.DurationMinutes == 0 {
			sl.DurationMinutes = sc.DurationMinutes
		}
		if sl.DurationMinutes == 0 {
			sl.DurationMinutes = DefaultDurationMinutes
		}
		if strings.TrimSpace(sl.Time) == "" {
			timeMissing = append(timeMissing, sl.Weekday)
		} else {
			tr, err := temporal.NormalizeTime(sl.Time)
			if err != nil {
				l.add(Issue{Code: CodeTimeInvalid, Severity: SeverityError, Path: path + ".time", Importance: actionspec.ImportanceStronglyRecommended, Message: l.t("err.time", err.Error()), Priority: 3})
				continue
			}
			sl.ResolvedTime = tr.Time
			if tr.Assumed {
				l.add(Issue{Code: CodeTimeAssumed, Severity: SeverityWarn, Path: path + ".time", Message: l.t("warn.time.assumed", sl.Time, tr.Time)})
			}
			wd := i18n4sneatai.Weekday(l.lang, sl.Weekday, "acc")
			if sl.Repeats == actionspec.RepeatWeekly {
				wd = i18n4sneatai.Weekday(l.lang, sl.Weekday, "every")
			}
			when = append(when, strings.TrimSpace(fmt.Sprintf("%s %s", wd, tr.Time)))
		}
	}
	if len(timeMissing) > 0 {
		l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: "schedule.slots[].time", Importance: actionspec.ImportanceStronglyRecommended,
			Message: l.t("ask.schedule.time", activityOr(l, activity), l.weekdays(timeMissing, "acc")), Priority: 3})
	}
	if len(repeatsMissing) > 0 {
		l.add(Issue{Code: CodeRecurrenceUnknown, Severity: SeverityAsk, Path: "schedule.slots[].repeats", Importance: actionspec.ImportanceStronglyRecommended,
			Message: l.t("ask.schedule.repeats", activityOr(l, activity), l.weekdays(repeatsMissing, "acc")), Priority: 3,
			Options: []Option{{ID: actionspec.RepeatWeekly, Label: "weekly"}, {ID: actionspec.RepeatOnce, Label: "once"}}})
	}
	// exceptions
	for i := range sc.Exceptions {
		ex := &sc.Exceptions[i]
		path := fmt.Sprintf("schedule.exceptions[%d]", i)
		if ex.Weekday != "" {
			if code, ok := temporal.ParseWeekday(ex.Weekday); ok {
				ex.Weekday = code
			}
		}
		if ex.Date != "" {
			t, err := temporal.ParseDate(ex.Date)
			if err != nil {
				l.add(Issue{Code: CodeDateInvalid, Severity: SeverityError, Path: path + ".date", Message: l.t("err.date", ex.Date), Priority: 2})
				continue
			}
			ex.ResolvedDate = temporal.Date(t)
			if ex.Weekday == "" {
				ex.Weekday = temporal.WeekdayCode(t.Weekday())
			}
		} else if ex.Weekday != "" {
			t, _ := temporal.NextWeekday(l.ctx.Now, ex.Weekday)
			ex.ResolvedDate = temporal.Date(t)
		}
		if !hasSlot(sc.Slots, ex.Weekday) {
			l.add(Issue{Code: CodeExceptionNoSlot, Severity: SeverityError, Path: path, Message: l.t("err.exception.slot", i18n4sneatai.Weekday(l.lang, ex.Weekday, "nom")), Priority: 2})
		}
		if ex.Time != "" {
			if tr, err := temporal.NormalizeTime(ex.Time); err == nil {
				ex.Time = tr.Time
			} else {
				l.add(Issue{Code: CodeTimeInvalid, Severity: SeverityError, Path: path + ".time", Message: l.t("err.time", err.Error()), Priority: 3})
			}
		}
	}
	// duplicate happening
	if activity != "" && !l.hasOverride(CodeDuplicateHappening) {
		for _, h := range l.ctx.Happenings {
			if h.ID == l.ctx.CommittedHappeningID || h.Status == "canceled" || h.Status == "deleted" {
				continue
			}
			if !titleMatches(h.Title, sc.Activity) {
				continue
			}
			if len(sc.Contacts) > 0 && !overlaps(h.ContactIDs, sc.Contacts) {
				continue
			}
			l.add(Issue{Code: CodeDuplicateHappening, Severity: SeverityAsk, Path: "schedule", Importance: actionspec.ImportanceStronglyRecommended,
				Message: l.t("ask.duplicate.happening", i18n4sneatai.Join(l.lang, titles(sc.Contacts)), h.Title), Priority: 4,
				Options: []Option{{ID: CodeDuplicateHappening, Label: "add anyway"}}})
			break
		}
	}
	_ = whoMissing
	title := activity
	if ts := titles(sc.Contacts); len(ts) > 0 {
		return l.t("summary.schedule.for", title, i18n4sneatai.Join(l.lang, ts), i18n4sneatai.Join(l.lang, when))
	}
	return l.t("summary.schedule", title, i18n4sneatai.Join(l.lang, when))
}

func (l *linter) weekdays(codes []string, grammaticalCase string) string {
	var names []string
	for _, c := range codes {
		names = append(names, i18n4sneatai.Weekday(l.lang, c, grammaticalCase))
	}
	return i18n4sneatai.Join(l.lang, names)
}

func activityOr(l *linter, activity string) string {
	if activity == "" {
		if l.lang == i18n4sneatai.RU {
			return "это"
		}
		return "it"
	}
	return activity
}

func isProviderWord(activity string) bool {
	a := strings.ToLower(strings.TrimSpace(activity))
	for _, w := range providerWords {
		if a == w || strings.HasPrefix(a, w) || strings.Contains(a, " "+w) {
			return true
		}
	}
	return false
}

func hasSlot(slots []actionspec.Slot, weekday string) bool {
	for _, s := range slots {
		if s.Weekday == weekday {
			return true
		}
	}
	return false
}

func overlaps(ids []string, refs []actionspec.ContactRef) bool {
	for _, r := range refs {
		if r.ContactID != "" && contains(ids, r.ContactID) {
			return true
		}
	}
	return false
}

// ---- birthday ----

func (l *linter) lintBirthday() string {
	b := l.s.Birthday
	if b == nil {
		l.s.Birthday = &actionspec.Birthday{}
		b = l.s.Birthday
	}
	name := ""
	if b.Contact == nil || (b.Contact.Mention == "" && b.Contact.ContactID == "") {
		l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: "birthday.contact", Importance: actionspec.ImportanceRequired, Message: l.t("ask.schedule.who", "birthday"), Priority: 1})
	} else if l.resolveContact("birthday.contact", b.Contact) {
		name = b.Contact.Title
	}
	if name == "" && b.Contact != nil {
		name = b.Contact.Mention
	}
	if b.Date.IsZero() {
		l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: "birthday.date", Importance: actionspec.ImportanceRequired, Message: l.t("ask.birthday.date", name), Priority: 2})
	} else {
		l.resolveDate("birthday.date", b.Date, actionspec.ImportanceRequired)
	}
	if b.Year == 0 {
		l.add(Issue{Code: CodeMissing, Severity: SeverityAsk, Path: "birthday.year", Importance: actionspec.ImportanceRecommended, Message: l.t("ask.birthday.year", name), Priority: 9})
	}
	if b.Date != nil && b.Date.Resolved != "" {
		return l.t("summary.birthday", name, b.Date.Resolved)
	}
	return ""
}

// ---- questions & decision ----

func composeQuestions(l *linter) []Question {
	var asks []Issue
	for _, i := range l.issues {
		if i.Severity == SeverityAsk {
			asks = append(asks, i)
		}
	}
	if len(asks) == 0 {
		return nil
	}
	sort.SliceStable(asks, func(a, b int) bool { return asks[a].Priority < asks[b].Priority })
	blocking := func(i Issue) bool {
		return i.Importance == actionspec.ImportanceRequired || i.Importance == actionspec.ImportanceStronglyRecommended
	}
	var qs []Question
	used := map[int]bool{}
	// Combine the classic pairs into one natural question.
	find := func(code, path string) int {
		for idx, i := range asks {
			if !used[idx] && i.Code == code && (path == "" || i.Path == path) {
				return idx
			}
		}
		return -1
	}
	activity := ""
	if l.s.Schedule != nil && l.s.Schedule.Activity != nil {
		activity = l.s.Schedule.Activity.Text
	}
	// "Who is it for, and what time?" outranks "what time, and does it repeat?":
	// the person is the higher-priority unknown.
	if wi, ti := find(CodeMissing, "schedule.contacts"), find(CodeMissing, "schedule.slots[].time"); wi >= 0 && ti >= 0 {
		wd := weekdayFromMessage(l, asks[ti])
		qs = append(qs, Question{Text: l.t("ask.schedule.who_time", activityOr(l, activity), wd), Paths: []string{asks[wi].Path, asks[ti].Path}, Blocking: true})
		used[wi], used[ti] = true, true
	}
	if ti, ri := find(CodeMissing, "schedule.slots[].time"), find(CodeRecurrenceUnknown, ""); ti >= 0 && ri >= 0 {
		wd := weekdayFromMessage(l, asks[ti])
		qs = append(qs, Question{Text: l.t("ask.schedule.time_repeats", activityOr(l, activity), wd), Paths: []string{asks[ti].Path, asks[ri].Path}, Options: asks[ri].Options, Blocking: true})
		used[ti], used[ri] = true, true
	}
	anyBlocking := len(qs) > 0
	for idx, i := range asks {
		if used[idx] {
			continue
		}
		if blocking(i) {
			anyBlocking = true
		}
	}
	for idx, i := range asks {
		if used[idx] {
			continue
		}
		if !blocking(i) && anyBlocking {
			continue // recommended questions wait until the important ones are answered
		}
		qs = append(qs, Question{Text: i.Message, Paths: []string{i.Path}, Options: i.Options, Blocking: blocking(i)})
		used[idx] = true
		if len(qs) >= 2 {
			break
		}
	}
	return qs
}

// weekdayFromMessage extracts the weekday phrase for the combined question:
// the slots missing time are the ones to name.
func weekdayFromMessage(l *linter, timeIssue Issue) string {
	if l.s.Schedule == nil {
		return ""
	}
	var codes []string
	for _, s := range l.s.Schedule.Slots {
		if s.ResolvedTime == "" && s.Weekday != "" {
			codes = append(codes, s.Weekday)
		}
	}
	_ = timeIssue
	return l.weekdays(codes, "acc")
}

func decide(issues []Issue) (Status, bool) {
	status := StatusValidated
	for _, i := range issues {
		switch i.Severity {
		case SeverityError:
			return StatusInvalid, false
		case SeverityAsk:
			if i.Importance == actionspec.ImportanceRequired || i.Importance == actionspec.ImportanceStronglyRecommended {
				status = StatusNeedsInput
			}
		}
	}
	return status, status == StatusValidated
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
