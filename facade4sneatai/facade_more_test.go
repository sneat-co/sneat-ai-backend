package facade4sneatai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dal4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/semlint"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
)

type catalogRunner struct {
	fakeRunner
	providers []ports.ChatProvider
}

func (c *catalogRunner) Name() string { return "test-catalog-runner" }
func (c *catalogRunner) ChatProviders() []ports.ChatProvider {
	return c.providers
}

func TestFacadeConstructorAndAuthToken(t *testing.T) {
	// New with p.Now == nil
	fNilNow := New(ports.Ports{}, nil, "http://app", "http://chat")
	if fNilNow.ports.Now == nil {
		t.Fatal("expected fNilNow.ports.Now to be initialized")
	}

	// Schema
	s := fNilNow.Schema(context.Background())
	if s.Version != actionspec.SchemaVersion {
		t.Fatalf("unexpected schema version: %s", s.Version)
	}

	// WithAuthToken and AuthTokenFromContext
	ctx, _, _ := setup(t)
	tokenCtx := WithAuthToken(ctx, "Bearer my-token-123")
	if tok := AuthTokenFromContext(tokenCtx); tok != "Bearer my-token-123" {
		t.Fatalf("expected Bearer my-token-123, got %s", tok)
	}
	// Fallback to ContextWithUser.Value
	if val := tokenCtx.Value("non-existent"); val != nil {
		t.Fatalf("expected nil for non-existent key, got %v", val)
	}
	if tok := AuthTokenFromContext(context.Background()); tok != "" {
		t.Fatalf("expected empty token for background context, got %s", tok)
	}

	// ChatOptions with catalog
	catRunner := &catalogRunner{
		providers: []ports.ChatProvider{
			{ID: "provider-1", Title: "Provider 1"},
		},
	}
	fCat := New(ports.Ports{Now: func() time.Time { return monday }}, catRunner, "", "")
	opts := fCat.ChatOptions(context.Background())
	if opts.DefaultProvider != "provider-1" || len(opts.Providers) != 1 {
		t.Fatalf("unexpected chat options: %+v", opts)
	}

	// ChatOptions without catalog runner
	fNoCat := New(ports.Ports{Now: func() time.Time { return monday }}, &fakeRunner{}, "", "")
	optsNoCat := fNoCat.ChatOptions(context.Background())
	if len(optsNoCat.Providers) != 0 {
		t.Fatalf("expected 0 providers, got %+v", optsNoCat)
	}
}

type errContactsPorts struct {
	fakePorts
}

func (e *errContactsPorts) ListContacts(context.Context, string, string) ([]ports.Contact, error) {
	return nil, errors.New("contacts error")
}

type errListsPorts struct {
	fakePorts
}

func (e *errListsPorts) ListLists(context.Context, string, string) ([]ports.ListBrief, error) {
	return nil, errors.New("lists error")
}

func (e *errListsPorts) GetList(context.Context, string, string, string) (*ports.List, error) {
	return nil, errors.New("get list error")
}

func (e *errListsPorts) AddItems(context.Context, string, string, string, []ports.ListItemInput) ([]ports.ListItem, error) {
	return nil, errors.New("add items error")
}

func (e *errListsPorts) DeleteItems(context.Context, string, string, string, []string) ([]ports.ListItem, error) {
	return nil, errors.New("delete items error")
}

type errCalendarPorts struct {
	fakePorts
}

func (e *errCalendarPorts) ListHappenings(context.Context, string, string) ([]ports.Happening, error) {
	return nil, errors.New("calendar error")
}

func (e *errCalendarPorts) CreateHappening(context.Context, string, string, ports.HappeningInput) (string, error) {
	return "", errors.New("create happening error")
}

func (e *errCalendarPorts) UpdateSlot(context.Context, string, string, string, ports.Slot) error {
	return errors.New("update slot error")
}

func (e *errCalendarPorts) AdjustOccurrence(context.Context, string, string, string, string, string, bool, string) error {
	return errors.New("adjust occurrence error")
}

func TestLoadContextErrors(t *testing.T) {
	ctx, _, _ := setup(t)
	validReq := dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}},
	}

	// ListContacts error
	errCP := &errContactsPorts{fakePorts: *newFakePorts()}
	fErrC := New(ports.Ports{Contacts: errCP, Now: func() time.Time { return monday }}, nil, "", "")
	_, err := fErrC.CreateAction(ctx, validReq)
	if err == nil || !strings.Contains(err.Error(), "contacts error") {
		t.Fatalf("expected contacts error, got %v", err)
	}

	// ListLists error
	errLP := &errListsPorts{fakePorts: *newFakePorts()}
	fErrL := New(ports.Ports{Lists: errLP, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fErrL.CreateAction(ctx, validReq)
	if err == nil || !strings.Contains(err.Error(), "lists error") {
		t.Fatalf("expected lists error, got %v", err)
	}

	// ListHappenings error
	errCalP := &errCalendarPorts{fakePorts: *newFakePorts()}
	fErrCal := New(ports.Ports{Calendar: errCalP, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fErrCal.CreateAction(ctx, validReq)
	if err == nil || !strings.Contains(err.Error(), "calendar error") {
		t.Fatalf("expected calendar error, got %v", err)
	}
}

func TestActionValidationAndTerminalStates(t *testing.T) {
	ctx, f, _ := setup(t)

	// Invalid requests (validation fails)
	if _, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{}); err == nil {
		t.Fatal("expected validation error for empty CreateActionRequest")
	}
	if _, err := f.PatchAction(ctx, dto4sneatai.PatchActionRequest{}); err == nil {
		t.Fatal("expected validation error for empty PatchActionRequest")
	}
	if _, err := f.GetAction(ctx, dto4sneatai.ActionRequest{}); err == nil {
		t.Fatal("expected validation error for empty ActionRequest")
	}
	if _, err := f.ValidateAction(ctx, dto4sneatai.ValidateActionRequest{}); err == nil {
		t.Fatal("expected validation error for empty ValidateActionRequest")
	}
	if _, err := f.CancelAction(ctx, dto4sneatai.ActionRequest{}); err == nil {
		t.Fatal("expected validation error for empty CancelAction")
	}
	if _, err := f.CommitAction(ctx, dto4sneatai.CommitActionRequest{}); err == nil {
		t.Fatal("expected validation error for empty CommitAction")
	}
	if _, err := f.Context(ctx, dto4spaceus.SpaceRequest{}); err == nil {
		t.Fatal("expected validation error for empty Context request")
	}
	if _, err := f.Query(ctx, dto4sneatai.QueryRequest{}); err == nil {
		t.Fatal("expected validation error for empty Query request")
	}
	if _, err := f.GetConversation(ctx, dto4sneatai.GetConversationRequest{}); err == nil {
		t.Fatal("expected validation error for empty GetConversation request")
	}

	// Create valid action
	created, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Utterance:    "Buy milk",
		Language:     "en",
		Semantic: actionspec.Semantic{
			Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ValidateAction with Semantic == nil (delegates to PatchAction)
	vAction, err := f.ValidateAction(ctx, dto4sneatai.ValidateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		ActionID:     created.ActionID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if vAction.ActionID != created.ActionID {
		t.Fatalf("unexpected action ID: %s", vAction.ActionID)
	}

	// GetAction
	got, err := f.GetAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID})
	if err != nil {
		t.Fatal(err)
	}
	if got.ActionID != created.ActionID {
		t.Fatalf("unexpected action ID: %s", got.ActionID)
	}

	// PatchAction with Utterance and Language
	patched, err := f.PatchAction(ctx, dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		Utterance:     "actually almond milk",
		Language:      "en",
		Patch: actionspec.Semantic{
			Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "almond milk"}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if patched.Status != dbo4sneatai.StatusValidated {
		t.Fatalf("unexpected status: %s", patched.Status)
	}

	// CancelAction
	cancelled, err := f.CancelAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID})
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != dbo4sneatai.StatusCancelled {
		t.Fatalf("expected cancelled status, got %s", cancelled.Status)
	}

	// Patching cancelled action fails
	_, err = f.PatchAction(ctx, dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		Patch:         actionspec.Semantic{},
	})
	if err == nil {
		t.Fatal("expected error patching cancelled action")
	}

	// Committing cancelled action fails
	_, err = f.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
	})
	if err == nil {
		t.Fatal("expected error committing cancelled action")
	}
}

