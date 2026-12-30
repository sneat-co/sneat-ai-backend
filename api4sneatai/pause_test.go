package api4sneatai

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

type pauseTestContactsPort struct{}

func (pauseTestContactsPort) ListContacts(context.Context, string, string) ([]ports.Contact, error) {
	return []ports.Contact{
		{ID: "me", Type: "person", First: "Alex", UserID: testUserID},
		{ID: "vasilisa", Type: "person", First: "Vasilisa"},
	}, nil
}
func (pauseTestContactsPort) RelationsOf(context.Context, string, string, string) ([]ports.Relation, error) {
	return nil, nil
}
func (pauseTestContactsPort) SetDateOfBirth(context.Context, string, string, string, string) error {
	return nil
}

func setupPausedMux(t *testing.T) http.Handler {
	t.Helper()
	db := sneatcoretesting.NewInMemoryTestDB()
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
		Now:                   func() time.Time { return now },
		Lists:                 mockListsPort{},
		Calendar:              mockCalendarPort{},
		Contacts:              pauseTestContactsPort{},
		OccurrenceEditsPaused: true,
	}
	f := facade4sneatai.New(p, nil, "", "http://local/v0/")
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
	return mux
}

func TestAC7_CommitReturns503WithRetryAfterWhenOccurrenceEditsPaused(t *testing.T) {
	handler := setupPausedMux(t)

	sem := actionspec.Semantic{
		Kind: actionspec.KindSchedule,
		Schedule: &actionspec.Schedule{
			Activity: &actionspec.Text{Text: "basketball"},
			Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}},
			Repeats:  actionspec.RepeatWeekly,
			Slots:    []actionspec.Slot{{Weekday: "sa", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
			Exceptions: []actionspec.Exception{
				{Weekday: "sa", Time: "12:00"},
			},
		},
	}
	commitReq := dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{
			SpaceRequest: dto4spaceus.NewSpaceRequest(testSpaceID),
			ActionID:     "act_api50301",
		},
		Semantic: &sem,
	}
	body, _ := json.Marshal(commitReq)

	// Unauthenticated commit still returns 401.
	unauthReq := httptest.NewRequest(http.MethodPost, PathActionCommit, bytes.NewReader(body))
	unauthReq.Header.Set("Content-Type", "application/json")
	unauthRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", unauthRec.Code)
	}

	// Authenticated commit with exception while paused returns 503 + Retry-After.
	req := httptest.NewRequest(http.MethodPost, PathActionCommit, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer dev:u1")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 Service Unavailable, got %d (body: %s)", rec.Code, rec.Body.String())
	}
	retryAfter := rec.Header().Get("Retry-After")
	if retryAfter == "" {
		t.Fatal("expected non-empty Retry-After header on 503 response")
	}
	var errBody struct {
		Error struct {
			From    string `json:"from"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&errBody); err != nil {
		t.Fatalf("expected JSON error body: %v", err)
	}
	if errBody.Error.Message == "" {
		t.Fatalf("expected non-empty error message in JSON body: %+v", errBody)
	}
}
