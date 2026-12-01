// Package e2e drives a real `claude` (Sneat.ai) session, through the sneat
// CLI and skill, against a real sneat-local-server (in-memory Sneat, dev
// auth) using the Chatwright print-mode platform (chatwright.dev/runtime's
// claudeprint package). See README.md for how to run it and what it proves.
package e2e

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// skipUnlessLive gates every scenario that spawns a real `claude` process
// (and so costs real API usage) behind SNEAT_AI_E2E=1.
func skipUnlessLive(t *testing.T) {
	t.Helper()
	if os.Getenv("SNEAT_AI_E2E") != "1" {
		t.Skip("set SNEAT_AI_E2E=1 to run the live Chatwright suite (spawns real `claude` processes, costs API usage)")
	}
}

// envOr returns os.Getenv(key), or def when unset/empty.
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// freePort asks the OS for a free TCP port on 127.0.0.1.
func freePort(t testing.TB) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// --- building sneat-local-server and locating the sneat CLI, once per test binary ---

var buildServerOnce sync.Once
var serverBinPath string
var serverBuildErr error

// sneatGoDir locates the sneat-go checkout that owns cmd/sneat-local-server.
func sneatGoDir() string {
	return envOr("SNEAT_GO_DIR", "/home/ai/projects/sneat-co/sneat-go")
}

// buildLocalServer builds cmd/sneat-local-server once per test binary run
// and caches the resulting binary path.
func buildLocalServer(t testing.TB) string {
	t.Helper()
	buildServerOnce.Do(func() {
		dir := sneatGoDir()
		if _, err := os.Stat(dir); err != nil {
			serverBuildErr = fmt.Errorf("SNEAT_GO_DIR %q not found: %w (set SNEAT_GO_DIR to a sneat-go checkout)", dir, err)
			return
		}
		out := filepath.Join(os.TempDir(), fmt.Sprintf("sneat-local-server-e2e-%d", os.Getpid()))
		cmd := exec.Command("go", "build", "-o", out, "./cmd/sneat-local-server")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOFLAGS=-p=2")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			serverBuildErr = fmt.Errorf("go build ./cmd/sneat-local-server in %s: %w: %s", dir, err, stderr.String())
			return
		}
		serverBinPath = out
	})
	if serverBuildErr != nil {
		t.Fatal(serverBuildErr)
	}
	return serverBinPath
}

var buildCLIOnce sync.Once
var cliBinPath string
var cliBuildErr error

// sneatCLIDir locates the sneat-cli checkout, used to build the binary when
// SNEAT_CLI is unset and no `sneat` is on PATH.
func sneatCLIDir() string {
	return envOr("SNEAT_CLI_DIR", "/home/ai/projects/sneat-co/sneat-cli")
}

// locateSneatCLI resolves the `sneat` binary: $SNEAT_CLI, else `sneat` on
// PATH, else built once from SNEAT_CLI_DIR.
func locateSneatCLI(t testing.TB) string {
	t.Helper()
	if p := os.Getenv("SNEAT_CLI"); p != "" {
		return p
	}
	if p, err := exec.LookPath("sneat"); err == nil {
		return p
	}
	buildCLIOnce.Do(func() {
		dir := sneatCLIDir()
		if _, err := os.Stat(dir); err != nil {
			cliBuildErr = fmt.Errorf("SNEAT_CLI_DIR %q not found: %w (set SNEAT_CLI or SNEAT_CLI_DIR)", dir, err)
			return
		}
		out := filepath.Join(os.TempDir(), fmt.Sprintf("sneat-cli-e2e-%d", os.Getpid()))
		cmd := exec.Command("go", "build", "-o", out, "./cmd/sneat")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOFLAGS=-p=2")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			cliBuildErr = fmt.Errorf("go build ./cmd/sneat in %s: %w: %s", dir, err, stderr.String())
			return
		}
		cliBinPath = out
	})
	if cliBuildErr != nil {
		t.Fatal(cliBuildErr)
	}
	return cliBinPath
}

// pluginDir locates the sneat-ai skill plugin directory.
func pluginDir() string {
	return envOr("SNEAT_AI_DIR", "/home/ai/projects/sneat-co/sneat-ai")
}

// --- the running server + bootstrapped space ---

// sneat is a running sneat-local-server instance, bootstrapped with user u1,
// a family space, and the three contacts every scenario needs.
type sneat struct {
	t         *testing.T
	baseURL   string // e.g. "http://127.0.0.1:PORT/v0/"
	spaceID   string
	contacts  map[string]string // "vasilisa" | "alice" | "vanya" -> contact id
	cliPath   string
	pluginDir string
	cmd       *exec.Cmd
}

