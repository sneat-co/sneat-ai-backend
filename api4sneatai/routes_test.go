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
	"github.com/sneat-co/sneat-ai-backend/actionspec"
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

func (r *fakeRunner) ChatProviders() []ports.ChatProvider {
	return []ports.ChatProvider{{ID: "fake", Title: "Fake Provider"}}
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

type mockListsPort struct{}

func (mockListsPort) ListLists(context.Context, string, string) ([]ports.ListBrief, error) {
	return nil, nil
}
func (mockListsPort) GetList(context.Context, string, string, string) (*ports.List, error) {
	return nil, nil
}
func (mockListsPort) AddItems(context.Context, string, string, string, []ports.ListItemInput) ([]ports.ListItem, error) {
	return nil, nil
}
func (mockListsPort) DeleteItems(context.Context, string, string, string, []string) ([]ports.ListItem, error) {
	return nil, nil
}

type mockCalendarPort struct{}

func (mockCalendarPort) ListHappenings(context.Context, string, string) ([]ports.Happening, error) {
	return nil, nil
}
func (mockCalendarPort) CreateHappening(context.Context, string, string, ports.HappeningInput) (string, error) {
	return "h1", nil
}
func (mockCalendarPort) UpdateSlot(context.Context, string, string, string, ports.Slot) error {
	return nil
}
func (mockCalendarPort) AdjustOccurrence(context.Context, string, string, string, string, string, bool, string) error {
	return nil
}

type mockContactsPort struct{}

func (mockContactsPort) ListContacts(context.Context, string, string) ([]ports.Contact, error) {
	return nil, nil
}
func (mockContactsPort) RelationsOf(context.Context, string, string, string) ([]ports.Relation, error) {
	return nil, nil
}
func (mockContactsPort) SetDateOfBirth(context.Context, string, string, string, string) error {
	return nil
}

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

	p := ports.Ports{
		Now:      func() time.Time { return now },
		Lists:    mockListsPort{},
		Calendar: mockCalendarPort{},
		Contacts: mockContactsPort{},
	}
	f := facade4sneatai.New(p, runner, "", "http://local/v0/")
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

func TestRoutes_ActionLifecycle(t *testing.T) {
	runner := &fakeRunner{reply: ports.ChatTurnResponse{Reply: "OK"}}
	srv := setupServer(t, runner)

	// Create action
	createReq := dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID),
		Semantic: actionspec.Semantic{
			Kind: actionspec.KindBuy,
			Operations: []actionspec.Operation{
				{Objects: []actionspec.Text{{Text: "milk"}}},
			},
		},
	}
	body, _ := json.Marshal(createReq)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+PathActionCreate, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var created dto4sneatai.ActionResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	actionID := created.ActionID

	// Get action without auth -> 401
	getNoAuthReq, _ := http.NewRequest(http.MethodGet, srv.URL+PathActionGet+"?spaceID=fam1&actionID="+actionID, nil)
	respNoAuth, err := http.DefaultClient.Do(getNoAuthReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", respNoAuth.StatusCode)
	}

	// Get action with auth -> 200
	getReq, _ := http.NewRequest(http.MethodGet, srv.URL+PathActionGet+"?spaceID=fam1&actionID="+actionID, nil)
	getReq.Header.Set("Authorization", "Bearer dev:u1")
	resp, err = http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// Patch action
	patchReq := dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{
			SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID),
			ActionID:     actionID,
		},
		Patch: actionspec.Semantic{
			Kind: actionspec.KindBuy,
			Operations: []actionspec.Operation{
				{Objects: []actionspec.Text{{Text: "bread"}}},
			},
		},
	}
	body, _ = json.Marshal(patchReq)
	req, _ = http.NewRequest(http.MethodPost, srv.URL+PathActionPatch, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// Validate action
	valReq := dto4sneatai.ValidateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID),
		ActionID:     actionID,
	}
	body, _ = json.Marshal(valReq)
	req, _ = http.NewRequest(http.MethodPost, srv.URL+PathActionValidate, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// Commit action
	commitReq := dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{
			SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID),
			ActionID:     actionID,
		},
	}
	body, _ = json.Marshal(commitReq)
	req, _ = http.NewRequest(http.MethodPost, srv.URL+PathActionCommit, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	_ = resp.StatusCode

	// Cancel action
	cancelReq := dto4sneatai.ActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID),
		ActionID:     actionID,
	}
	body, _ = json.Marshal(cancelReq)
	req, _ = http.NewRequest(http.MethodPost, srv.URL+PathActionCancel, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	_ = resp.StatusCode
}

func TestRoutes_Context_Query_Schema_ChatOptions(t *testing.T) {
	runner := &fakeRunner{reply: ports.ChatTurnResponse{Reply: "OK"}}
	srv := setupServer(t, runner)

	// Context with auth
	req, _ := http.NewRequest(http.MethodGet, srv.URL+PathContext+"?spaceID=fam1", nil)
	req.Header.Set("Authorization", "Bearer dev:u1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// Context without auth -> 401
	reqNoAuth, _ := http.NewRequest(http.MethodGet, srv.URL+PathContext+"?spaceID=fam1", nil)
	respNoAuth, err := http.DefaultClient.Do(reqNoAuth)
	if err != nil {
		t.Fatal(err)
	}
	_ = respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", respNoAuth.StatusCode)
	}

	// Query
	queryReq := dto4sneatai.QueryRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID),
	}
	body, _ := json.Marshal(queryReq)
	req, _ = http.NewRequest(http.MethodPost, srv.URL+PathQuery, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// Schema
	req, _ = http.NewRequest(http.MethodGet, srv.URL+PathSchema, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// ChatOptions with auth
	req, _ = http.NewRequest(http.MethodGet, srv.URL+PathChatOptions, nil)
	req.Header.Set("Authorization", "Bearer dev:u1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// ChatOptions without auth -> 401
	req, _ = http.NewRequest(http.MethodGet, srv.URL+PathChatOptions, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// Conversation without auth -> 401
	req, _ = http.NewRequest(http.MethodGet, srv.URL+PathConversation+"?spaceID=fam1&conversationID=c1", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
}
