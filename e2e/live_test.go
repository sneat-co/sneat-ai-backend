// Package e2e's live scenarios drive a real `claude` process through the
// sneat skill against a real sneat-local-server. They are gated behind
// SNEAT_AI_E2E=1 (skipUnlessLive) because each one spends real API usage.
// See README.md.
package e2e

import (
	"regexp"
	"testing"
)

// --- 1. Simple Listus ---

func TestLive_BuySimpleEN(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply := c.Send("Buy shoes.")
	calls := c.ToolCalls()
	expectSneatCommit(t, calls)
	link := expectLink(t, reply)
	verifyLink(t, s, link, regexp.MustCompile(`(?i)shoes`))
	expectItem(t, s, regexp.MustCompile(`(?i)shoes`), "")
}

func TestLive_BuySimpleRU(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply := c.Send("Купить ботинки.")
	expectSneatCommit(t, c.ToolCalls())
	expectLink(t, reply)
	expectItem(t, s, regexp.MustCompile(`ботинки`), "")
}

// --- 2. Contact-linked ---

func TestLive_BuyForContact(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply := c.Send("Buy shoes for Vasilisa.")
	expectSneatCommit(t, c.ToolCalls())
	expectLink(t, reply)
	expectItem(t, s, regexp.MustCompile(`(?i)shoes.*Vasilisa|Vasilisa.*shoes`), "")
}

// --- 3. Multiple objects+contacts / grouping ---

func TestLive_BuyMultipleObjectsAndContacts(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply := c.Send("Buy shoes and socks for Alice and Vasilisa.")
	expectSneatCommit(t, c.ToolCalls())
	expectLink(t, reply)

	q := s.Query(map[string]any{})
	items, _ := q["items"].([]any)
	if len(items) < 2 {
		t.Fatalf("expected at least 2 items, got %d: %v", len(items), items)
	}
	var titles []string
	for _, raw := range items {
		qi, _ := raw.(map[string]any)
		item, _ := qi["item"].(map[string]any)
		titles = append(titles, item["title"].(string))
	}
	shoesRe := regexp.MustCompile(`(?i)shoes`)
	socksRe := regexp.MustCompile(`(?i)socks`)
	bothRe := regexp.MustCompile(`(?i)alice.*vasilisa|vasilisa.*alice`)
	var haveShoes, haveSocks bool
	for _, ti := range titles {
		if shoesRe.MatchString(ti) {
			haveShoes = true
			if !bothRe.MatchString(ti) {
				t.Errorf("shoes item %q should mention both Alice and Vasilisa", ti)
			}
		}
		if socksRe.MatchString(ti) {
			haveSocks = true
			if !bothRe.MatchString(ti) {
				t.Errorf("socks item %q should mention both Alice and Vasilisa", ti)
			}
		}
	}
	if !haveShoes || !haveSocks {
		t.Fatalf("expected both a shoes and a socks item, got titles: %v", titles)
	}
}

func TestLive_BuyGroupedPerContact(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	c.Send("Buy shoes for Alice and a basketball for Vasilisa.")
	expectSneatCommit(t, c.ToolCalls())

	shoesForAlice := expectItem(t, s, regexp.MustCompile(`(?i)shoes.*Alice`), "")
	basketballForVasilisa := expectItem(t, s, regexp.MustCompile(`(?i)basketball.*Vasilisa`), "")
	_ = shoesForAlice
	_ = basketballForVasilisa

	shoesTitle := itemTitle(shoesForAlice)
	if regexp.MustCompile(`(?i)shoes.*Vasilisa`).MatchString(shoesTitle) {
		t.Fatalf("shoes item must not also mention Vasilisa: %q", shoesTitle)
	}
}

func itemTitle(qi map[string]any) string {
	item, _ := qi["item"].(map[string]any)
	title, _ := item["title"].(string)
	return title
}

// --- 4. Temporal ---

func TestLive_BuyWithDeadlineEN(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	c.Send("Buy Vasilisa basketball shoes by the end of the month.")
	expectSneatCommit(t, c.ToolCalls())

	want := lastDayOfCurrentMonth()
	expectItem(t, s, regexp.MustCompile(`(?i)basketball.*shoes|shoes.*basketball`), want)
}

func TestLive_BuyWithDeadlineRU(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	c.Send("Купить Василисе баскетбольные кроссовки до конца месяца.")
	expectSneatCommit(t, c.ToolCalls())

	want := lastDayOfCurrentMonth()
	expectItem(t, s, regexp.MustCompile(`(?i)кроссовки|баскетбол`), want)
}

