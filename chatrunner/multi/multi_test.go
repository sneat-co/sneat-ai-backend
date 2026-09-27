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
	if r.Name() != "multi" {
		t.Fatalf("expected multi, got %s", r.Name())
	}
	if got := r.Runners(); len(got) != 2 {
		t.Fatalf("expected 2 runners, got %d", len(got))
	}

	// Test runner that does not implement ChatCatalog
	plain := &plainStub{}
	rPlain := New(plain)
	if providers := rPlain.ChatProviders(); len(providers) != 0 {
		t.Fatalf("expected 0 providers, got %d", len(providers))
	}
	if _, err := rPlain.RunTurn(context.Background(), ports.ChatTurnRequest{Provider: "some"}); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("expected ErrUnknownProvider, got %v", err)
	}
}

type plainStub struct{}

func (p *plainStub) RunTurn(context.Context, ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	return ports.ChatTurnResponse{}, nil
}

