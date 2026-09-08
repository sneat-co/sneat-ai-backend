package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"chatwright.dev/runtime/claudeprint"
)

// linkPattern matches a Sneat deep link produced by the links package:
// https://sneat.app/space/<type>/<spaceID>/(list/<listType>/<listID>|happening/<id>|contact/<id>).
var linkPattern = regexp.MustCompile(`https://sneat\.app/space/\w+/[^/\s]+/(list/[\w-]+/[\w-]+|happening/[\w-]+|contact/[\w-]+)`)

// findLinks returns every Sneat deep link found in text, in order.
func findLinks(text string) []string {
	return linkPattern.FindAllString(text, -1)
}

// expectLink asserts msg contains at least one Sneat deep link and returns
// the first one found.
func expectLink(t *testing.T, msg string) string {
	t.Helper()
	links := findLinks(msg)
	if len(links) == 0 {
		t.Fatalf("expected a sneat.app deep link in reply, got: %q", msg)
	}
	return links[0]
}

// expectLinks asserts msg contains at least n Sneat deep links and returns
// them all.
func expectLinks(t *testing.T, msg string, n int) []string {
	t.Helper()
	links := findLinks(msg)
	if len(links) < n {
		t.Fatalf("expected at least %d sneat.app deep link(s) in reply, got %d: %q", n, len(links), msg)
	}
	return links
}

// bashCommands returns the Bash command text of every Bash tool call.
func bashCommands(calls []claudeprint.ToolCall) []string {
	var out []string
	for _, c := range calls {
		if c.Name == "Bash" && c.Command != "" {
			out = append(out, c.Command)
		}
	}
	return out
}

// expectSneatCommit asserts that at least one Bash tool call in calls ran
// `sneat action commit`, and returns that command line.
func expectSneatCommit(t *testing.T, calls []claudeprint.ToolCall) string {
	t.Helper()
	for _, cmd := range bashCommands(calls) {
		if strings.Contains(cmd, "sneat action commit") {
			return cmd
		}
	}
	t.Fatalf("expected a `sneat action commit` Bash call, got commands: %v", bashCommands(calls))
	return ""
}

// expectNoCommit asserts that no Bash tool call in calls ran
// `sneat action commit`.
func expectNoCommit(t *testing.T, calls []claudeprint.ToolCall) {
	t.Helper()
	for _, cmd := range bashCommands(calls) {
		if strings.Contains(cmd, "sneat action commit") {
			t.Fatalf("expected no `sneat action commit`, but found: %q (all commands: %v)", cmd, bashCommands(calls))
		}
	}
}

// actionIDPattern extracts an act_… id from a Bash command line, e.g.
// `sneat action add act_0123456789 --json '...'` or
// `sneat action commit act_0123456789`.
var actionIDPattern = regexp.MustCompile(`\bact_[a-zA-Z0-9]+\b`)