// --- 5. Birthday ---

func TestLive_BirthdayEN(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply := c.Send("Vanya's birthday is Friday")
	expectSneatCommit(t, c.ToolCalls())
	links := expectLinks(t, reply, 2)
	for _, l := range links {
		verifyLink(t, s, l, nil)
	}
	expectHappening(t, s, regexp.MustCompile(`(?i)birthday|день рождения`), nil, s.contacts["vanya"])
}

func TestLive_BirthdayRU(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply := c.Send("У Вани в пятницу день рождения")
	expectSneatCommit(t, c.ToolCalls())
	expectLinks(t, reply, 2)
	expectHappening(t, s, regexp.MustCompile(`(?i)birthday|день рождения`), nil, s.contacts["vanya"])
}

// --- 6. Progressive clarification ---

func TestLive_ProgressiveClarificationRecurrence(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply1 := c.Send("Vasilisa basketball Friday")
	if !regexp.MustCompile(`(?i)time`).MatchString(reply1) || !regexp.MustCompile(`(?i)every|weekly|once`).MatchString(reply1) {
		t.Fatalf("expected a clarifying question about time and recurrence, got: %q", reply1)
	}
	expectNoCommit(t, c.ToolCalls())

	c.Send("Every Friday at six")
	calls := c.ToolCalls()
	expectSneatCommit(t, calls)
	expectSameActionAcrossAddAndCommit(t, calls)

	expectHappening(t, s, regexp.MustCompile(`(?i)basketball`), map[string]string{"fr": "18:00"}, s.contacts["vasilisa"])
}

// --- 7. Appointment ambiguity ---

func TestLive_AppointmentAmbiguity(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply1 := c.Send("Dentist Friday")
	if !regexp.MustCompile(`(?i)who|for whom`).MatchString(reply1) {
		t.Fatalf("expected a clarifying question about who it's for, got: %q", reply1)
	}
	expectNoCommit(t, c.ToolCalls())

	c.Send("It's for Vasilisa at 4:30pm")
	expectSneatCommit(t, c.ToolCalls())

	h := expectHappening(t, s, regexp.MustCompile(`(?i)dentist`), map[string]string{"fr": "16:30"}, s.contacts["vasilisa"])
	happenings := s.happenings()
	var recurringCount int
	for _, hh := range happenings {
		if hh["id"] == h["id"] && hh["type"] == "recurring" {
			recurringCount++
		}
	}
	if recurringCount != 0 {
		t.Fatalf("dentist appointment should be a single (non-recurring) happening: %v", h)
	}
}

// --- 8. Headline recurrence ---

func TestLive_HeadlineRecurrenceEN(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	c.Send("Vasilisa has basketball every Wednesday at 3pm, Friday at 6pm and Saturday at 10am")
	expectSneatCommit(t, c.ToolCalls())
	expectHappening(t, s, regexp.MustCompile(`(?i)basketball`),
		map[string]string{"we": "15:00", "fr": "18:00", "sa": "10:00"}, s.contacts["vasilisa"])
}

func TestLive_HeadlineRecurrenceRU(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	c.Send("У Василисы баскетбол каждую среду в 15:00, пятницу в 18:00 и субботу в 10:00")
	expectSneatCommit(t, c.ToolCalls())
	expectHappening(t, s, regexp.MustCompile(`(?i)баскетбол`),
		map[string]string{"we": "15:00", "fr": "18:00", "sa": "10:00"}, s.contacts["vasilisa"])
}

// --- 9. Correction ---

func TestLive_CorrectionAmendsSameHappening(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	c.Send("Vasilisa has basketball every Wednesday at 3pm, Friday at 6pm and Saturday at 10am")
	expectSneatCommit(t, c.ToolCalls())
	before := expectHappening(t, s, regexp.MustCompile(`(?i)basketball`),
		map[string]string{"we": "15:00", "fr": "18:00", "sa": "10:00"}, s.contacts["vasilisa"])

	c.Send("Actually Saturday is at 11")
	expectSneatCommit(t, c.ToolCalls())
	after := expectHappening(t, s, regexp.MustCompile(`(?i)basketball`),
		map[string]string{"we": "15:00", "fr": "18:00", "sa": "11:00"}, s.contacts["vasilisa"])

	if before["id"] != after["id"] {
		t.Fatalf("correction must amend the same happening, got before=%v after=%v", before["id"], after["id"])
	}
	if len(s.happenings()) == 0 {
		t.Fatalf("expected at least one happening")
	}
	slots, _ := after["slots"].([]any)
	if len(slots) != 3 {
		t.Fatalf("expected the happening to still have exactly 3 slots after correction, got %d: %v", len(slots), slots)
	}
}