func TestCommitActionEdges(t *testing.T) {
	ctx, f, p := setup(t)

	// Create action that requires input (!v.CanCommit) -> commit fails with ErrNotCommittable
	createdNeedsInput, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic: actionspec.Semantic{
			Kind: actionspec.KindSchedule,
			Schedule: &actionspec.Schedule{
				// Missing activity -> needs input
				Slots: []actionspec.Slot{{Weekday: "mo", Time: "10:00"}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: createdNeedsInput.ActionID},
	})
	if err == nil || !strings.Contains(err.Error(), "action cannot be committed: validation requires input") {
		t.Fatalf("expected ErrNotCommittable error, got %v", err)
	}

	// Test StatusCommitting lock
	createdLock, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic: actionspec.Semantic{
			Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Manually set Status to StatusCommitting with fresh attempt timestamp
	now := monday
	_ = dal4sneatai.RunSpaceWorker(ctx, dto4spaceus.NewSpaceRequest(spaceID), func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry, _ := dal4sneatai.GetAction(ctx, tx, spaceID, createdLock.ActionID)
		entry.Data.Status = dbo4sneatai.StatusCommitting
		entry.Data.CommitAttemptAt = &now
		return tx.Set(ctx, entry.Record)
	})

	// Patching while committing fails
	_, err = f.PatchAction(ctx, dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: createdLock.ActionID},
		Patch:         actionspec.Semantic{},
	})
	if err == nil || !strings.Contains(err.Error(), ErrCommitInProgress.Error()) {
		t.Fatalf("expected ErrCommitInProgress, got %v", err)
	}
	// Cancelling while committing fails
	_, err = f.CancelAction(ctx, dto4sneatai.ActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: createdLock.ActionID,
	})
	if err == nil || !strings.Contains(err.Error(), ErrCommitInProgress.Error()) {
		t.Fatalf("expected ErrCommitInProgress, got %v", err)
	}
	// Committing while committing fails
	_, err = f.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: createdLock.ActionID},
	})
	if err == nil || !strings.Contains(err.Error(), ErrCommitInProgress.Error()) {
		t.Fatalf("expected ErrCommitInProgress, got %v", err)
	}

	// Test client-held draft commit with upsertClientDraft
	clientDraftReq := dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_client_1"},
		Utterance:     "buy water",
		Semantic: &actionspec.Semantic{
			Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "water"}}}},
		},
	}
	commResp, err := f.CommitAction(ctx, clientDraftReq)
	if err != nil {
		t.Fatal(err)
	}
	if commResp.ActionID != "act_client_1" {
		t.Fatalf("unexpected action ID: %s", commResp.ActionID)
	}

	// Repeat client draft commit (idempotent path)
	commResp2, err := f.CommitAction(ctx, clientDraftReq)
	if err != nil {
		t.Fatal(err)
	}
	if !commResp2.Idempotent {
		t.Fatal("expected idempotent repeat commit")
	}

	// Test KindClear when list is empty
	p.lists["empty_list"] = &ports.List{ListBrief: ports.ListBrief{ID: "empty_list", Type: "buy", Title: "Empty List"}}
	clearReq := dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_clear_1"},
		Semantic: &actionspec.Semantic{
			Kind:       actionspec.KindClear,
			Operations: []actionspec.Operation{{ListID: "empty_list"}},
		},
	}
	clearResp, err := f.CommitAction(ctx, clearReq)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(clearResp.Reply, "was already empty") {
		t.Fatalf("unexpected clear reply: %s", clearResp.Reply)
	}
}

