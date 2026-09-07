// Package sneataiext registers the Sneat.ai extension with a Sneat host.
package sneataiext

import (
	"github.com/sneat-co/sneat-ai-backend/api4sneatai"
	"github.com/sneat-co/sneat-ai-backend/chatrunner/gateway"
	"github.com/sneat-co/sneat-ai-backend/const4sneatai"
	"github.com/sneat-co/sneat-ai-backend/facade4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-go-core/extension"
)

// Dependencies are the host-provided adapters the extension needs.
type Dependencies struct {
	Ports ports.Ports
	// ChatRunner runs AI chat turns (POST chat_send). nil means chat_send
	// returns 501 "chat runner not configured" — every other route works.
	// A runner with BindProtocol(gateway.Protocol) is bound to the facade.
	ChatRunner ports.ChatRunner
	// AppBaseURL is the UI host for deep links; "" = https://sneat.app.
	AppBaseURL string
	// ChatAPIBaseURL is the Sneat API host handed to ChatRunner on every
	// turn (e.g. https://api.sneat.cloud/v0/, or the local server's own URL
	// in dev). Only meaningful when ChatRunner is set.
	ChatAPIBaseURL string
}

// Extension builds the extension config. The host (sneat-go) supplies port
// adapters that call the owning extensions' facades; this module never
// imports them.
func Extension(deps Dependencies) extension.Config {
	f := facade4sneatai.New(deps.Ports, deps.ChatRunner, deps.AppBaseURL, deps.ChatAPIBaseURL)
	// An in-process runner (chatrunner/gateway) drives the protocol through
	// the facade itself; it is built before the facade, so bind it here.
	bindProtocol(deps.ChatRunner, f)
	return extension.NewExtension(const4sneatai.ExtensionID,
		extension.RegisterRoutes(func(handle extension.HTTPHandleFunc) {
			api4sneatai.RegisterHttpRoutes(handle, f)
		}),
	)
}

// bindProtocol attaches the facade to every runner that drives the protocol
// in-process, looking through a multi runner's members.
func bindProtocol(runner ports.ChatRunner, f *facade4sneatai.Facade) {
	if runner == nil {
		return
	}
	if binder, ok := runner.(interface{ BindProtocol(gateway.Protocol) }); ok {
		binder.BindProtocol(f)
	}
	if m, ok := runner.(interface{ Runners() []ports.ChatRunner }); ok {
		for _, member := range m.Runners() {
			bindProtocol(member, f)
		}
	}
}
