package claudecli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sneat-co/sneat-ai-backend/ports"
)

// writeFakeClaude writes script (a bash script body, without the shebang
// line) to an executable file in t.TempDir() and returns its path. It
// stands in for a real `claude` binary, exercising the exact stream-json
// protocol RunTurn parses without any network call or credentials.
func writeFakeClaude(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-claude")
	content := "#!/usr/bin/env bash\nset -u\n" + script + "\n"
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	return path
}

func TestRunTurn_FirstTurnSessionID_SecondTurnResume(t *testing.T) {
	stateFile := filepath.Join(t.TempDir(), "state")
	script := `
prompt=""
session=""
mode=""
prev=""
for arg in "$@"; do
  case "$prev" in
    -p) prompt="$arg" ;;
    --session-id) session="$arg"; mode="new" ;;
    --resume) session="$arg"; mode="resume" ;;
  esac
  prev="$arg"
done

if [ "$mode" = "new" ]; then
  echo -n "$session" > "` + stateFile + `"
  result="turn1:$prompt"
else
  stored="$(cat "` + stateFile + `" 2>/dev/null || true)"
  if [ "$stored" != "$session" ]; then
    echo "session mismatch: stored=$stored got=$session" >&2
    exit 1
  fi
  result="turn2-resumed:$prompt"
fi

echo "{\"type\":\"result\",\"is_error\":false,\"result\":\"$result\",\"num_turns\":1,\"total_cost_usd\":0.01,\"duration_ms\":42}"
`
	bin := writeFakeClaude(t, script)
	r := New(Options{Binary: bin, WorkDirRoot: t.TempDir(), Timeout: 10 * time.Second})

	req := ports.ChatTurnRequest{UserID: "u1", SpaceID: "fam1", ConversationID: "conv_1", Text: "hello"}
	resp1, err := r.RunTurn(context.Background(), req)
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	if resp1.Reply != "turn1:hello" {
		t.Fatalf("turn 1 reply = %q", resp1.Reply)
	}
	if resp1.Usage.Turns != 1 || resp1.Usage.CostMicroUSD != 10000 || resp1.Usage.DurationMS != 42 {
		t.Fatalf("unexpected usage: %+v", resp1.Usage)
	}

	req.Text = "again"
	resp2, err := r.RunTurn(context.Background(), req)
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	if resp2.Reply != "turn2-resumed:again" {
		t.Fatalf("turn 2 reply = %q", resp2.Reply)
	}
}

func TestRunTurn_CollectsToolCallsActionIDsAndLinks(t *testing.T) {
	script := `
echo '{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Check https://sneat.app/extra"},{"type":"tool_use","name":"Bash","input":{"command":"sneat action commit --id act_ab12cd34"}}]}}'
echo '{"type":"result","is_error":false,"result":"Done. See https://sneat.app/space/fam1/list/buy!groceries.","num_turns":2,"total_cost_usd":0.05,"duration_ms":900}'
`
	bin := writeFakeClaude(t, script)
	r := New(Options{Binary: bin, WorkDirRoot: t.TempDir(), Timeout: 10 * time.Second})

	resp, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "conv_2", Text: "Buy shoes"})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "Bash" {
		t.Fatalf("unexpected tool calls: %+v", resp.ToolCalls)
	}
	if len(resp.ActionIDs) != 1 || resp.ActionIDs[0] != "act_ab12cd34" {
		t.Fatalf("unexpected action ids: %+v", resp.ActionIDs)
	}
	if len(resp.Links) != 2 || resp.Links[0] != "https://sneat.app/extra" || resp.Links[1] != "https://sneat.app/space/fam1/list/buy!groceries" {
		t.Fatalf("unexpected links: %+v", resp.Links)
	}
}

func TestRunTurn_ResultIsError_ReturnsError(t *testing.T) {
	script := `echo '{"type":"result","is_error":true,"result":"boom"}'`
	bin := writeFakeClaude(t, script)
	r := New(Options{Binary: bin, WorkDirRoot: t.TempDir(), Timeout: 10 * time.Second})

	_, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "conv_3", Text: "x"})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected an error mentioning the result text, got %v", err)
	}
}

func TestRunTurn_NonZeroExit_ReturnsError(t *testing.T) {
	script := `echo "bad thing" >&2; exit 1`
	bin := writeFakeClaude(t, script)
	r := New(Options{Binary: bin, WorkDirRoot: t.TempDir(), Timeout: 10 * time.Second})

	_, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "conv_4", Text: "x"})
	if err == nil {
		t.Fatal("expected an error for a non-zero claude exit")
	}
}

