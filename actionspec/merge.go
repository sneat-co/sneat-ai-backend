package actionspec

import "strings"

// Merge applies patch onto base and returns the result. It is a SEMANTIC
// patch, not append-only: a later {"time":"19:00"} corrects an earlier
// {"time":"18:00"}.
//
// Rules:
//   - scalars: a non-zero patch value replaces the base value;
//   - operations: merged pairwise by index; extra patch operations are appended;
//   - objects: keyed by normalized text (new objects appended);
//   - contacts: keyed by ContactRef.Key() (new contacts appended; a patch that
//     supplies ContactID for a known mention upgrades it in place);
//   - deadline / birthday date: a DateRef is atomic — a non-empty patch DateRef
//     replaces the whole base DateRef;
//   - slots: keyed by Slot.Key() (weekday or date); fields merged;
//   - exceptions: keyed by Exception.Key(); fields merged.
//
// Resolved fields (DateRef.Resolved, Slot.Resolved*, ContactRef.Title) are
// cleared on merge so validation recomputes them from the merged candidate.
func Merge(base, patch Semantic) Semantic {
	out := base.Clone()
	if patch.Kind != "" {
		out.Kind = patch.Kind
	}
	for i, po := range patch.Operations {
		if i < len(out.Operations) {
			out.Operations[i] = mergeOperation(out.Operations[i], po)
		} else {
			out.Operations = append(out.Operations, po)
		}
	}
	if patch.Schedule != nil {
		if out.Schedule == nil {
			out.Schedule = &Schedule{}
		}
		*out.Schedule = mergeSchedule(*out.Schedule, *patch.Schedule)
	}
	if patch.Birthday != nil {
		if out.Birthday == nil {
			out.Birthday = &Birthday{}
		}
		*out.Birthday = mergeBirthday(*out.Birthday, *patch.Birthday)
	}
	for _, o := range patch.Overrides {
		if !containsString(out.Overrides, o) {
			out.Overrides = append(out.Overrides, o)
		}
	}
	if out.Kind == "" {
		out.Kind = out.InferKind()
	}
	clearResolved(&out)
	return out
}

// Canonical returns the agent-facing form of s: resolved values and display
// titles stripped, kind inferred. Two candidates with the same Canonical form
// are the same request (used for commit idempotency).
func Canonical(s Semantic) Semantic {
	return Merge(Semantic{}, s)
}

// Identity returns the form used to decide whether two candidates are the
// same request: Canonical, with resolution artefacts removed — a contact
// given by mention keeps only the mention (its ContactID is what Sneat
// resolved, not what the user said).
func Identity(s Semantic) Semantic {
	c := Canonical(s)
	strip := func(refs []ContactRef) {
		for i := range refs {
			if refs[i].Mention != "" {
				refs[i].ContactID = ""
			}
		}
	}
	for i := range c.Operations {
		strip(c.Operations[i].Contacts)
		if d := c.Operations[i].Deadline; d != nil && d.Before != nil {
			if d.Before.BirthdayOf != nil {
				strip([]ContactRef{*d.Before.BirthdayOf})
				if d.Before.BirthdayOf.Mention != "" {
					d.Before.BirthdayOf.ContactID = ""
				}
			}
			if d.Before.NextOccurrenceOf != nil && d.Before.NextOccurrenceOf.Contact != nil && d.Before.NextOccurrenceOf.Contact.Mention != "" {
				d.Before.NextOccurrenceOf.Contact.ContactID = ""
			}
		}
	}
	if c.Schedule != nil {
		strip(c.Schedule.Contacts)
	}
	if c.Birthday != nil && c.Birthday.Contact != nil && c.Birthday.Contact.Mention != "" {
		c.Birthday.Contact.ContactID = ""
	}
	return c
}

func mergeOperation(base, patch Operation) Operation {
	if patch.Verb != "" {
		base.Verb = patch.Verb
	}
	if patch.ListID != "" {
		base.ListID = patch.ListID
	}
	base.Objects = mergeTexts(base.Objects, patch.Objects)
	base.Contacts = mergeContacts(base.Contacts, patch.Contacts)
	if !patch.Deadline.IsZero() {
		d := *patch.Deadline
		base.Deadline = &d
	}
	return base
}

func mergeTexts(base, patch []Text) []Text {
	for _, pt := range patch {
		key := textKey(pt.Text)
		found := false
		for i := range base {
			if textKey(base[i].Text) == key {
				base[i] = mergeText(base[i], pt)
				found = true
				break
			}
		}
		if !found {
			base = append(base, pt)
		}
	}
	return base
}

func mergeText(base, patch Text) Text {
	if patch.Text != "" {
		base.Text = patch.Text
	}
	if patch.Language != "" {
		base.Language = patch.Language
	}
	if len(patch.Localized) > 0 {
		if base.Localized == nil {
			base.Localized = map[string]string{}
		}
		for k, v := range patch.Localized {
			base.Localized[k] = v
		}
	}
	if patch.Quantity != 0 {
		base.Quantity = patch.Quantity
	}
	if patch.Unit != "" {
		base.Unit = patch.Unit
	}
	return base
}

