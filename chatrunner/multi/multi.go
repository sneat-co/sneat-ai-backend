// Package multi routes chat turns to one of several runners by
// ChatTurnRequest.Provider, so a host can offer, say, the local claude CLI
// and the AI gateway providers side by side and let the UI choose.
package multi

import (
	"context"
	"errors"
	"fmt"

	"github.com/sneat-co/sneat-ai-backend/ports"
)

// ErrUnknownProvider is returned when no runner offers the requested provider.
var ErrUnknownProvider = errors.New("multi chat runner: unknown provider")

// Runner is a ports.ChatRunner over several runners that each implement
// ports.ChatCatalog. The first runner's first provider is the default.
type Runner struct {
	runners []ports.ChatRunner
}

var (
	_ ports.ChatRunner  = (*Runner)(nil)
	_ ports.ChatCatalog = (*Runner)(nil)
)

// New builds a Runner; nil runners are skipped.
func New(runners ...ports.ChatRunner) *Runner {
	r := &Runner{}
	for _, runner := range runners {
		if runner != nil {
			r.runners = append(r.runners, runner)
		}
	}
	return r
}

// Name identifies this runner for audit.
func (r *Runner) Name() string { return "multi" }

// Runners returns the wrapped runners (for hosts that need to bind them).
func (r *Runner) Runners() []ports.ChatRunner { return r.runners }

// ChatProviders implements ports.ChatCatalog.
func (r *Runner) ChatProviders() []ports.ChatProvider {
	var out []ports.ChatProvider
	for _, runner := range r.runners {
		if c, ok := runner.(ports.ChatCatalog); ok {
			out = append(out, c.ChatProviders()...)
		}
	}
	return out
}

// RunTurn routes to the runner offering request.Provider; an empty provider
// goes to the first runner.
func (r *Runner) RunTurn(ctx context.Context, request ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	if len(r.runners) == 0 {
		return ports.ChatTurnResponse{}, fmt.Errorf("%w: no runners", ErrUnknownProvider)
	}
	if request.Provider == "" {
		return r.runners[0].RunTurn(ctx, request)
	}
	for _, runner := range r.runners {
		c, ok := runner.(ports.ChatCatalog)
		if !ok {
			continue
		}
		for _, p := range c.ChatProviders() {
			if p.ID == request.Provider {
				return runner.RunTurn(ctx, request)
			}
		}
	}
	return ports.ChatTurnResponse{}, fmt.Errorf("%w: %s", ErrUnknownProvider, request.Provider)
}
