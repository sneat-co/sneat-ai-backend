package claudecli

import (
	"reflect"
	"testing"
)

func TestParseStreamLineAndToolCalls(t *testing.T) {
	// Empty line
	if _, ok := parseStreamLine([]byte("  \n ")); ok {
		t.Fatal("expected ok=false for empty line")
	}
	// Invalid JSON
	if _, ok := parseStreamLine([]byte("{bad")); ok {
		t.Fatal("expected ok=false for bad json")
	}
	// Missing type
	if _, ok := parseStreamLine([]byte("{}")); ok {
		t.Fatal("expected ok=false for missing type")
	}
	// Valid event
	ev, ok := parseStreamLine([]byte(`{"type":"assistant"}`))
	if !ok || ev.Type != "assistant" {
		t.Fatalf("unexpected: %v, ok=%v", ev, ok)
	}

	// toolCallsFrom
	if got := toolCallsFrom(nil); got != nil {
		t.Fatalf("expected nil for nil msg, got %v", got)
	}
	msg := &streamMessage{
		Content: []streamContentBlock{
			{Type: "text", Text: "hi"},
			{Type: "tool_use", Name: "Bash"},
		},
	}
	calls := toolCallsFrom(msg)
	if len(calls) != 1 || calls[0].Name != "Bash" {
		t.Fatalf("unexpected calls: %+v", calls)
	}

	// contentTexts
	if got := (*streamMessage)(nil).contentTexts(); got != nil {
		t.Fatalf("expected nil for nil streamMessage, got %v", got)
	}
	texts := msg.contentTexts()
	if !reflect.DeepEqual(texts, []string{"hi"}) {
		t.Fatalf("unexpected contentTexts: %v", texts)
	}

	// uniqueMatches
	if got := uniqueMatches(nil); got != nil {
		t.Fatalf("expected nil for empty uniqueMatches, got %v", got)
	}
}