// startSneat builds (once) and starts a fresh sneat-local-server subprocess
// on a free port, bootstraps user u1 with a family space and the contacts
// Vasilisa (female), Alice (female) and Ivan/Vanya (male, nickname Vanya),
// and returns a handle. The server is stopped via t.Cleanup.
func startSneat(t *testing.T) *sneat {
	t.Helper()
	bin := buildLocalServer(t)
	port := freePort(t)

	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), fmt.Sprintf("PORT=%d", port))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sneat-local-server: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})

	baseURL := fmt.Sprintf("http://127.0.0.1:%d/v0/", port)
	waitHealthy(t, baseURL, &stderr)

	s := &sneat{
		t:         t,
		baseURL:   baseURL,
		contacts:  map[string]string{},
		cliPath:   locateSneatCLI(t),
		pluginDir: pluginDir(),
		cmd:       cmd,
	}
	s.bootstrap()
	return s
}

// waitHealthy polls /healthz until the server responds or fails fast if the
// process has already exited.
func waitHealthy(t *testing.T, baseURL string, stderr *bytes.Buffer) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	url := strings.TrimSuffix(baseURL, "/v0/") + "/healthz"
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 500 {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("sneat-local-server never became healthy at %s; stderr:\n%s", url, stderr.String())
}

// call performs an authenticated JSON request against the server as user u1
// and decodes the response body into a generic map.
func (s *sneat) call(method, path string, body any, wantStatus int) map[string]any {
	s.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body, jsonv1.DefaultOptionsV1())
		if err != nil {
			s.t.Fatalf("marshal request for %s %s: %v", method, path, err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, s.baseURL+strings.TrimPrefix(path, "/"), r)
	if err != nil {
		s.t.Fatalf("build request %s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	if wantStatus != 0 && resp.StatusCode != wantStatus {
		s.t.Fatalf("%s %s: HTTP %d (want %d): %s", method, path, resp.StatusCode, wantStatus, string(data))
	}
	var out map[string]any
	if len(data) > 0 {
		if err := json.Unmarshal(data, &out, jsonv1.DefaultOptionsV1()); err != nil {
			s.t.Fatalf("%s %s: decode body %q: %v", method, path, string(data), err)
		}
	}
	return out
}

// bootstrap creates user u1's family space and the three standing contacts.
func (s *sneat) bootstrap() {
	s.t.Helper()
	user := s.call(http.MethodPost, "users/init_user_record", map[string]any{
		"authProvider": "password", "email": "u1@local.test", "emailIsVerified": true,
		"ianaTimezone": "Europe/Dublin", "names": map[string]any{"firstName": "Alexander"},
	}, http.StatusOK)
	spaces, _ := user["spaces"].(map[string]any)
	for id, brief := range spaces {
		if m, ok := brief.(map[string]any); ok && m["type"] == "family" {
			s.spaceID = id
			break
		}
	}
	if s.spaceID == "" {
		s.t.Fatalf("no family space in init_user_record response: %v", user)
	}

	s.contacts["vasilisa"] = s.createContact("Vasilisa", "female", "")
	s.contacts["alice"] = s.createContact("Alice", "female", "")
	s.contacts["vanya"] = s.createContact("Ivan", "male", "Vanya")
}

// createContact creates a child contact and returns its id.
func (s *sneat) createContact(firstName, gender, nickName string) string {
	s.t.Helper()
	person := map[string]any{
		"type": "person", "status": "active", "gender": gender, "ageGroup": "child",
		"names": map[string]any{"firstName": firstName},
	}
	if nickName != "" {
		person["names"].(map[string]any)["nickName"] = nickName
	}
	resp := s.call(http.MethodPost, "contactus/create_contact", map[string]any{
		"spaceID": s.spaceID, "type": "person", "status": "active", "person": person,
	}, http.StatusCreated)
	id, _ := resp["id"].(string)
	if id == "" {
		s.t.Fatalf("create_contact(%s): no id in %v", firstName, resp)
	}
	return id
}

// Context reads the Action Protocol Space snapshot (contacts, lists,
// happenings, now/today/weekday) the same way the skill does.
func (s *sneat) Context() map[string]any {
	s.t.Helper()
	return s.call(http.MethodGet, "sneatai/context?spaceID="+s.spaceID, nil, http.StatusOK)
}

// Query runs a semantic query (e.g. "what to buy for X before Y") against
// /v0/sneatai/query. body should NOT set spaceID; Query sets it.
func (s *sneat) Query(body map[string]any) map[string]any {
	s.t.Helper()
	req := map[string]any{"spaceID": s.spaceID}
	for k, v := range body {
		req[k] = v
	}
	return s.call(http.MethodPost, "sneatai/query", req, http.StatusOK)
}

// ActionGet reads a persisted action's current state via GET
// /v0/sneatai/action_get.
func (s *sneat) ActionGet(actionID string) map[string]any {
	s.t.Helper()
	return s.call(http.MethodGet, "sneatai/action_get?spaceID="+s.spaceID+"&actionID="+actionID, nil, 0)
}

// happenings/lists convenience accessors over Context(), for assertions.

func (s *sneat) happenings() []map[string]any {
	ctx := s.Context()
	return asMapSlice(ctx["happenings"])
}

func (s *sneat) contactsFromContext() []map[string]any {
	ctx := s.Context()
	return asMapSlice(ctx["contacts"])
}

func asMapSlice(v any) []map[string]any {
	raw, _ := v.([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, e := range raw {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