func TestCommitKindErrorsAndAmends(t *testing.T) {
	ctx, _, _ := setup(t)

	// KindBuy when Lists port is nil
	fNoLists := New(ports.Ports{Now: func() time.Time { return monday }}, nil, "", "")
	res, err := fNoLists.performCommit(ctx, &spaceCtx{info: dto4sneatai.SpaceInfo{ID: string(spaceID)}}, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "bread"}}}}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "lists port is not configured") {
		t.Fatalf("expected lists port error, got %v, res: %+v", err, res)
	}

	// KindClear when Lists port is nil
	res, err = fNoLists.performCommit(ctx, &spaceCtx{info: dto4sneatai.SpaceInfo{ID: string(spaceID)}}, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: actionspec.KindClear, Operations: []actionspec.Operation{{ListID: "buy!groceries"}}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "lists port is not configured") {
		t.Fatalf("expected lists port error, got %v, res: %+v", err, res)
	}

	// KindSchedule when Calendar port is nil
	res, err = fNoLists.performCommit(ctx, &spaceCtx{info: dto4sneatai.SpaceInfo{ID: string(spaceID)}}, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "Run"}}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "calendar port is not configured") {
		t.Fatalf("expected calendar port error, got %v, res: %+v", err, res)
	}

	// KindBirthday when Calendar port is nil
	res, err = fNoLists.performCommit(ctx, &spaceCtx{info: dto4sneatai.SpaceInfo{ID: string(spaceID)}}, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: actionspec.KindBirthday, Birthday: &actionspec.Birthday{Contact: &actionspec.ContactRef{ContactID: "c1", Title: "Bob"}, Date: &actionspec.DateRef{Resolved: "2026-09-11"}}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "calendar/contacts ports are not configured") {
		t.Fatalf("expected calendar/contacts error, got %v, res: %+v", err, res)
	}

	// Unsupported kind
	res, err = fNoLists.performCommit(ctx, &spaceCtx{info: dto4sneatai.SpaceInfo{ID: string(spaceID)}}, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: "unsupported"},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "unsupported kind") {
		t.Fatalf("expected unsupported kind error, got %v, res: %+v", err, res)
	}

	// KindSchedule with exceptions
	ctx2, f2, p2 := setup(t)
	schedSem := actionspec.Semantic{
		Kind: actionspec.KindSchedule,
		Schedule: &actionspec.Schedule{
			Activity: &actionspec.Text{Text: "Swimming"},
			Provider: &actionspec.Text{Text: "Coach"},
			Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
			Slots:    []actionspec.Slot{{Weekday: "mo", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
			Exceptions: []actionspec.Exception{
				{Weekday: "mo", Date: "2026-09-14", Cancel: true},
				{Weekday: "mo", Date: "2026-09-21", Time: "11:00"},
			},
		},
	}
	createdSched, err := f2.CreateAction(ctx2, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     schedSem,
	})
	if err != nil {
		t.Fatal(err)
	}
	commSched, err := f2.CommitAction(ctx2, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: createdSched.ActionID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if commSched.Result.HappeningID == "" || len(p2.adjusted) != 2 {
		t.Fatalf("expected 2 adjustments: %+v", p2.adjusted)
	}

	// Amend existing schedule with matching slot (same == true) and new adjustment
	amendSem := schedSem
	amendSem.Schedule.Exceptions = append(amendSem.Schedule.Exceptions, actionspec.Exception{
		Weekday: "mo", Date: "2026-09-28", Cancel: true,
	})
	patchedSched, err := f2.PatchAction(ctx2, dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: createdSched.ActionID},
		Patch:         amendSem,
	})
	if err != nil {
		t.Fatal(err)
	}
	amendedComm, err := f2.CommitAction(ctx2, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: patchedSched.ActionID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if amendedComm.Result.HappeningID != commSched.Result.HappeningID {
		t.Fatalf("expected same happening ID: %s vs %s", amendedComm.Result.HappeningID, commSched.Result.HappeningID)
	}

	// Amend existing birthday
	bdaySem := actionspec.Semantic{
		Kind: actionspec.KindBirthday,
		Birthday: &actionspec.Birthday{
			Contact: &actionspec.ContactRef{Mention: "Vanya"},
			Date:    &actionspec.DateRef{Date: "2015-09-11"},
		},
	}
	bdayAct, err := f2.CreateAction(ctx2, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     bdaySem,
	})
	if err != nil {
		t.Fatal(err)
	}
	bdayComm, err := f2.CommitAction(ctx2, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: bdayAct.ActionID},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Amend birthday date
	bdayAmendSem := bdaySem
	bdayAmendSem.Birthday.Date.Date = "2015-09-12"
	bdayPatched, err := f2.PatchAction(ctx2, dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: bdayAct.ActionID},
		Patch:         bdayAmendSem,
	})
	if err != nil {
		t.Fatal(err)
	}
	bdayAmendComm, err := f2.CommitAction(ctx2, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: bdayPatched.ActionID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if bdayAmendComm.Result.HappeningID != bdayComm.Result.HappeningID {
		t.Fatalf("expected same birthday happening ID: %s vs %s", bdayAmendComm.Result.HappeningID, bdayComm.Result.HappeningID)
	}
}

