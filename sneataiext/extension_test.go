package sneataiext

import (
	"context"
	"net/http"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/chatrunner/gateway"
	"github.com/sneat-co/sneat-ai-backend/const4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-go-core/extension"
)

type mockProtocolRunner struct {
	bound   gateway.Protocol
	members []ports.ChatRunner
}

func (m *mockProtocolRunner) RunTurn(ctx context.Context, request ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	return ports.ChatTurnResponse{}, nil
}

func (m *mockProtocolRunner) BindProtocol(p gateway.Protocol) {
	m.bound = p
}

func (m *mockProtocolRunner) Runners() []ports.ChatRunner {
	return m.members
}

func TestExtension_Comprehensive(t *testing.T) {
	// Nil runner
	cfgNil := Extension(Dependencies{})
	if cfgNil.ID() != const4sneatai.ExtensionID {
		t.Fatalf("expected ID %s, got %s", const4sneatai.ExtensionID, cfgNil.ID())
	}

	// Runner with nested members and protocol binding
	childRunner := &mockProtocolRunner{}
	parentRunner := &mockProtocolRunner{
		members: []ports.ChatRunner{childRunner},
	}

	deps := Dependencies{
		ChatRunner:     parentRunner,
		AppBaseURL:     "https://test.sneat.app",
		ChatAPIBaseURL: "https://api.test.sneat.cloud",
	}

	cfg := Extension(deps)
	if cfg.ID() != const4sneatai.ExtensionID {
		t.Fatalf("expected ID %s, got %s", const4sneatai.ExtensionID, cfg.ID())
	}
	if parentRunner.bound == nil {
		t.Fatal("expected parentRunner.bound to be non-nil")
	}
	if childRunner.bound == nil {
		t.Fatal("expected childRunner.bound to be non-nil")
	}

	// Register routes
	registered := make(map[string]bool)
	handle := func(method, path string, handler http.HandlerFunc) {
		registered[method+" "+path] = true
	}
	args := extension.NewModuleRegistrationArgs(handle, nil)
	cfg.Register(args)

	if len(registered) == 0 {
		t.Fatal("expected registered routes")
	}
}
