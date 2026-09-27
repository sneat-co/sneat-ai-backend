package claudecli

import (
	"testing"
	"time"
)

func TestOptions(t *testing.T) {
	// Defaults
	empty := Options{}
	if empty.binary() != defaultClaudeBinary {
		t.Fatalf("expected default binary, got %s", empty.binary())
	}
	if empty.maxTurns() != defaultMaxTurns {
		t.Fatalf("expected default maxTurns, got %d", empty.maxTurns())
	}
	if empty.timeout() != defaultTimeout {
		t.Fatalf("expected default timeout, got %v", empty.timeout())
	}
	if empty.allowedTools() != defaultAllowedTools {
		t.Fatalf("expected default allowedTools, got %s", empty.allowedTools())
	}

	// Explicit
	custom := Options{
		Binary:       "my-claude",
		MaxTurns:     5,
		Timeout:      10 * time.Second,
		AllowedTools: "Read,Write",
	}
	if custom.binary() != "my-claude" {
		t.Fatalf("expected my-claude, got %s", custom.binary())
	}
	if custom.maxTurns() != 5 {
		t.Fatalf("expected 5, got %d", custom.maxTurns())
	}
	if custom.timeout() != 10*time.Second {
		t.Fatalf("expected 10s, got %v", custom.timeout())
	}
	if custom.allowedTools() != "Read,Write" {
		t.Fatalf("expected Read,Write, got %s", custom.allowedTools())
	}
}
