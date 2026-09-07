package e2e

import (
	"regexp"
	"testing"

	"chatwright.dev/runtime/claudeprint"
)

func TestOffline_FindLinks(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			"single list link",
			"Added shoes. https://sneat.app/space/family/sp1/list/buy/groceries",
			[]string{"https://sneat.app/space/family/sp1/list/buy/groceries"},
		},
		{
			"two links",
			"Booked it: https://sneat.app/space/family/sp1/happening/h1 and https://sneat.app/space/family/sp1/contact/c1",
			[]string{"https://sneat.app/space/family/sp1/happening/h1", "https://sneat.app/space/family/sp1/contact/c1"},
		},
		{"no links", "What time works for you?", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := findLinks(tc.text)
			if len(got) != len(tc.want) {
				t.Fatalf("findLinks(%q) = %v, want %v", tc.text, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("findLinks(%q)[%d] = %q, want %q", tc.text, i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestOffline_ExpectLink(t *testing.T) {
	link := expectLink(t, "done: https://sneat.app/space/family/sp1/list/buy/groceries")
	if link != "https://sneat.app/space/family/sp1/list/buy/groceries" {
		t.Fatalf("got %q", link)
	}
}

func TestOffline_ExpectSneatCommitAndNoCommit(t *testing.T) {
	calls := []claudeprint.ToolCall{
		{Name: "Bash", Command: "sneat context --space sp1"},
		{Name: "Bash", Command: "sneat action new --space sp1 --json '{}'"},
		{Name: "Bash", Command: "sneat action commit act_abc123"},
	}
	cmd := expectSneatCommit(t, calls)
	if cmd != "sneat action commit act_abc123" {
		t.Fatalf("got %q", cmd)
	}

	noCommitCalls := calls[:2]
	expectNoCommit(t, noCommitCalls) // must not fail
}

func TestOffline_ActionIDsAndSameAcrossAddCommit(t *testing.T) {
	calls := []claudeprint.ToolCall{
		{Name: "Bash", Command: "sneat action new --space sp1 --json '{\"kind\":\"schedule\"}'"},
		{Name: "Bash", Command: "sneat action add act_xyz987 --json '{\"schedule\":{\"repeats\":\"weekly\"}}'"},
		{Name: "Bash", Command: "sneat action commit act_xyz987"},
	}
	ids := actionIDsIn(calls)
	if len(ids) != 1 || ids[0] != "act_xyz987" {
		t.Fatalf("actionIDsIn = %v", ids)
	}
	same := expectSameActionAcrossAddAndCommit(t, calls)
	if same != "act_xyz987" {
		t.Fatalf("got %q", same)
	}
}

func TestOffline_ExpectHappeningAndSlotsMatch(t *testing.T) {
	s := &sneat{t: nil, contacts: map[string]string{}}
	_ = s // s.t stays nil; expectHappening below only reads s.happenings-equivalent data via a stub

	h := map[string]any{
		"id":    "h1",
		"title": "Basketball",
		"type":  "recurring",
		"slots": []any{
			map[string]any{"id": "we", "start": "15:00"},
			map[string]any{"id": "fr", "start": "18:00"},
			map[string]any{"id": "sa", "start": "10:00"},
		},
		"contactIDs": []any{"c-vasilisa"},
	}
	if !slotsMatch(h, map[string]string{"we": "15:00", "fr": "18:00", "sa": "10:00"}) {
		t.Fatalf("expected slots to match")
	}
	if slotsMatch(h, map[string]string{"sa": "11:00"}) {
		t.Fatalf("expected mismatched slot to fail")
	}
	if !containsContact(h, "c-vasilisa") {
		t.Fatalf("expected contact to be found")
	}
	if containsContact(h, "c-alice") {
		t.Fatalf("expected contact not to be found")
	}
	titleRe := regexp.MustCompile(`(?i)basketball`)
	if !titleRe.MatchString(h["title"].(string)) {
		t.Fatalf("title regex should match")
	}
}

func TestOffline_LastDayOfCurrentMonth(t *testing.T) {
	got := lastDayOfCurrentMonth()
	if len(got) != 10 || got[4] != '-' || got[7] != '-' {
		t.Fatalf("lastDayOfCurrentMonth() = %q, want YYYY-MM-DD shape", got)
	}
}

func TestOffline_ChatIDStable(t *testing.T) {
	a := chatID("founder")
	b := chatID("founder")
	if a != b {
		t.Fatalf("chatID must be stable across calls: %d != %d", a, b)
	}
	if chatID("founder") == chatID("someone-else") {
		t.Fatalf("chatID must differ across distinct handles")
	}
}
