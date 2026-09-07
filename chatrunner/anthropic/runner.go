// Package anthropic will hold the production ChatRunner: an in-process
// caller of the Anthropic Messages API (via sneat-go/pkg/ai's aigateway
// client) with tool-use definitions generated from actionspec.CurrentSchema,
// calling facade4sneatai directly rather than shelling out to a CLI.
//
// It is out of scope for this change (see docs/chat-part-2.md for the design
// sketch). New returns a runner whose RunTurn always fails, so a host can
// wire it in ahead of time without it silently doing nothing.
package anthropic

import (
	"context"
	"errors"

	"github.com/sneat-co/sneat-ai-backend/ports"
)

// ErrNotImplemented is returned by every RunTurn call.
var ErrNotImplemented = errors.New("production chat runner is part 2 (see docs/chat-part-2.md)")

// Runner is the not-yet-implemented production ChatRunner.
type Runner struct{}

var _ ports.ChatRunner = Runner{}

// New returns a Runner. It exists so callers can wire the type in now; every
// RunTurn call fails with ErrNotImplemented until part 2 lands.
func New() Runner { return Runner{} }

// Name identifies this runner for audit.
func (Runner) Name() string { return "anthropic" }

// RunTurn always returns ErrNotImplemented.
func (Runner) RunTurn(context.Context, ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	return ports.ChatTurnResponse{}, ErrNotImplemented
}
