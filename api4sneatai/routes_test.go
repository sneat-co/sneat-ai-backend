package api4sneatai

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dal-go/dalgo/adapters/dalgo2memory"
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/facade4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatauth"
)

const (
	testSpaceID = coretypes.SpaceID("fam1")
	testUserID  = "u1"
)

// fakeRunner is a scripted ports.ChatRunner that records the token it was
// handed, so tests can assert the raw Authorization header made it through.
type fakeRunner struct {
	gotToken string
	reply    ports.ChatTurnResponse
}

func (r *fakeRunner) RunTurn(_ context.Context, request ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	r.gotToken = request.Token
	return r.reply, nil
}

// devAuthToken accepts only "Bearer dev:<uid>", mirroring
// cmd/sneat-local-server's development identity boundary.
func devAuthToken(r *http.Request, authRequired bool) (*sneatauth.Token, error) {
	header := r.Header.Get("Authorization")
	if header == "" {
		if authRequired {
			return nil, errAuthRequired
		}
		return nil, nil
	}
	const bearer = "Bearer dev:"
	if len(header) <= len(bearer) || header[:len(bearer)] != bearer {
		return nil, errAuthRequired
	}
	return &sneatauth.Token{UID: header[len(bearer):], Issuer: "test"}, nil
}

var errAuthRequired = &authErr{"missing or bad Authorization header"}

type authErr struct{ msg string }

func (e *authErr) Error() string { return e.msg }

func setupServer(t *testing.T, runner ports.ChatRunner) *httptest.Server {
	t.Helper()
	db := dalgo2memory.New(dalgo2memory.FirestoreProfile())
	facade.SetDefaultSneatDBProvider(func(context.Context) (dal.DB, error) { return db, nil })
	apicore.GetAuthTokenFromHttpRequest = devAuthToken

	space := dbo4spaceus.NewSpaceEntry(testSpaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Test family"
	space.Data.Status = dbmodels.StatusActive
	now := time.Date(2026, 9, 7, 10, 0, 0, 0, time.UTC)
	space.Data.CreatedAt, space.Data.CreatedBy = now, testUserID
	space.Data.IncreaseVersion(now, testUserID)
	space.Data.UserIDs = []string{testUserID}
	if err := space.Data.Validate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}); err != nil {
		t.Fatal(err)
	}

	f := facade4sneatai.New(ports.Ports{Now: func() time.Time { return now }}, runner, "", "http://local/v0/")
	mux := http.NewServeMux()
	RegisterHttpRoutes(func(method, path string, handler http.HandlerFunc) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != method {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			handler(w, r)
		})
	}, f)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestChatSend_HappyPath_ReturnsReplyAndForwardsBearer(t *testing.T) {
	runner := &fakeRunner{reply: ports.ChatTurnResponse{Reply: "Added shoes.", ActionIDs: []string{"act_x"}}}
	srv := setupServer(t, runner)

	body, _ := json.Marshal(dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID), Text: "Buy shoes"})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+PathChatSend, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out dto4sneatai.ChatSendResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Reply != "Added shoes." {
		t.Fatalf("unexpected reply: %+v", out)
	}
	if runner.gotToken != "Bearer dev:u1" {
		t.Fatalf("expected the raw Authorization header forwarded to the runner, got %q", runner.gotToken)
	}
}

func TestChatSend_NoRunnerConfigured_Returns5xx(t *testing.T) {
	srv := setupServer(t, nil)
	body, _ := json.Marshal(dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID), Text: "Buy shoes"})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+PathChatSend, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 500 {
		t.Fatalf("expected a server error when no runner is configured, got %d", resp.StatusCode)
	}
}

func TestChatSend_NoAuth_Returns401(t *testing.T) {
	srv := setupServer(t, &fakeRunner{})
	body, _ := json.Marshal(dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID), Text: "hi"})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+PathChatSend, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
}

func TestConversation_ReturnsPersistedMessages(t *testing.T) {
	runner := &fakeRunner{reply: ports.ChatTurnResponse{Reply: "hi there"}}
	srv := setupServer(t, runner)

	body, _ := json.Marshal(dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID), Text: "hello"})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+PathChatSend, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sent dto4sneatai.ChatSendResponse
	_ = json.NewDecoder(resp.Body).Decode(&sent)
	_ = resp.Body.Close()

	getReq, _ := http.NewRequest(http.MethodGet, srv.URL+PathConversation+"?spaceID=fam1&conversationID="+sent.ConversationID, nil)
	getReq.Header.Set("Authorization", "Bearer dev:u1")
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = getResp.Body.Close() }()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", getResp.StatusCode)
	}
	var conv dto4sneatai.GetConversationResponse
	if err := json.NewDecoder(getResp.Body).Decode(&conv); err != nil {
		t.Fatal(err)
	}
	if len(conv.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d: %+v", len(conv.Messages), conv.Messages)
	}
}