func TestQueryAndContextEdges(t *testing.T) {
	ctx, f, p := setup(t)

	// Context with Russian locale
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	spaceRu := dbo4spaceus.NewSpaceEntry("fam_ru")
	spaceRu.Data.Type = coretypes.SpaceTypeFamily
	spaceRu.Data.Title = "Russian family"
	spaceRu.Data.Status = dbmodels.StatusActive
	spaceRu.Data.CreatedAt, spaceRu.Data.CreatedBy = monday, userID
	spaceRu.Data.IncreaseVersion(monday, userID)
	spaceRu.Data.PreferredLocale = "ru-RU"
	spaceRu.Data.UserIDs = []string{userID}
	if err := spaceRu.Data.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := db.RunReadwriteTransaction(ctx, func(c context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(c, spaceRu.Record)
	}); err != nil {
		t.Fatal(err)
	}
	ctxRu, err := f.Context(ctx, dto4spaceus.NewSpaceRequest("fam_ru"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ctxRu.Languages) != 2 || ctxRu.Languages[0] != "ru" {
		t.Fatalf("expected ru languages: %+v", ctxRu.Languages)
	}

	// Query with blocking question
	qResp, err := f.Query(ctx, dto4sneatai.QueryRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Contacts:     []actionspec.ContactRef{{Mention: "UnknownPerson"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(qResp.Questions) == 0 {
		t.Fatal("expected blocking question for unknown contact")
	}

	// Query matching items by contact name in title and items that are done
	p.lists["buy!groceries"] = &ports.List{
		ListBrief: ports.ListBrief{ID: "buy!groceries", Type: "buy", Title: "Groceries"},
		Items: []ports.ListItem{
			{ID: "it1", Title: "shoes for Vasilisa", Done: false},
			{ID: "it2", Title: "done item", Done: true},
		},
	}
	p.happenings = []ports.Happening{
		{
			ID:         "h1",
			Title:      "Swimming for Alice",
			ContactIDs: []string{"alice"},
			Slots: []ports.Slot{
				{Date: "2026-09-01"}, // Past date, skipped
				{Date: "2026-09-20"}, // Future date
			},
		},
		{
			ID:         "h2",
			Title:      "Unrelated",
			ContactIDs: []string{"other"},
			Slots:      []ports.Slot{{Date: "2026-09-25"}},
		},
	}

	qAlice, err := f.Query(ctx, dto4sneatai.QueryRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Contacts:     []actionspec.ContactRef{{Mention: "Alice"}},
		Before:       &actionspec.DateRef{Date: "2026-09-30"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(qAlice.Happenings) != 1 || qAlice.Happenings[0].Happening.ID != "h1" {
		t.Fatalf("expected h1 matching alice: %+v", qAlice.Happenings)
	}

	// Helper tests
	if got := capitalize(""); got != "" {
		t.Fatalf("expected empty, got %s", got)
	}
	if got := firstNonEmpty("", "", "val"); got != "val" {
		t.Fatalf("expected val, got %s", got)
	}
	if got := firstNonEmpty("", ""); got != "" {
		t.Fatalf("expected empty, got %s", got)
	}
	if got := firstQuestion(semlint.Validation{Status: semlint.StatusValidated}); got != "validated" {
		t.Fatalf("expected validated, got %s", got)
	}
	if got := firstQuestion(semlint.Validation{Issues: []semlint.Issue{{Severity: semlint.SeverityError, Message: "err"}}}); got != "err" {
		t.Fatalf("expected err, got %s", got)
	}
	if got := statusFromValidation(semlint.Validation{Status: "other"}); got != dbo4sneatai.StatusDraft {
		t.Fatalf("expected StatusDraft, got %s", got)
	}
	list := []string{"a"}
	appendUnique(&list, "a")
	if len(list) != 1 {
		t.Fatal("expected duplicate not added")
	}

	// itemTitle helpers
	titleCyr := itemTitle("ru", actionspec.Text{Text: "ботинки", Language: "ru"}, []actionspec.ContactRef{{Mention: "Алисы"}})
	if !strings.Contains(titleCyr, "Алисы") {
		t.Fatalf("expected Cyrillic mention preserved: %s", titleCyr)
	}
	titleNoNames := itemTitle("en", actionspec.Text{Text: "shoes"}, []actionspec.ContactRef{{}})
	if titleNoNames != "shoes" {
		t.Fatalf("expected plain shoes, got %s", titleNoNames)
	}
	titleMentionOnly := itemTitle("en", actionspec.Text{Text: "shoes"}, []actionspec.ContactRef{{Mention: "Bob"}})
	if !strings.Contains(titleMentionOnly, "Bob") {
		t.Fatalf("expected Bob in title: %s", titleMentionOnly)
	}
}

func TestNotFoundErrors(t *testing.T) {
	ctx, f, _ := setup(t)
	nonexistentSpace := dto4spaceus.NewSpaceRequest("sp_nonexistent")

	// Actions on non-existent actionID
	notFoundReq := dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_notfound"}
	if _, err := f.GetAction(ctx, notFoundReq); err == nil {
		t.Fatal("expected error for not found GetAction")
	}
	if _, err := f.PatchAction(ctx, dto4sneatai.PatchActionRequest{ActionRequest: notFoundReq}); err == nil {
		t.Fatal("expected error for not found PatchAction")
	}
	if _, err := f.CancelAction(ctx, notFoundReq); err == nil {
		t.Fatal("expected error for not found CancelAction")
	}
	if _, err := f.CommitAction(ctx, dto4sneatai.CommitActionRequest{ActionRequest: notFoundReq}); err == nil {
		t.Fatal("expected error for not found CommitAction")
	}
	if _, err := f.GetConversation(ctx, dto4sneatai.GetConversationRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ConversationID: "conv_notfound"}); err == nil {
		t.Fatal("expected error for not found GetConversation")
	}

	// Actions on non-existent space (triggers loadSpace error)
	validSem := actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}}
	if _, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{SpaceRequest: nonexistentSpace, Semantic: validSem}); err == nil {
		t.Fatal("expected loadSpace error on CreateAction")
	}
	if _, err := f.PatchAction(ctx, dto4sneatai.PatchActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: nonexistentSpace, ActionID: "act_12345678"}}); err == nil {
		t.Fatal("expected loadSpace error on PatchAction")
	}
	if _, err := f.ValidateAction(ctx, dto4sneatai.ValidateActionRequest{SpaceRequest: nonexistentSpace, Semantic: &validSem}); err == nil {
		t.Fatal("expected loadSpace error on ValidateAction")
	}
	if _, err := f.CommitAction(ctx, dto4sneatai.CommitActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: nonexistentSpace, ActionID: "act_12345678"}}); err == nil {
		t.Fatal("expected loadSpace error on CommitAction")
	}
	if _, err := f.Query(ctx, dto4sneatai.QueryRequest{SpaceRequest: nonexistentSpace}); err == nil {
		t.Fatal("expected loadSpace error on Query")
	}
}

func TestTimezoneAndCacheAndCandidateHash(t *testing.T) {
	ctx, f, p := setup(t)

	// Update space to have Timezone
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.RunReadwriteTransaction(ctx, func(c context.Context, tx dal.ReadwriteTransaction) error {
		space := dbo4spaceus.NewSpaceEntry(spaceID)
		if err := tx.Get(c, space.Record); err != nil {
			return err
		}
		space.Data.Timezone = &dbmodels.Timezone{Iana: "Europe/London"}
		return tx.Set(c, space.Record)
	})

	// Create action with multiple operations/items to hit cache[listID] in lintContext
	created, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic: actionspec.Semantic{
			Operations: []actionspec.Operation{
				{ListID: "buy!groceries", Objects: []actionspec.Text{{Text: "milk"}, {Text: "milk"}}},
				{ListID: "buy!groceries", Objects: []actionspec.Text{{Text: "bread"}}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Clear CandidateHash in DB before committing to hit claimedHash == "" branch
	_ = dal4sneatai.RunSpaceWorker(ctx, dto4spaceus.NewSpaceRequest(spaceID), func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry, _ := dal4sneatai.GetAction(ctx, tx, spaceID, created.ActionID)
		entry.Data.CandidateHash = ""
		return tx.Set(ctx, entry.Record)
	})

	comm, err := f.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if comm.Status != dbo4sneatai.StatusCommitted {
		t.Fatalf("unexpected status: %s", comm.Status)
	}

	// Test upsertClientDraft on cancelled action
	cancelled, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "apples"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.CancelAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: cancelled.ActionID})
	if err != nil {
		t.Fatal(err)
	}
	// Try committing client draft with same action ID
	_, err = f.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: cancelled.ActionID},
		Semantic:      &actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "apples"}}}}},
	})
	if err == nil {
		t.Fatal("expected error committing client draft onto cancelled action")
	}

	_ = p
}

