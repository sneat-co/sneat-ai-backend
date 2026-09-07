package claudecli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/sneat-co/sneat-ai-backend/ports"
)

// scannerBufSize bounds a single stream-json line; the default 64KiB is too
// small for a tool_use block carrying a large tool result.
const scannerBufSize = 10 << 20 // 10MiB

// maxStderrTail bounds how much of a failed turn's stderr is kept in the
// returned error.
const maxStderrTail = 4096

// Runner implements ports.ChatRunner by spawning the `claude` CLI in print
// mode. Build with New; construct with NewRunner only in tests that need
// direct access to unexported fields.
type Runner struct {
	opts Options

	mu       sync.Mutex
	sessions map[string]string // conversationID -> claude --session-id
}

var _ ports.ChatRunner = (*Runner)(nil)

// New builds a Runner over opts.
func New(opts Options) *Runner {
	return &Runner{opts: opts, sessions: map[string]string{}}
}

// Name identifies this runner for audit (dbo4sneatai.ConversationDbo.Runner).
func (r *Runner) Name() string { return "claude-cli" }

// sessionFor returns the claude session ID for conversationID, and whether
// this is that conversation's first turn (which must pass --session-id
// rather than --resume).
func (r *Runner) sessionFor(conversationID string) (sessionID string, first bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.sessions[conversationID]; ok {
		return id, false
	}
	id := newSessionID()
	r.sessions[conversationID] = id
	return id, true
}

// newSessionID returns a random RFC 4122 v4 UUID, used as claude's
// --session-id.
func newSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// workDir returns (creating if needed) the per-conversation scratch
// directory, seeded with a CLAUDE.md naming the Space.
func (r *Runner) workDir(request ports.ChatTurnRequest) (string, error) {
	root := r.opts.WorkDirRoot
	if root == "" {
		root = os.TempDir()
	}
	dir := filepath.Join(root, "sneatai-chat", sanitizeForPath(request.ConversationID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create workdir: %w", err)
	}
	claudeMD := filepath.Join(dir, "CLAUDE.md")
	if _, err := os.Stat(claudeMD); os.IsNotExist(err) {
		content := fmt.Sprintf("Use the `sneat` skill for lists, calendar, contacts, birthdays. The space id is %s — always pass `--space %s`. Reply in plain text.\n", request.SpaceID, request.SpaceID)
		if err := os.WriteFile(claudeMD, []byte(content), 0o644); err != nil {
			return "", fmt.Errorf("write CLAUDE.md: %w", err)
		}
	}
	return dir, nil
}

func sanitizeForPath(s string) string {
	if s == "" {
		return "default"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

// ProviderID is how this runner is selected in ChatTurnRequest.Provider.
const ProviderID = "claude-cli"

// models the local claude CLI accepts as --model aliases.
var models = []ports.ChatModel{{ID: "haiku", Title: "Claude Haiku (CLI)"}, {ID: "sonnet", Title: "Claude Sonnet (CLI)"}, {ID: "opus", Title: "Claude Opus (CLI)"}}

// ChatProviders implements ports.ChatCatalog.
func (r *Runner) ChatProviders() []ports.ChatProvider {
	def := r.opts.Model
	if def == "" {
		def = "haiku"
	}
	return []ports.ChatProvider{{ID: ProviderID, Title: "Claude Code CLI (local subscription)", Models: models, DefaultModel: def}}
}

// modelFor is the request's model when set, else the configured default.
func (r *Runner) modelFor(request ports.ChatTurnRequest) string {
	if request.Model != "" {
		return request.Model
	}
	return r.opts.Model
}

// buildArgs assembles the claude command line for one turn.
func (r *Runner) buildArgs(sessionID string, first bool, request ports.ChatTurnRequest) []string {
	args := []string{"-p", request.Text, "--output-format", "stream-json", "--verbose"}
	if model := r.modelFor(request); model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, "--max-turns", strconv.Itoa(r.opts.maxTurns()))
	args = append(args, "--allowedTools", r.opts.allowedTools())
	if r.opts.PluginDir != "" {
		args = append(args, "--plugin-dir", r.opts.PluginDir)
	}
	if r.opts.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", r.opts.SystemPrompt)
	}
	if first {
		args = append(args, "--session-id", sessionID)
	} else {
		args = append(args, "--resume", sessionID)
	}
	return args
}

// sanitizedEnviron returns os.Environ() with every "CLAUDE*"-prefixed
// variable removed (so a claude session this process is itself running
// under does not leak into the child and make it misidentify itself as a
// nested session), plus the sneat CLI credentials for request's caller and
// a private SNEAT_CONFIG_DIR under workDir.
func sanitizedEnviron(workDir string, request ports.ChatTurnRequest) []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+4)
	for _, kv := range base {
		if strings.HasPrefix(kv, "CLAUDE") {
			continue
		}
		out = append(out, kv)
	}
	out = append(out,
		"SNEAT_API_TOKEN="+bareToken(request.Token),
		"SNEAT_API_BASE_URL="+request.APIBaseURL,
		"SNEAT_CONFIG_DIR="+filepath.Join(workDir, "cfg"),
	)
	return out
}