func TestRunTurn_PassesEnvAndCreatesCLAUDEMd(t *testing.T) {
	root := t.TempDir()
	script := `
echo "TOKEN=$SNEAT_API_TOKEN" >&2
echo "BASE=$SNEAT_API_BASE_URL" >&2
echo '{"type":"result","is_error":false,"result":"ok"}'
`
	bin := writeFakeClaude(t, script)
	r := New(Options{Binary: bin, WorkDirRoot: root, Timeout: 10 * time.Second})

	_, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{
		SpaceID: "fam1", ConversationID: "conv_5", Text: "x",
		Token: "Bearer dev:u1", APIBaseURL: "http://127.0.0.1:4310/v0/",
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	claudeMD := filepath.Join(root, "sneatai-chat", "conv_5", "CLAUDE.md")
	content, err := os.ReadFile(claudeMD)
	if err != nil {
		t.Fatalf("expected CLAUDE.md to be written: %v", err)
	}
	if !strings.Contains(string(content), "fam1") {
		t.Fatalf("expected CLAUDE.md to name the space id, got %q", content)
	}
}

func TestRunner_Name(t *testing.T) {
	r := New(Options{})
	if r.Name() != "claude-cli" {
		t.Fatalf("unexpected name: %q", r.Name())
	}
}

func TestSanitizedEnvironStripsBearerScheme(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Bearer dev:u1", "dev:u1"},
		{"bearer abc", "abc"},
		{"dev:u1", "dev:u1"},
		{"", ""},
	} {
		env := sanitizedEnviron(t.TempDir(), ports.ChatTurnRequest{Token: tc.in, APIBaseURL: "http://127.0.0.1:1/v0/"})
		var got string
		for _, kv := range env {
			if strings.HasPrefix(kv, "SNEAT_API_TOKEN=") {
				got = strings.TrimPrefix(kv, "SNEAT_API_TOKEN=")
			}
		}
		if got != tc.want {
			t.Errorf("token %q: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestModelForAndCatalog(t *testing.T) {
	r := New(Options{Model: "sonnet"})
	if r.modelFor(ports.ChatTurnRequest{}) != "sonnet" || r.modelFor(ports.ChatTurnRequest{Model: "opus"}) != "opus" {
		t.Fatal("modelFor")
	}
	got := r.ChatProviders()
	if len(got) != 1 || got[0].ID != ProviderID || got[0].DefaultModel != "sonnet" || len(got[0].Models) != 3 {
		t.Fatalf("%+v", got)
	}
}

func TestRunnerEdgeCases(t *testing.T) {
	// ChatProviders with default model
	rEmpty := New(Options{})
	providers := rEmpty.ChatProviders()
	if providers[0].DefaultModel != "haiku" {
		t.Fatalf("expected haiku, got %s", providers[0].DefaultModel)
	}

	// sanitizeForPath
	if s := sanitizeForPath(""); s != "default" {
		t.Fatalf("expected default, got %s", s)
	}
	if s := sanitizeForPath("a!b@c#d"); s != "a_b_c_d" {
		t.Fatalf("expected a_b_c_d, got %s", s)
	}

	// buildArgs with Model, PluginDir, SystemPrompt
	rCustom := New(Options{
		PluginDir:    "/plugins/sneat",
		SystemPrompt: "Always be helpful",
	})
	args := rCustom.buildArgs("sess1", false, ports.ChatTurnRequest{
		Text:  "hi",
		Model: "sonnet",
	})
	argsStr := strings.Join(args, " ")
	if !strings.Contains(argsStr, "--model sonnet") ||
		!strings.Contains(argsStr, "--plugin-dir /plugins/sneat") ||
		!strings.Contains(argsStr, "--append-system-prompt Always be helpful") ||
		!strings.Contains(argsStr, "--resume sess1") {
		t.Fatalf("unexpected args: %v", args)
	}

	// sanitizedEnviron filters CLAUDE*
	t.Setenv("CLAUDE_TEST_SECRET", "supersecret")
	env := sanitizedEnviron(t.TempDir(), ports.ChatTurnRequest{Token: "t"})
	for _, kv := range env {
		if strings.HasPrefix(kv, "CLAUDE") {
			t.Fatalf("found CLAUDE var in sanitized env: %s", kv)
		}
	}

	// workDir with empty WorkDirRoot (defaults to os.TempDir())
	dir, err := rEmpty.workDir(ports.ChatTurnRequest{ConversationID: "conv_test_empty_root", SpaceID: "sp1"})
	if err != nil {
		t.Fatalf("workDir empty root: %v", err)
	}
	if !strings.Contains(dir, os.TempDir()) {
		t.Fatalf("expected dir to be under os.TempDir(), got %s", dir)
	}

	// workDir error when MkdirAll fails
	fileAsRoot := filepath.Join(t.TempDir(), "notadir")
	if err := os.WriteFile(fileAsRoot, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rBadRoot := New(Options{WorkDirRoot: fileAsRoot})
	if _, err := rBadRoot.workDir(ports.ChatTurnRequest{ConversationID: "c1"}); err == nil {
		t.Fatal("expected workDir error when root is a file")
	}

	// workDir error when WriteFile fails
	roRoot := t.TempDir()
	readOnlyDir := filepath.Join(roRoot, "sneatai-chat", "conv_ro")
	if err := os.MkdirAll(readOnlyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(readOnlyDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(readOnlyDir, 0o755) }()
	rRO := New(Options{WorkDirRoot: roRoot})
	if _, err := rRO.workDir(ports.ChatTurnRequest{ConversationID: "conv_ro", SpaceID: "sp1"}); err == nil {
		t.Fatal("expected workDir error when directory is read-only")
	}

	// RunTurn when workDir fails
	if _, err := rBadRoot.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "c1"}); err == nil {
		t.Fatal("expected RunTurn error when workDir fails")
	}

	// RunTurn when binary does not exist (cmd.Start failure)
	rBadBin := New(Options{Binary: "/path/to/nonexistent/claude/bin", WorkDirRoot: t.TempDir()})
	if _, err := rBadBin.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "c2"}); err == nil {
		t.Fatal("expected error for nonexistent binary")
	}

	// RunTurn with non-JSON line + sneat action add tool call
	script := `
echo "regular logging not json"
echo '{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"sneat action add --id act_added99"}}]}}'
echo '{"type":"result","is_error":false,"result":"Done","num_turns":1,"total_cost_usd":0.01,"duration_ms":10}'
`
	bin := writeFakeClaude(t, script)
	rStream := New(Options{Binary: bin, WorkDirRoot: t.TempDir(), Timeout: 5 * time.Second})
	resp, err := rStream.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "c3", Text: "add"})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if len(resp.ActionIDs) != 1 || resp.ActionIDs[0] != "act_added99" {
		t.Fatalf("expected act_added99, got %v", resp.ActionIDs)
	}

	// RunTurn with timeout
	scriptTimeout := `sleep 2; echo '{"type":"result","is_error":false,"result":"late"}'`
	binTimeout := writeFakeClaude(t, scriptTimeout)
	rTimeout := New(Options{Binary: binTimeout, WorkDirRoot: t.TempDir(), Timeout: 50 * time.Millisecond})
	if _, err := rTimeout.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "c4", Text: "slow"}); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}

	// RunTurn when no result event is produced
	scriptNoResult := `echo "just output without result event"`
	binNoResult := writeFakeClaude(t, scriptNoResult)
	rNoResult := New(Options{Binary: binNoResult, WorkDirRoot: t.TempDir(), Timeout: 5 * time.Second})
	if _, err := rNoResult.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "c5", Text: "no-result"}); err == nil || !strings.Contains(err.Error(), "no result event") {
		t.Fatalf("expected no result event error, got %v", err)
	}

	// Stderr truncation when stderr > 4096 bytes
	scriptLargeStderr := `
python3 -c "import sys; sys.stderr.write('E' * 5000)"
exit 1
`
	binLargeStderr := writeFakeClaude(t, scriptLargeStderr)
	rStderr := New(Options{Binary: binLargeStderr, WorkDirRoot: t.TempDir(), Timeout: 5 * time.Second})
	if _, err := rStderr.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "c6", Text: "fail"}); err == nil || !strings.Contains(err.Error(), "…(truncated)…") {
		t.Fatalf("expected truncated stderr in error, got %v", err)
	}

	// Scan error when line exceeds scanner buffer size
	origBufSize := scannerBufSize
	scannerBufSize = 16
	defer func() { scannerBufSize = origBufSize }()

	scriptLongLine := `echo "this string is much longer than 16 bytes"`
	binLongLine := writeFakeClaude(t, scriptLongLine)
	rLong := New(Options{Binary: binLongLine, WorkDirRoot: t.TempDir(), Timeout: 5 * time.Second})
	if _, err := rLong.RunTurn(context.Background(), ports.ChatTurnRequest{ConversationID: "c7", Text: "long"}); err == nil || !strings.Contains(err.Error(), "reading claude output") {
		t.Fatalf("expected reading claude output error, got %v", err)
	}
}

