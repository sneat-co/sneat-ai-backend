// Package sneataiext registers the Sneat.ai extension with a Sneat host.
package sneataiext

import (
	"github.com/sneat-co/sneat-ai-backend/api4sneatai"
	"github.com/sneat-co/sneat-ai-backend/const4sneatai"
	"github.com/sneat-co/sneat-ai-backend/facade4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-go-core/extension"
)

// Dependencies are the host-provided adapters the extension needs.
type Dependencies struct {
	Ports ports.Ports
	// AppBaseURL is the UI host for deep links; "" = https://sneat.app.
	AppBaseURL string
}

// Extension builds the extension config. The host (sneat-go) supplies port
// adapters that call the owning extensions' facades; this module never
// imports them.
func Extension(deps Dependencies) extension.Config {
	f := facade4sneatai.New(deps.Ports, deps.AppBaseURL)
	return extension.NewExtension(const4sneatai.ExtensionID,
		extension.RegisterRoutes(func(handle extension.HTTPHandleFunc) {
			api4sneatai.RegisterHttpRoutes(handle, f)
		}),
	)
}