type failPorts struct {
	fakePorts
	failAddItems         bool
	failGetList          bool
	failDeleteItems      bool
	failCreateHappening  bool
	failAdjustOccurrence bool
	failSetDateOfBirth   bool
	failUpdateSlot       bool
}

func (fp *failPorts) AddItems(ctx context.Context, u, s, l string, items []ports.ListItemInput) ([]ports.ListItem, error) {
	if fp.failAddItems {
		return nil, errors.New("failed to add items")
	}
	return fp.fakePorts.AddItems(ctx, u, s, l, items)
}

func (fp *failPorts) GetList(ctx context.Context, u, s, l string) (*ports.List, error) {
	if fp.failGetList {
		return nil, errors.New("failed to get list")
	}
	return fp.fakePorts.GetList(ctx, u, s, l)
}

func (fp *failPorts) DeleteItems(ctx context.Context, u, s, l string, ids []string) ([]ports.ListItem, error) {
	if fp.failDeleteItems {
		return nil, errors.New("failed to delete items")
	}
	return fp.fakePorts.DeleteItems(ctx, u, s, l, ids)
}

func (fp *failPorts) CreateHappening(ctx context.Context, u, s string, in ports.HappeningInput) (string, error) {
	if fp.failCreateHappening {
		return "", errors.New("failed to create happening")
	}
	return fp.fakePorts.CreateHappening(ctx, u, s, in)
}

func (fp *failPorts) AdjustOccurrence(ctx context.Context, u, s, h, sl, d string, c bool, start string) error {
	if fp.failAdjustOccurrence {
		return errors.New("failed to adjust occurrence")
	}
	return fp.fakePorts.AdjustOccurrence(ctx, u, s, h, sl, d, c, start)
}

func (fp *failPorts) SetDateOfBirth(ctx context.Context, u, s, c, dob string) error {
	if fp.failSetDateOfBirth {
		return errors.New("failed to set dob")
	}
	return fp.fakePorts.SetDateOfBirth(ctx, u, s, c, dob)
}

func (fp *failPorts) UpdateSlot(ctx context.Context, u, s, h string, slot ports.Slot) error {
	if fp.failUpdateSlot {
		return errors.New("failed to update slot")
	}
	return fp.fakePorts.UpdateSlot(ctx, u, s, h, slot)
}

