package multi

import (
	"context"
	"errors"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/ports"
)

type stub struct {
	providers []ports.ChatProvider
	calls     int
}

func (s *stub) ChatProviders() []ports.ChatProvider { return s.providers }
func (s *stub) RunTurn(context.Context, ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	s.calls++
	return ports.ChatTurnResponse{Reply: s.providers[0].ID}, nil
}

func TestRoutesByProvider(t *testing.T) {
	a := &stub{providers: []ports.ChatProvider{{ID: "claude-cli"}}}
	b := &stub{providers: []ports.ChatProvider{{ID: "anthropic"}, {ID: "zai"}}}
	r := New(a, nil, b)
	if got := r.ChatProviders(); len(got) != 3 || got[2].ID != "zai" {
		t.Fatalf("%+v", got)
	}
	if resp, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{}); err != nil || resp.Reply != "claude-cli" {
		t.Fatalf("default: %v %+v", err, resp)
	}
	if resp, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{Provider: "zai"}); err != nil || resp.Reply != "anthropic" || b.calls != 1 {
		t.Fatalf("zai: %v %+v", err, resp)
	}
	if _, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{Provider: "nope"}); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := New().RunTurn(context.Background(), ports.ChatTurnRequest{}); err == nil {
		t.Fatal("empty runner must fail")
	}
}