func mergeContacts(base, patch []ContactRef) []ContactRef {
	for _, pc := range patch {
		found := false
		for i := range base {
			if sameContact(base[i], pc) {
				if pc.Mention != "" {
					base[i].Mention = pc.Mention
				}
				if pc.Relation != "" {
					base[i].Relation = pc.Relation
				}
				if pc.ContactID != "" {
					base[i].ContactID = pc.ContactID
				}
				found = true
				break
			}
		}
		if !found {
			base = append(base, pc)
		}
	}
	return base
}

func sameContact(a, b ContactRef) bool {
	if a.ContactID != "" && b.ContactID != "" {
		return a.ContactID == b.ContactID
	}
	am, bm := strings.ToLower(strings.TrimSpace(a.Mention)), strings.ToLower(strings.TrimSpace(b.Mention))
	return am != "" && am == bm
}

func mergeSchedule(base, patch Schedule) Schedule {
	if patch.Activity != nil {
		if base.Activity == nil {
			base.Activity = &Text{}
		}
		*base.Activity = mergeText(*base.Activity, *patch.Activity)
	}
	if patch.Provider != nil {
		if base.Provider == nil {
			base.Provider = &Text{}
		}
		*base.Provider = mergeText(*base.Provider, *patch.Provider)
	}
	if patch.Kind != "" {
		base.Kind = patch.Kind
	}
	if patch.Repeats != "" {
		base.Repeats = patch.Repeats
	}
	if patch.DurationMinutes != 0 {
		base.DurationMinutes = patch.DurationMinutes
	}
	base.Contacts = mergeContacts(base.Contacts, patch.Contacts)
	for _, ps := range patch.Slots {
		found := false
		for i := range base.Slots {
			if base.Slots[i].Key() == ps.Key() {
				base.Slots[i] = mergeSlot(base.Slots[i], ps)
				found = true
				break
			}
		}
		if !found {
			base.Slots = append(base.Slots, ps)
		}
	}
	for _, pe := range patch.Exceptions {
		found := false
		for i := range base.Exceptions {
			if base.Exceptions[i].Key() == pe.Key() {
				e := &base.Exceptions[i]
				if pe.Date != "" {
					e.Date = pe.Date
				}
				if pe.Weekday != "" {
					e.Weekday = pe.Weekday
				}
				if pe.Time != "" {
					e.Time = pe.Time
				}
				e.Cancel = e.Cancel || pe.Cancel
				found = true
				break
			}
		}
		if !found {
			base.Exceptions = append(base.Exceptions, pe)
		}
	}
	return base
}

func mergeSlot(base, patch Slot) Slot {
	if patch.Time != "" {
		base.Time = patch.Time
	}
	if patch.DurationMinutes != 0 {
		base.DurationMinutes = patch.DurationMinutes
	}
	if patch.Repeats != "" {
		base.Repeats = patch.Repeats
	}
	if patch.Date != "" {
		base.Date = patch.Date
	}
	if patch.Weekday != "" {
		base.Weekday = patch.Weekday
	}
	return base
}

func mergeBirthday(base, patch Birthday) Birthday {
	if patch.Contact != nil {
		merged := mergeContacts(contactsOf(base.Contact), []ContactRef{*patch.Contact})
		c := merged[len(merged)-1]
		if len(merged) == 1 {
			c = merged[0]
		}
		base.Contact = &c
	}
	if !patch.Date.IsZero() {
		d := *patch.Date
		base.Date = &d
	}
	if patch.Year != 0 {
		base.Year = patch.Year
	}
	return base
}

func contactsOf(c *ContactRef) []ContactRef {
	if c == nil {
		return nil
	}
	return []ContactRef{*c}
}

func textKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func clearResolved(s *Semantic) {
	for i := range s.Operations {
		if s.Operations[i].Deadline != nil {
			s.Operations[i].Deadline.Resolved = ""
		}
		for j := range s.Operations[i].Contacts {
			s.Operations[i].Contacts[j].Title = ""
		}
	}
	if s.Schedule != nil {
		for i := range s.Schedule.Slots {
			s.Schedule.Slots[i].ResolvedDate = ""
			s.Schedule.Slots[i].ResolvedTime = ""
		}
		for i := range s.Schedule.Exceptions {
			s.Schedule.Exceptions[i].ResolvedDate = ""
		}
		for j := range s.Schedule.Contacts {
			s.Schedule.Contacts[j].Title = ""
		}
	}
	if s.Birthday != nil {
		if s.Birthday.Date != nil {
			s.Birthday.Date.Resolved = ""
		}
		if s.Birthday.Contact != nil {
			s.Birthday.Contact.Title = ""
		}
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