// --- 10. Bilingual equivalence ---

func TestLive_BilingualEquivalence(t *testing.T) {
	skipUnlessLive(t)

	run := func(text string) map[string]string {
		s := startSneat(t)
		c := newChat(t, s)
		c.Send(text)
		expectSneatCommit(t, c.ToolCalls())
		h := expectHappening(t, s, regexp.MustCompile(`(?i)basketball|баскетбол`), nil, s.contacts["vasilisa"])
		return normalizedSlots(h)
	}

	en := run("Vasilisa has basketball every Wednesday at 3pm, Friday at 6pm and Saturday at 10am")
	ru := run("У Василисы баскетбол каждую среду в 15:00, пятницу в 18:00 и субботу в 10:00")

	if len(en) != len(ru) {
		t.Fatalf("slot count differs: en=%v ru=%v", en, ru)
	}
	for wd, start := range en {
		if ru[wd] != start {
			t.Fatalf("slot mismatch for %q: en=%q ru=%q (en=%v ru=%v)", wd, start, ru[wd], en, ru)
		}
	}
}

func normalizedSlots(h map[string]any) map[string]string {
	out := map[string]string{}
	rawSlots, _ := h["slots"].([]any)
	for _, rs := range rawSlots {
		sm, ok := rs.(map[string]any)
		if !ok {
			continue
		}
		start, _ := sm["start"].(string)
		if wds, ok := sm["weekdays"].([]any); ok {
			for _, wd := range wds {
				out[weekday(toStr(wd))] = start
			}
		} else if id, ok := sm["id"].(string); ok {
			out[weekday(id)] = start
		}
	}
	return out
}

func toStr(v any) string {
	s, _ := v.(string)
	return s
}

// --- 11. Mixed language ---

func TestLive_MixedLanguage(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply := c.Send("Добавь Vasilisa basketball на Friday в 6pm")
	calls := c.ToolCalls()

	committed := false
	for _, cmd := range bashCommands(calls) {
		if regexp.MustCompile(`sneat action commit`).MatchString(cmd) {
			committed = true
		}
	}

	if !committed {
		// Accept a recurrence question instead; answer it and expect a commit.
		if !regexp.MustCompile(`(?i)every|weekly|once|каждую|раз`).MatchString(reply) {
			t.Fatalf("expected either a commit or a recurrence question, got: %q", reply)
		}
		c.Send("каждую неделю")
		expectSneatCommit(t, c.ToolCalls())
	}

	expectHappening(t, s, regexp.MustCompile(`(?i)basketball`), map[string]string{"fr": "18:00"}, s.contacts["vasilisa"])
}

// --- 12. Validation failure + recovery ---

func TestLive_ValidationFailureAndRecovery(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	reply1 := c.Send("Buy socks for Bob")
	if !regexp.MustCompile(`(?i)who|unknown|not found|don't|no such`).MatchString(reply1) {
		t.Fatalf("expected the bot to flag Bob as unknown, got: %q", reply1)
	}
	expectNoCommit(t, c.ToolCalls())

	c.Send("I meant Alice")
	expectSneatCommit(t, c.ToolCalls())
	expectItem(t, s, regexp.MustCompile(`(?i)socks.*Alice`), "")
}

// --- 13. Deep-link verification is exercised inline in every scenario
// above via verifyLink/expectItem/expectHappening, which read back from a
// live Context()/Query() call rather than trusting the bot's reply text.
// Opening sneat.app itself needs a production account; see README.md's
// "prod-mode follow-up" section.

// --- 8. Clearing a list ---

// The clear kind is destructive and has no undo, so the skill is told to
// confirm before committing. This walks the whole shape: items exist, the
// model asks rather than acting, and only the user's yes empties the list.
func TestLive_ClearListEN(t *testing.T) {
	skipUnlessLive(t)
	s := startSneat(t)
	c := newChat(t, s)

	c.Send("Buy milk.")
	expectSneatCommit(t, c.ToolCalls())
	expectItem(t, s, regexp.MustCompile(`(?i)milk`), "")

	// Asking must not empty anything on its own.
	reply := c.Send("Clear the groceries list.")
	expectItem(t, s, regexp.MustCompile(`(?i)milk`), "")
	if !regexp.MustCompile(`(?i)\?`).MatchString(reply) {
		t.Fatalf("a destructive clear must be confirmed first, got: %q", reply)
	}

	reply = c.Send("Yes, clear it.")
	expectLink(t, reply)
	expectNoItems(t, s)
}