func TestPerformCommitDetailedErrors(t *testing.T) {
	ctx, _, _ := setup(t)
	sc := &spaceCtx{space: dbo4spaceus.NewSpaceEntry(spaceID), info: dto4sneatai.SpaceInfo{ID: string(spaceID)}}

	// Fail AddItems
	fp := &failPorts{fakePorts: *newFakePorts(), failAddItems: true}
	fFail := New(ports.Ports{Lists: fp, Now: func() time.Time { return monday }}, nil, "", "")
	_, err := fFail.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "failed to add items") {
		t.Fatalf("expected add items error, got %v", err)
	}

	// Fail GetList on clear
	fpGetList := &failPorts{fakePorts: *newFakePorts(), failGetList: true}
	fGetList := New(ports.Ports{Lists: fpGetList, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fGetList.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: actionspec.KindClear, Operations: []actionspec.Operation{{ListID: "buy!groceries"}}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "failed to get list") {
		t.Fatalf("expected get list error, got %v", err)
	}

	// Fail DeleteItems on clear
	fpDel := &failPorts{fakePorts: *newFakePorts(), failDeleteItems: true}
	fpDel.lists["buy!groceries"] = &ports.List{Items: []ports.ListItem{{ID: "it1"}}}
	fDel := New(ports.Ports{Lists: fpDel, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fDel.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: actionspec.KindClear, Operations: []actionspec.Operation{{ListID: "buy!groceries"}}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "failed to delete items") {
		t.Fatalf("expected delete items error, got %v", err)
	}

	// Fail CreateHappening on Schedule
	fpCreateHap := &failPorts{fakePorts: *newFakePorts(), failCreateHappening: true}
	fCreateHap := New(ports.Ports{Calendar: fpCreateHap, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fCreateHap.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic:  actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "Run"}}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "failed to create happening") {
		t.Fatalf("expected create happening error, got %v", err)
	}

	// Fail AdjustOccurrence on Schedule
	fpAdj := &failPorts{fakePorts: *newFakePorts(), failAdjustOccurrence: true}
	fAdj := New(ports.Ports{Calendar: fpAdj, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fAdj.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic: actionspec.Semantic{
			Kind: actionspec.KindSchedule,
			Schedule: &actionspec.Schedule{
				Activity:   &actionspec.Text{Text: "Run"},
				Exceptions: []actionspec.Exception{{Date: "2026-09-14", ResolvedDate: "2026-09-14"}},
			},
		},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "failed to adjust occurrence") {
		t.Fatalf("expected adjust error, got %v", err)
	}

	// Fail SetDateOfBirth on Birthday
	fpDob := &failPorts{fakePorts: *newFakePorts(), failSetDateOfBirth: true}
	fDob := New(ports.Ports{Calendar: fpDob, Contacts: fpDob, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fDob.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic: actionspec.Semantic{
			Kind: actionspec.KindBirthday,
			Birthday: &actionspec.Birthday{
				Contact: &actionspec.ContactRef{ContactID: "c1", Title: "Bob"},
				Date:    &actionspec.DateRef{Resolved: "2026-09-11"},
				Year:    1990,
			},
		},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "failed to set dob") {
		t.Fatalf("expected set dob error, got %v", err)
	}

	// Fail UpdateSlot when amending birthday
	fpBdayUpdate := &failPorts{fakePorts: *newFakePorts(), failUpdateSlot: true}
	fBdayUpdate := New(ports.Ports{Calendar: fpBdayUpdate, Contacts: fpBdayUpdate, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fBdayUpdate.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic: actionspec.Semantic{
			Kind: actionspec.KindBirthday,
			Birthday: &actionspec.Birthday{
				Contact: &actionspec.ContactRef{ContactID: "c1", Title: "Bob"},
				Date:    &actionspec.DateRef{Resolved: "2026-09-11"},
			},
		},
	}, &dbo4sneatai.CommitResult{HappeningID: "hap_existing"})
	if err == nil || !strings.Contains(err.Error(), "failed to update slot") {
		t.Fatalf("expected update slot error, got %v", err)
	}

	// Fail CreateHappening on Birthday
	fpBdayCreate := &failPorts{fakePorts: *newFakePorts(), failCreateHappening: true}
	fBdayCreate := New(ports.Ports{Calendar: fpBdayCreate, Contacts: fpBdayCreate, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fBdayCreate.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic: actionspec.Semantic{
			Kind: actionspec.KindBirthday,
			Birthday: &actionspec.Birthday{
				Contact: &actionspec.ContactRef{ContactID: "c1", Title: "Bob"},
				Date:    &actionspec.DateRef{Resolved: "2026-09-11"},
			},
		},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "failed to create happening") {
		t.Fatalf("expected create happening error, got %v", err)
	}

	// Test amendSchedule with single type existing happening, failed UpdateSlot, failed AdjustOccurrence, applied[key]
	prevCommit := &dbo4sneatai.CommitResult{
		HappeningID: "h_single",
		Entities: []dbo4sneatai.EntityRef{
			{Op: "adjusted", ID: "2026-09-14/mo/cancel=true/time="},
		},
	}
	scSingle := &spaceCtx{
		space: dbo4spaceus.NewSpaceEntry(spaceID),
		info:  dto4sneatai.SpaceInfo{ID: string(spaceID)},
		happenings: []ports.Happening{
			{ID: "h_single", Type: "single", Slots: []ports.Slot{{ID: "old"}}},
		},
	}
	// Fail UpdateSlot in amendSchedule
	fpAmendUpdate := &failPorts{fakePorts: *newFakePorts(), failUpdateSlot: true}
	fAmendUpdate := New(ports.Ports{Calendar: fpAmendUpdate, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fAmendUpdate.amendSchedule(ctx, scSingle, "en", actionspec.Semantic{
		Schedule: &actionspec.Schedule{Slots: []actionspec.Slot{{Weekday: "mo", Time: "10:00"}}},
	}, prevCommit, dbo4sneatai.CommitResult{})
	if err == nil || !strings.Contains(err.Error(), "failed to update slot") {
		t.Fatalf("expected update slot error in amendSchedule, got %v", err)
	}

	// Fail AdjustOccurrence in amendSchedule, and test applied[key] skip
	fpAmendAdj := &failPorts{fakePorts: *newFakePorts(), failAdjustOccurrence: true}
	fpAmendAdj.happenings = []ports.Happening{
		{ID: "h_single", Type: "single", Slots: []ports.Slot{{ID: SingleSlotID, Start: "10:00", Repeats: actionspec.RepeatOnce}}},
	}
	fAmendAdj := New(ports.Ports{Calendar: fpAmendAdj, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fAmendAdj.amendSchedule(ctx, scSingle, "en", actionspec.Semantic{
		Schedule: &actionspec.Schedule{
			Slots: []actionspec.Slot{{Weekday: "mo", Time: "10:00"}},
			Exceptions: []actionspec.Exception{
				{Weekday: "mo", ResolvedDate: "2026-09-14", Cancel: true}, // should be skipped by applied[key]
				{Weekday: "mo", ResolvedDate: "2026-09-21", Cancel: false, Time: "11:00"}, // should hit failAdjustOccurrence
			},
		},
	}, prevCommit, dbo4sneatai.CommitResult{})
	if err == nil || !strings.Contains(err.Error(), "failed to adjust occurrence") {
		t.Fatalf("expected adjust error in amendSchedule, got %v", err)
	}
}

func TestQueryMoreBranches(t *testing.T) {
	ctx, f, p := setup(t)

	// Test Query with request.ListID specified and empty lists
	p.lists = map[string]*ports.List{} // no lists at all
	qEmptyLists, err := f.Query(ctx, dto4sneatai.QueryRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		ListID:       "buy!custom",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(qEmptyLists.Items) != 0 {
		t.Fatalf("expected 0 items: %+v", qEmptyLists.Items)
	}

	// Query with happening whose slot has weekdays and next > response.Before
	p.happenings = []ports.Happening{
		{
			ID:         "h_wk",
			Title:      "Friday Activity",
			ContactIDs: []string{"alice"},
			Slots: []ports.Slot{
				{Weekdays: []string{"fr"}}, // Next occurrence is Friday 2026-09-11
			},
		},
	}
	qBefore := f.ports.Now().Format("2006-01-02") // Today 2026-09-07, Friday is 2026-09-11 so it will be > response.Before
	qWk, err := f.Query(ctx, dto4sneatai.QueryRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Contacts:     []actionspec.ContactRef{{Mention: "Alice"}},
		Before:       &actionspec.DateRef{Date: qBefore},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(qWk.Happenings) != 0 {
		t.Fatalf("expected 0 happenings because next > Before: %+v", qWk.Happenings)
	}

	// PortSlot helper branches
	psDefault := portSlot(actionspec.Slot{Time: "10:00"}, "UTC")
	if psDefault.Repeats != actionspec.RepeatOnce || psDefault.Start != "10:00" {
		t.Fatalf("unexpected portSlot defaults: %+v", psDefault)
	}
}

type errorTxConfig struct {
	failInsert        bool
	failSet           bool
	failSetAfter      int
	setCount          int
	failGet           bool
	failGetAfter      int
	getCount          int
	failGetMulti      bool
	failGetMultiAfter int
	getMultiCount     int
	failExists        bool
	failQuery         bool
}

type errorTx struct {
	dal.ReadwriteTransaction
	cfg *errorTxConfig
}

func (tx errorTx) Insert(ctx context.Context, record dalrecord.Record, opts ...dal.InsertOption) error {
	if tx.cfg != nil && tx.cfg.failInsert {
		return errors.New("simulated insert error")
	}
	return tx.ReadwriteTransaction.Insert(ctx, record, opts...)
}

func (tx errorTx) Set(ctx context.Context, record dalrecord.Record) error {
	if tx.cfg != nil {
		tx.cfg.setCount++
		if tx.cfg.failSet && (tx.cfg.failSetAfter == 0 || tx.cfg.setCount >= tx.cfg.failSetAfter) {
			return errors.New("simulated set error")
		}
	}
	return tx.ReadwriteTransaction.Set(ctx, record)
}

func (tx errorTx) Get(ctx context.Context, record dalrecord.Record) error {
	if tx.cfg != nil {
		tx.cfg.getCount++
		if tx.cfg.failGet && (tx.cfg.failGetAfter == 0 || tx.cfg.getCount >= tx.cfg.failGetAfter) {
			return errors.New("simulated get error")
		}
	}
	return tx.ReadwriteTransaction.Get(ctx, record)
}

func (tx errorTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if tx.cfg != nil {
		tx.cfg.getMultiCount++
		if tx.cfg.failGetMulti && (tx.cfg.failGetMultiAfter == 0 || tx.cfg.getMultiCount >= tx.cfg.failGetMultiAfter) {
			return errors.New("simulated getMulti error")
		}
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, records)
}

func (tx errorTx) Exists(ctx context.Context, key *dalrecord.Key) (bool, error) {
	if tx.cfg != nil && tx.cfg.failExists {
		return false, errors.New("simulated exists error")
	}
	return tx.ReadwriteTransaction.Exists(ctx, key)
}

func (tx errorTx) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	if tx.cfg != nil && tx.cfg.failQuery {
		return nil, errors.New("simulated query error")
	}
	return tx.ReadwriteTransaction.ExecuteQueryToRecordsReader(ctx, query)
}

type errorDB struct {
	dal.DB
	cfg *errorTxConfig
}

func (db errorDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(c context.Context, tx dal.ReadwriteTransaction) error {
		return f(c, errorTx{ReadwriteTransaction: tx, cfg: db.cfg})
	}, options...)
}

func TestLintContextRelationsOf(t *testing.T) {
	ctx, f, _ := setup(t)
	sc, err := f.loadContext(ctx, spaceID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	sc.relations["me"] = []ports.Relation{{ContactID: "mother", Roles: []string{"mother"}}}
	lc := f.lintContext(ctx, sc, "en", "")
	rels := lc.Space.RelationsOf("me")
	if len(rels) != 1 || rels[0].ContactID != "mother" {
		t.Fatalf("unexpected rels: %+v", rels)
	}
}

func TestCommitErrorWithPrev(t *testing.T) {
	ctx, f, p := setup(t)
	// Create and commit buy action
	created, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Patch it with a new operation
	patched, err := f.PatchAction(ctx, dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		Patch:         actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "socks"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Commit again but with Lists port returning error in AddItems
	fp := &failPorts{fakePorts: *p, failAddItems: true}
	fFail := New(ports.Ports{Lists: fp, Contacts: p, Calendar: p, Now: func() time.Time { return monday }}, nil, "", "")
	_, err = fFail.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: patched.ActionID},
	})
	if err == nil {
		t.Fatal("expected AddItems error")
	}
	// Verify action status remains StatusCommitted because prev != nil
	got, err := f.GetAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: patched.ActionID})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != dbo4sneatai.StatusCommitted {
		t.Fatalf("expected StatusCommitted, got %s", got.Status)
	}
}

func TestQueryActionFiltering(t *testing.T) {
	ctx, f, _ := setup(t)
	// Create and commit a schedule action (KindSchedule)
	sched, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic: actionspec.Semantic{
			Kind:     actionspec.KindSchedule,
			Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "Soccer"}, Contacts: []actionspec.ContactRef{{Mention: "Alice"}}, Slots: []actionspec.Slot{{Weekday: "mo", Time: "10:00", Repeats: actionspec.RepeatWeekly}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: sched.ActionID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Also insert an action with KindBuy but no commits
	_ = dal4sneatai.RunSpaceWorker(ctx, dto4spaceus.NewSpaceRequest(spaceID), func(c facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry := dal4sneatai.NewActionEntry(spaceID, "act_nocommit")
		entry.Data.Kind = string(actionspec.KindBuy)
		entry.Data.Status = dbo4sneatai.StatusCommitted
		entry.Data.CreatedAt, entry.Data.UpdatedAt, entry.Data.CreatedBy = monday, monday, userID
		return tx.Set(c, entry.Record)
	})

	// Also commit a buy action with a deadline
	buyAct, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic: actionspec.Semantic{
			Operations: []actionspec.Operation{{
				Objects:  []actionspec.Text{{Text: "milk"}},
				Deadline: &actionspec.DateRef{Date: "2026-09-30"},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: buyAct.ActionID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Query with Before = "2026-09-10" so milk with deadline 2026-09-30 is filtered out
	res, err := f.Query(ctx, dto4sneatai.QueryRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Before:       &actionspec.DateRef{Date: "2026-09-10"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 0 {
		t.Fatalf("expected milk to be skipped by Before filter: %+v", res.Items)
	}
}

func TestDboValidateErrorsOnZeroTime(t *testing.T) {
	ctx, f, p := setup(t)
	runner := &fakeRunner{response: ports.ChatTurnResponse{Reply: "hello"}}
	fZero := New(ports.Ports{Lists: p, Contacts: p, Calendar: p, Now: func() time.Time { return time.Time{} }}, runner, "", "")
	// CreateAction fails because dbo.CreatedAt is zero
	_, err := fZero.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "createdAt") {
		t.Fatalf("expected createdAt validation error, got %v", err)
	}

	// PatchAction fails when dbo.Validate fails (e.g. createdBy is empty)
	createdForPatchErr, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = dal4sneatai.RunSpaceWorker(ctx, dto4spaceus.NewSpaceRequest(spaceID), func(c facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		type unvalidatedDbo struct {
			Status    string    `firestore:"status"`
			CreatedAt time.Time `firestore:"createdAt"`
			CreatedBy string    `firestore:"createdBy"`
		}
		rawRecord := dalrecord.NewDataWithID(createdForPatchErr.ActionID, dal4sneatai.NewActionKey(spaceID, createdForPatchErr.ActionID), &unvalidatedDbo{
			Status:    "draft",
			CreatedAt: monday,
			CreatedBy: "",
		})
		return tx.Set(c, rawRecord.Record)
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.PatchAction(ctx, dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: createdForPatchErr.ActionID},
		Patch:         actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "socks"}}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "createdBy") {
		t.Fatalf("expected createdBy error on PatchAction, got %v", err)
	}

	// CommitAction with client draft fails because dbo.Validate() checks createdAt/updatedAt
	_, err = fZero.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_zero_client"},
		Semantic:      &actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "gloves"}}}}},
	})
	if err == nil || (!strings.Contains(err.Error(), "createdAt") && !strings.Contains(err.Error(), "updatedAt")) {
		t.Fatalf("expected validation error on CommitAction with client draft, got %v", err)
	}

	// SendMessage fails because entry.Data.Validate() checks createdAt/updatedAt
	_, err = fZero.SendMessage(ctx, dto4sneatai.ChatSendRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Text:         "hi",
	})
	if err == nil || (!strings.Contains(err.Error(), "createdAt") && !strings.Contains(err.Error(), "updatedAt")) {
		t.Fatalf("expected validation error on SendMessage, got %v", err)
	}
}

