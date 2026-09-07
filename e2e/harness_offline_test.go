package e2e

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"chatwright.dev/runtime/claudeprint"
	"chatwright.dev/runtime/cw"
)

// TestOffline_HarnessWiring proves the e2e harness's capturingPlatform +
// chatID plumbing (chat.go) against a fake `claude` binary, offline, with no
// real claude process or sneat-local-server involved — the same technique
// claudeprint's own cw_integration_test.go uses. It fakes one Bash tool_use
// block carrying a `sneat action commit` call, so expectSneatCommit and the
// ToolCalls/Metrics accessors this package's live scenarios depend on are
// proven end to end in CI.
func TestOffline_HarnessWiring(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fake-claude")
	script := "#!/usr/bin/env bash\nset -u\n" +
		`prompt=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-p" ]; then prompt="$arg"; fi
  prev="$arg"
done
cat <<EOF
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"sneat action commit act_offline01"}}]}}
{"type":"result","subtype":"success","is_error":false,"result":"Added: $prompt. https://sneat.app/space/family/sp1/list/buy/groceries","num_turns":2,"total_cost_usd":0.004,"duration_ms":42}
EOF
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	opts := claudeprint.Options{
		ClaudeBinary: path,
		WorkDir:      t.TempDir(),
		TurnTimeout:  10 * time.Second,
	}
	plat := &capturingPlatform{opts: opts}
	w := cw.New(t, cw.OnPlatform(plat), cw.WithSafetyTimeout(5*time.Second))

	user := cw.User{ID: "founder", FirstName: "Alexander"}
	chat := w.PrivateChat(user)
	reply := chat.SendText("Buy shoes.").ExpectBotMessage().Snapshot().Text

	link := expectLink(t, reply)
	if link != "https://sneat.app/space/family/sp1/list/buy/groceries" {
		t.Fatalf("unexpected link: %q", link)
	}

	l := &liveChat{t: t, plat: plat, user: user}
	calls := l.ToolCalls()
	cmd := expectSneatCommit(t, calls)
	if cmd != "sneat action commit act_offline01" {
		t.Fatalf("got %q", cmd)
	}

	metrics := l.Metrics()
	if len(metrics) != 1 || metrics[0].NumTurns != 2 {
		t.Fatalf("unexpected metrics: %v", metrics)
	}
}
