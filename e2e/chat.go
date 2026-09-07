package e2e

import (
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"chatwright.dev/runtime/claudeprint"
	"chatwright.dev/runtime/cw"
	"chatwright.dev/runtime/platform"
)

// sneatSystemPrompt matches the working manual harness
// (scratchpad/matrix.sh): it stops the model from asking whether to
// proceed and restricts it to answering only the questions Sneat itself
// returns.
const sneatSystemPrompt = "You are Sneat.ai, the assistant of a family space. " +
	"Act on requests directly with the sneat skill; never ask whether to proceed " +
	"or offer a menu of options. Ask the user only the questions Sneat returns."

// defaultModel is used when SNEAT_AI_E2E_MODEL is unset — a small model
// keeps the live suite cheap.
const defaultModel = "haiku"

// capturingPlatform is a thin platform.Platform that keeps the concrete
// *claudeprint.Emulator constructed by Start, so callers can reach
// claudeprint-specific accessors (ToolCalls, Metrics) that platform.Emulator
// itself does not expose.
type capturingPlatform struct {
	opts claudeprint.Options
	emu  *claudeprint.Emulator
}

func (capturingPlatform) Name() string { return "claudeprint" }

func (p *capturingPlatform) Start() platform.Emulator {
	p.emu = claudeprint.NewEmulator(p.opts)
	return p.emu
}

// liveChat bundles a Chatwright chat driving a real `claude` session
// against the sneat skill, plus the emulator handle scenarios need to read
// tool calls and metrics.
type liveChat struct {
	t    *testing.T
	cw   *cw.Chatwright
	plat *capturingPlatform
	user cw.User
	chat *cw.Chat
}

// newChat starts a fresh claude-code print-mode session wired to s: the
// sneat CLI and skill authenticate as u1 against s's base URL, with a
// scratch CLAUDE.md telling the model s's family space id so it always
// passes --space explicitly (matches the working manual harness).
func newChat(t *testing.T, s *sneat) *liveChat {
	t.Helper()

	workDir := t.TempDir()
	claudeMD := fmt.Sprintf(
		"Use the `sneat` skill for lists, calendar, contacts, birthdays. "+
			"The space id is %s — always pass `--space %s`. Reply in plain text.\n",
		s.spaceID, s.spaceID)
	if err := os.WriteFile(filepath.Join(workDir, "CLAUDE.md"), []byte(claudeMD), 0o644); err != nil {
		t.Fatalf("write CLAUDE.md: %v", err)
	}

	configDir := t.TempDir()
	model := envOr("SNEAT_AI_E2E_MODEL", defaultModel)
	cliDir := filepath.Dir(s.cliPath)

	opts := claudeprint.Options{
		Model:        model,
		WorkDir:      workDir,
		PluginDirs:   []string{s.pluginDir},
		AllowedTools: "Bash,Skill,Read",
		MaxTurns:     14,
		ClaudeBinary: envOr("SNEAT_AI_E2E_CLAUDE_BIN", "claude"),
		TurnTimeout:  safetyTimeoutFor(model),
		Env: map[string]string{
			"SNEAT_API_TOKEN":    "dev:u1",
			"SNEAT_API_BASE_URL": s.baseURL,
			"SNEAT_CONFIG_DIR":   configDir,
			"PATH":               cliDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		},
		ExtraArgs: []string{"--append-system-prompt", sneatSystemPrompt},
	}
	plat := &capturingPlatform{opts: opts}

	w := cw.New(t, cw.OnPlatform(plat), cw.WithSafetyTimeout(safetyTimeoutFor(model)))
	user := cw.User{ID: "founder", FirstName: "Alexander"}
	chat := w.PrivateChat(user)

	lc := &liveChat{t: t, cw: w, plat: plat, user: user, chat: chat}
	lastChatMu.Lock()
	lastChat[t] = lc
	lastChatMu.Unlock()
	return lc
}

// lastChat lets TestLive_Matrix recover the *liveChat a scenario function
// created (scenario functions only take a *testing.T, so they cannot return
// it directly) in order to read its Metrics() after the subtest completes.
// Keyed by *testing.T so concurrent subtests never collide.
var (
	lastChatMu sync.Mutex
	lastChat   = map[*testing.T]*liveChat{}
)

// safetyTimeoutFor gives a real claude turn (agentic tool use, network
// round-trips) far more than Chatwright's 5s default, without being so long
// that a hung run blocks the suite forever. model is currently unused but
// kept as a seam for per-model tuning.
func safetyTimeoutFor(_ string) time.Duration {
	return 3 * time.Minute
}

// chatID reproduces cw's unexported userChatID hash (fnv64a of the handle,
// masked positive) so liveChat can address claudeprint's emulator directly
// with the same chat identity cw.Chat uses internally. cw exposes no public
// accessor for it, so this is the deliberate seam: keep it byte-for-byte in
// sync with chatwright.dev/runtime/cw.userChatID.
func chatID(handle string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(handle))
	id := int64(h.Sum64() & 0x7fffffffffff)
	if id == 0 {
		id = 1
	}
	return id
}

// Send delivers text as the user and returns the bot's reply text (waiting
// up to the chat's safety timeout).
func (l *liveChat) Send(text string) string {
	l.t.Helper()
	return l.chat.SendText(text).ExpectBotMessage().Snapshot().Text
}

// ToolCalls returns every tool_use block captured for this chat so far,
// across every turn, in order.
func (l *liveChat) ToolCalls() []claudeprint.ToolCall {
	l.t.Helper()
	if l.plat.emu == nil {
		l.t.Fatalf("chatID: emulator not started yet")
	}
	return l.plat.emu.ToolCalls(chatID(l.user.ID))
}

// Metrics returns the per-turn accounting captured for this chat so far.
func (l *liveChat) Metrics() []claudeprint.TurnMetrics {
	l.t.Helper()
	if l.plat.emu == nil {
		l.t.Fatalf("chatID: emulator not started yet")
	}
	return l.plat.emu.Metrics(chatID(l.user.ID))
}