// bareToken strips a "Bearer " scheme from an Authorization header value:
// the sneat CLI adds the scheme itself, so passing the header through
// verbatim produced "Bearer Bearer …" and a 401 on every CLI call.
func bareToken(token string) string {
	token = strings.TrimSpace(token)
	if len(token) > 7 && strings.EqualFold(token[:7], "bearer ") {
		return strings.TrimSpace(token[7:])
	}
	return token
}

// RunTurn spawns one `claude -p` process for request and parses its
// stream-json output into a ChatTurnResponse.
func (r *Runner) RunTurn(ctx context.Context, request ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	var response ports.ChatTurnResponse

	dir, err := r.workDir(request)
	if err != nil {
		return response, err
	}

	sessionID, first := r.sessionFor(request.ConversationID)
	args := r.buildArgs(sessionID, first, request)

	ctx, cancel := context.WithTimeout(ctx, r.opts.timeout())
	defer cancel()

	cmd := exec.CommandContext(ctx, r.opts.binary(), args...)
	cmd.Dir = dir
	cmd.Env = sanitizedEnviron(dir, request)

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return response, fmt.Errorf("open %s: %w", os.DevNull, err)
	}
	defer func() { _ = devNull.Close() }()
	cmd.Stdin = devNull

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return response, fmt.Errorf("stdout pipe: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return response, fmt.Errorf("start %s: %w", r.opts.binary(), err)
	}

	var resultText string
	var haveResult, resultIsError bool
	var usage ports.ChatUsage
	var toolCalls []ports.ToolCallSummary
	var actionIDs, links []string

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), scannerBufSize)
	for scanner.Scan() {
		ev, ok := parseStreamLine(scanner.Bytes())
		if !ok {
			continue
		}
		switch ev.Type {
		case "assistant":
			for _, call := range toolCallsFrom(ev.Message) {
				summary := call.Name
				if cmdStr, ok := call.Input["command"].(string); ok {
					summary = cmdStr
					if strings.Contains(cmdStr, "sneat action commit") || strings.Contains(cmdStr, "sneat action add") {
						actionIDs = append(actionIDs, extractActionIDs(cmdStr)...)
					}
				}
				toolCalls = append(toolCalls, ports.ToolCallSummary{Name: call.Name, Summary: summary})
			}
			for _, block := range ev.Message.contentTexts() {
				links = append(links, extractLinks(block)...)
			}
		case "result":
			haveResult = true
			resultText = ev.Result
			resultIsError = ev.IsError
			usage = ports.ChatUsage{Turns: ev.NumTurns, CostMicroUSD: int64(ev.TotalCostUSD * 1_000_000), DurationMS: ev.DurationMS}
		}
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()

	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return response, fmt.Errorf("claude turn timed out after %s: %s", r.opts.timeout(), stderrTail(&stderr))
	case waitErr != nil:
		return response, fmt.Errorf("claude exited: %w: %s", waitErr, stderrTail(&stderr))
	case scanErr != nil:
		return response, fmt.Errorf("reading claude output: %w", scanErr)
	case !haveResult:
		return response, fmt.Errorf("claude produced no result event: %s", stderrTail(&stderr))
	case resultIsError:
		return response, fmt.Errorf("claude turn error: %s", resultText)
	}

	actionIDs = append(actionIDs, extractActionIDs(resultText)...)
	links = append(links, extractLinks(resultText)...)

	response = ports.ChatTurnResponse{
		Reply:     resultText,
		ActionIDs: uniqueMatches(actionIDs),
		Links:     uniqueMatches(links),
		ToolCalls: toolCalls,
		Usage:     usage,
	}
	response.Provider, response.Model = ProviderID, r.modelFor(request)
	return response, nil
}

func stderrTail(buf *bytes.Buffer) string {
	s := buf.String()
	if len(s) <= maxStderrTail {
		return s
	}
	return "…(truncated)…" + s[len(s)-maxStderrTail:]
}

// contentTexts returns the "text" content blocks of an assistant message.
func (m *streamMessage) contentTexts() []string {
	if m == nil {
		return nil
	}
	var out []string
	for _, b := range m.Content {
		if b.Type == "text" && b.Text != "" {
			out = append(out, b.Text)
		}
	}
	return out
}