// actionIDsIn returns every act_… id mentioned across calls' Bash commands,
// in order of first appearance, deduplicated.
func actionIDsIn(calls []claudeprint.ToolCall) []string {
	seen := map[string]bool{}
	var out []string
	for _, cmd := range bashCommands(calls) {
		for _, id := range actionIDPattern.FindAllString(cmd, -1) {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

// expectSameActionAcrossAddAndCommit asserts that some `sneat action add
// <id>` and some `sneat action commit <id>` (or `<id>` appearing in a
// `--json`-carrying add followed by a commit) share the same action id —
// proof of progressive clarification, not a second independent action.
func expectSameActionAcrossAddAndCommit(t *testing.T, calls []claudeprint.ToolCall) string {
	t.Helper()
	var addIDs, commitIDs []string
	for _, cmd := range bashCommands(calls) {
		for _, id := range actionIDPattern.FindAllString(cmd, -1) {
			switch {
			case strings.Contains(cmd, "sneat action add"):
				addIDs = append(addIDs, id)
			case strings.Contains(cmd, "sneat action commit"):
				commitIDs = append(commitIDs, id)
			}
		}
	}
	for _, a := range addIDs {
		for _, c := range commitIDs {
			if a == c {
				return a
			}
		}
	}
	t.Fatalf("expected `sneat action add` and `sneat action commit` to share an action id; add ids=%v commit ids=%v; commands=%v",
		addIDs, commitIDs, bashCommands(calls))
	return ""
}

// weekday normalizes a two-letter weekday code (mo|tu|we|th|fr|sa|su),
// case-insensitively, trimmed.
func weekday(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

// expectHappening finds a happening in s whose title matches titleRe and
// which has a slot matching every (weekday -> HH:MM start) pair in slots,
// and (if contactID != "") includes contactID among its ContactIDs. It
// fails the test with a diagnostic dump of every happening if none match.
func expectHappening(t *testing.T, s *sneat, titleRe *regexp.Regexp, slots map[string]string, contactID string) map[string]any {
	t.Helper()
	happenings := s.happenings()
	for _, h := range happenings {
		title, _ := h["title"].(string)
		if !titleRe.MatchString(title) {
			continue
		}
		if contactID != "" && !containsContact(h, contactID) {
			continue
		}
		if slotsMatch(h, slots) {
			return h
		}
	}
	t.Fatalf("no happening matching title=%q slots=%v contact=%q found among: %s",
		titleRe.String(), slots, contactID, dumpHappenings(happenings))
	return nil
}

func containsContact(h map[string]any, contactID string) bool {
	ids, _ := h["contactIDs"].([]any)
	for _, id := range ids {
		if fmt.Sprint(id) == contactID {
			return true
		}
	}
	return false
}

func slotsMatch(h map[string]any, want map[string]string) bool {
	rawSlots, _ := h["slots"].([]any)
	if len(want) == 0 {
		return true
	}
	if len(rawSlots) < len(want) {
		return false
	}
	got := map[string]string{}
	for _, rs := range rawSlots {
		sm, ok := rs.(map[string]any)
		if !ok {
			continue
		}
		start, _ := sm["start"].(string)
		if wds, ok := sm["weekdays"].([]any); ok {
			for _, wd := range wds {
				got[weekday(fmt.Sprint(wd))] = start
			}
		} else if id, ok := sm["id"].(string); ok {
			got[weekday(id)] = start
		}
	}
	for wd, start := range want {
		if got[weekday(wd)] != start {
			return false
		}
	}
	return true
}

func dumpHappenings(happenings []map[string]any) string {
	var b strings.Builder
	for _, h := range happenings {
		fmt.Fprintf(&b, "  - title=%v type=%v slots=%v contactIDs=%v\n", h["title"], h["type"], h["slots"], h["contactIDs"])
	}
	if b.Len() == 0 {
		return "  (none)"
	}
	return b.String()
}

// expectItem finds a list item across s's lists (via Query) whose title
// matches titleRe, optionally asserting its deadline equals wantDeadline
// (ignored when empty). Fails with a diagnostic dump if none match.
func expectItem(t *testing.T, s *sneat, titleRe *regexp.Regexp, wantDeadline string) map[string]any {
	t.Helper()
	q := s.Query(map[string]any{})
	items, _ := q["items"].([]any)
	var titles []string
	for _, raw := range items {
		qi, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		item, _ := qi["item"].(map[string]any)
		title, _ := item["title"].(string)
		titles = append(titles, title)
		if !titleRe.MatchString(title) {
			continue
		}
		if wantDeadline != "" {
			deadline, _ := qi["deadline"].(string)
			if deadline != wantDeadline {
				continue
			}
		}
		return qi
	}
	t.Fatalf("no item matching title=%q deadline=%q found among titles: %v", titleRe.String(), wantDeadline, titles)
	return nil
}

// expectNoItems asserts the Space has no outstanding list items left at all,
// which is what a committed `clear` of the only populated list must leave
// behind. It reads through the same query the user would.
func expectNoItems(t *testing.T, s *sneat) {
	t.Helper()
	q := s.Query(map[string]any{})
	items, _ := q["items"].([]any)
	if len(items) == 0 {
		return
	}
	var titles []string
	for _, raw := range items {
		qi, _ := raw.(map[string]any)
		item, _ := qi["item"].(map[string]any)
		title, _ := item["title"].(string)
		titles = append(titles, title)
	}
	t.Fatalf("clear left %d item(s) behind: %v", len(titles), titles)
}

// verifyLink asserts that the entity a Sneat deep link points at actually
// exists in s: a /list/<type>/<id> link resolves to a list in Context()
// (optionally containing an item matching itemTitleRe, when non-nil); a
// /happening/<id> link resolves to a happening in Context(); a
// /contact/<id> link resolves to a contact in Context().
func verifyLink(t *testing.T, s *sneat, link string, itemTitleRe *regexp.Regexp) {
	t.Helper()
	m := linkPattern.FindStringSubmatch(link)
	if m == nil {
		t.Fatalf("verifyLink: %q is not a recognized sneat.app deep link", link)
	}
	path := m[1]
	ctx := s.Context()

	switch {
	case strings.HasPrefix(path, "list/"):
		parts := strings.SplitN(strings.TrimPrefix(path, "list/"), "/", 2)
		if len(parts) != 2 {
			t.Fatalf("verifyLink: malformed list path %q", path)
		}
		listType, listID := parts[0], parts[1]
		listKey := listType + "!" + listID
		lists := asMapSlice(ctx["lists"])
		var found map[string]any
		for _, l := range lists {
			if fmt.Sprint(l["id"]) == listKey {
				found = l
				break
			}
		}
		if found == nil {
			t.Fatalf("verifyLink: list %q not found in Context().lists: %v", listKey, lists)
		}
		if itemTitleRe != nil {
			expectItem(t, s, itemTitleRe, "")
		}

	case strings.HasPrefix(path, "happening/"):
		id := strings.TrimPrefix(path, "happening/")
		found := false
		for _, h := range s.happenings() {
			if fmt.Sprint(h["id"]) == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("verifyLink: happening %q not found in Context().happenings", id)
		}

	case strings.HasPrefix(path, "contact/"):
		id := strings.TrimPrefix(path, "contact/")
		found := false
		for _, c := range s.contactsFromContext() {
			if fmt.Sprint(c["id"]) == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("verifyLink: contact %q not found in Context().contacts", id)
		}

	default:
		t.Fatalf("verifyLink: unrecognized link path %q", path)
	}
}

// lastDayOfCurrentMonth returns YYYY-MM-DD for the last day of the current
// month in the bootstrapped Space's timezone (Europe/Dublin — see
// (*sneat).bootstrap), matching how the server resolves
// {"relative":"end_of_month"}.
func lastDayOfCurrentMonth() string {
	loc, err := time.LoadLocation("Europe/Dublin")
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	firstOfNextMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, 1, 0)
	lastDay := firstOfNextMonth.AddDate(0, 0, -1)
	return lastDay.Format("2006-01-02")
}
