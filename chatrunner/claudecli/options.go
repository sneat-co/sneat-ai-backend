// Package claudecli implements ports.ChatRunner by spawning the local
// `claude` CLI in print mode, exactly like chatwright's claudeprint
// platform: one process per turn, `--session-id`/`--resume` keyed by
// conversation ID, a per-conversation workdir carrying a CLAUDE.md that
// names the Space, and the sneat CLI credentials passed through the
// environment.
package claudecli

import "time"

const (
	defaultAllowedTools = "Bash,Skill,Read"
	defaultClaudeBinary = "claude"
	defaultMaxTurns     = 14
	defaultTimeout      = 5 * time.Minute
)

// Options configures the Runner.
type Options struct {
	// Binary is the executable to run; defaults to "claude". Tests point it
	// at a fake shell script.
	Binary string
	// Model is passed as --model; empty omits the flag (claude picks its
	// own default).
	Model string
	// PluginDir is passed as --plugin-dir when non-empty (the sneat-ai
	// plugin providing the `sneat` skill).
	PluginDir string
	// MaxTurns is passed as --max-turns; defaults to 14.
	MaxTurns int
	// Timeout bounds one turn; defaults to 5 minutes.
	Timeout time.Duration
	// SystemPrompt is passed as --append-system-prompt.
	SystemPrompt string
	// WorkDirRoot is the parent directory under which one subdirectory per
	// conversation is created; defaults to os.TempDir().
	WorkDirRoot string
	// AllowedTools is passed as --allowedTools; defaults to "Bash,Skill,Read".
	AllowedTools string
}

func (o Options) binary() string {
	if o.Binary != "" {
		return o.Binary
	}
	return defaultClaudeBinary
}

func (o Options) maxTurns() int {
	if o.MaxTurns > 0 {
		return o.MaxTurns
	}
	return defaultMaxTurns
}

func (o Options) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return defaultTimeout
}

func (o Options) allowedTools() string {
	if o.AllowedTools != "" {
		return o.AllowedTools
	}
	return defaultAllowedTools
}
