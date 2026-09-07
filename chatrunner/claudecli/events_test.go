package claudecli

import "testing"

func TestExtractActionIDs(t *testing.T) {
	text := "Committed act_7f3k9m2x and also act_7f3k9m2x again, plus act_ab12cd34."
	got := extractActionIDs(text)
	if len(got) != 2 {
		t.Fatalf("expected 2 unique ids, got %v", got)
	}
	if got[0] != "act_7f3k9m2x" || got[1] != "act_ab12cd34" {
		t.Fatalf("unexpected ids: %v", got)
	}
}

func TestExtractLinks(t *testing.T) {
	text := "See https://sneat.app/space/fam1/list/buy!groceries. Also (https://sneat.app/space/fam1/happening/h1)."
	got := extractLinks(text)
	if len(got) != 2 {
		t.Fatalf("expected 2 links, got %v", got)
	}
	if got[0] != "https://sneat.app/space/fam1/list/buy!groceries" {
		t.Fatalf("trailing punctuation not trimmed: %q", got[0])
	}
	if got[1] != "https://sneat.app/space/fam1/happening/h1" {
		t.Fatalf("trailing paren not trimmed: %q", got[1])
	}
}

func TestParseStreamLine(t *testing.T) {
	if _, ok := parseStreamLine([]byte("")); ok {
		t.Fatal("expected blank line to be rejected")
	}
	if _, ok := parseStreamLine([]byte("not json")); ok {
		t.Fatal("expected non-JSON line to be rejected")
	}
	ev, ok := parseStreamLine([]byte(`{"type":"result","result":"hi","num_turns":2}`))
	if !ok {
		t.Fatal("expected a valid result event to parse")
	}
	if ev.Result != "hi" || ev.NumTurns != 2 {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestToolCallsFrom(t *testing.T) {
	msg := &streamMessage{Content: []streamContentBlock{
		{Type: "text", Text: "thinking"},
		{Type: "tool_use", Name: "Bash", Input: map[string]any{"command": "sneat action commit --id act_x"}},
	}}
	calls := toolCallsFrom(msg)
	if len(calls) != 1 || calls[0].Name != "Bash" {
		t.Fatalf("unexpected calls: %+v", calls)
	}
}