func TestDatabaseErrors(t *testing.T) {
	ctx, f, p := setup(t)
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// loadSpace fails when GetMulti returns error
	cfgGetMulti := &errorTxConfig{failGetMulti: true, failGetMultiAfter: 1}
	ctxErrGetMulti := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgGetMulti}), userID)
	_, err = f.loadSpace(ctxErrGetMulti, spaceID)
	if err == nil || !strings.Contains(err.Error(), "simulated getMulti error") {
		t.Fatalf("expected simulated getMulti error, got %v", err)
	}

	// CreateAction fails when tx.Exists returns error in NewActionID
	cfgExists := &errorTxConfig{failExists: true}
	ctxErrExists := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgExists}), userID)
	_, err = f.CreateAction(ctxErrExists, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated exists error") {
		t.Fatalf("expected simulated exists error on CreateAction, got %v", err)
	}

	// CreateAction fails when tx.Insert returns error
	cfgInsert := &errorTxConfig{failInsert: true}
	ctxErrInsert := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgInsert}), userID)
	_, err = f.CreateAction(ctxErrInsert, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated insert error") {
		t.Fatalf("expected simulated insert error, got %v", err)
	}

	// Create a real action to test Patch, Cancel, and Commit failures
	created, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// PatchAction fails when tx.Set returns error
	cfgSet := &errorTxConfig{failSet: true}
	ctxErrSet := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgSet}), userID)
	_, err = f.PatchAction(ctxErrSet, dto4sneatai.PatchActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		Patch:         actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "hat"}}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated set error") {
		t.Fatalf("expected simulated set error on patch, got %v", err)
	}

	// CancelAction fails when tx.Set returns error
	_, err = f.CancelAction(ctxErrSet, dto4sneatai.ActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID,
	})
	if err == nil || !strings.Contains(err.Error(), "simulated set error") {
		t.Fatalf("expected simulated set error on cancel, got %v", err)
	}

	// CommitAction fails when Phase 3 tx.Set returns error
	_, err = f.CommitAction(ctxErrSet, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated set error") {
		t.Fatalf("expected simulated set error on commit, got %v", err)
	}

	// CommitAction fails in Phase 3 when GetAction returns error (failGetAfter: 2)
	actForPhase3, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Semantic:     actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "apples"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfgGetPhase3 := &errorTxConfig{failGet: true, failGetAfter: 2}
	ctxErrGetPhase3 := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgGetPhase3}), userID)
	_, err = f.CommitAction(ctxErrGetPhase3, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: actForPhase3.ActionID},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated get error") {
		t.Fatalf("expected simulated get error in commit phase 3, got %v", err)
	}

	// upsertClientDraft fails when GetAction returns an error other than NotFound
	cfgGetDraft := &errorTxConfig{failGet: true, failGetAfter: 1}
	ctxErrGetDraft := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgGetDraft}), userID)
	_, err = f.CommitAction(ctxErrGetDraft, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_err_draft"},
		Semantic:      &actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "pears"}}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated get error") {
		t.Fatalf("expected simulated get error in upsertClientDraft, got %v", err)
	}

	// Query with query reader failure
	cfgQuery := &errorTxConfig{failQuery: true}
	ctxErrQuery := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgQuery}), userID)
	qRes, err := f.Query(ctxErrQuery, dto4sneatai.QueryRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID)})
	if err != nil {
		t.Fatal(err)
	}
	_ = qRes

	// SendMessage fails when tx.Exists fails in NewConversationID
	runner := &fakeRunner{response: ports.ChatTurnResponse{Reply: "hello"}}
	fChat := New(ports.Ports{Lists: p, Contacts: p, Calendar: p, Now: func() time.Time { return monday }}, runner, "", "")
	_, err = fChat.SendMessage(ctxErrExists, dto4sneatai.ChatSendRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Text:         "hi",
	})
	if err == nil || !strings.Contains(err.Error(), "simulated exists error") {
		t.Fatalf("expected simulated exists error on SendMessage, got %v", err)
	}

	// SendMessage step 1 fails when tx.Set fails
	_, err = fChat.SendMessage(ctxErrSet, dto4sneatai.ChatSendRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Text:         "hi",
	})
	if err == nil || !strings.Contains(err.Error(), "simulated set error") {
		t.Fatalf("expected simulated set error on SendMessage, got %v", err)
	}

	// SendMessage step 1 fails when GetAndCreateConversation fails with existing conversation ID
	cfgGetStep1 := &errorTxConfig{failGet: true, failGetAfter: 1}
	ctxErrGetStep1 := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgGetStep1}), userID)
	_, err = fChat.SendMessage(ctxErrGetStep1, dto4sneatai.ChatSendRequest{
		SpaceRequest:   dto4spaceus.NewSpaceRequest(spaceID),
		ConversationID: "conv_existing",
		Text:           "hi",
	})
	if err == nil || !strings.Contains(err.Error(), "simulated get error") {
		t.Fatalf("expected simulated get error on GetAndCreateConversation, got %v", err)
	}

	// SendMessage step 3 fails on GetConversation (tx.Get in step 3)
	cfgGetStep3 := &errorTxConfig{failGet: true, failGetAfter: 1}
	ctxErrGetStep3 := facade.NewContextWithUserID(facade.WithSneatDB(ctx, errorDB{DB: db, cfg: cfgGetStep3}), userID)
	_, err = fChat.SendMessage(ctxErrGetStep3, dto4sneatai.ChatSendRequest{
		SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
		Text:         "hi",
	})
	if err == nil || !strings.Contains(err.Error(), "simulated get error") {
		t.Fatalf("expected simulated get error on step 3 GetConversation, got %v", err)
	}
}

