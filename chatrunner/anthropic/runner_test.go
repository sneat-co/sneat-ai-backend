package anthropic

import (
	"context"
	"errors"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/ports"
)

func TestRunTurn_NotImplemented(t *testing.T) {
	r := New()
	if r.Name() != "anthropic" {
		t.Fatalf("unexpected name: %q", r.Name())
	}
	_, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{})
	if !errors.Is(err, ErrNotImplemented) {
		t.Fatalf("expected ErrNotImplemented, got %v", err)
	}
}
