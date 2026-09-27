package gateway

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/semlint"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
)

type errProtocol struct {
	fakeProtocol
	contextErr  error
	queryErr    error
	createErr   error
	patchErr    error
	commitErr   error
	getConvErr  error
}

func (p *errProtocol) Context(ctx facade.ContextWithUser, req dto4spaceus.SpaceRequest) (dto4sneatai.ContextResponse, error) {
	if p.contextErr != nil {
		return dto4sneatai.ContextResponse{}, p.contextErr
	}
	return p.fakeProtocol.Context(ctx, req)
}

func (p *errProtocol) Query(ctx facade.ContextWithUser, req dto4sneatai.QueryRequest) (dto4sneatai.QueryResponse, error) {
	if p.queryErr != nil {
		return dto4sneatai.QueryResponse{}, p.queryErr
	}
	return p.fakeProtocol.Query(ctx, req)
}

func (p *errProtocol) CreateAction(ctx facade.ContextWithUser, req dto4sneatai.CreateActionRequest) (dto4sneatai.ActionResponse, error) {
	if p.createErr != nil {
		return dto4sneatai.ActionResponse{}, p.createErr
	}
	return p.fakeProtocol.CreateAction(ctx, req)
}

func (p *errProtocol) PatchAction(ctx facade.ContextWithUser, req dto4sneatai.PatchActionRequest) (dto4sneatai.ActionResponse, error) {
	if p.patchErr != nil {
		return dto4sneatai.ActionResponse{}, p.patchErr
	}
	return p.fakeProtocol.PatchAction(ctx, req)
}

func (p *errProtocol) CommitAction(ctx facade.ContextWithUser, req dto4sneatai.CommitActionRequest) (dto4sneatai.CommitActionResponse, error) {
	if p.commitErr != nil {
		return dto4sneatai.CommitActionResponse{}, p.commitErr
	}
	return p.fakeProtocol.CommitAction(ctx, req)
}

func (p *errProtocol) GetConversation(ctx facade.ContextWithUser, req dto4sneatai.GetConversationRequest) (dto4sneatai.GetConversationResponse, error) {
	if p.getConvErr != nil {
		return dto4sneatai.GetConversationResponse{}, p.getConvErr
	}
	return p.fakeProtocol.GetConversation(ctx, req)
}

func TestFastpathListNameOf(t *testing.T) {
	if got := listNameOf("groceries"); got != "groceries" {
		t.Fatalf("expected groceries, got %s", got)
	}
	if got := listNameOf("buy!groceries"); got != "groceries" {
		t.Fatalf("expected groceries, got %s", got)
	}
}

func TestStripThinkingAndDoneText(t *testing.T) {
	// Strip thinking unclosed tag
	if got := stripThinking("before <think> unfinished thought"); got != "before" {
		t.Fatalf("expected 'before', got %q", got)
	}
	// Done text
	if got := doneText("ru"); got != "Готово." {
		t.Fatalf("expected 'Готово.', got %q", got)
	}
	if got := doneText("en"); got != "Done." {
		t.Fatalf("expected 'Done.', got %q", got)
	}
	// Question text empty
	if got := questionText(nil, "ru"); got != "Уточните, пожалуйста, детали." {
		t.Fatalf("expected Russian default, got %q", got)
	}
	if got := questionText(nil, "en"); got != "Could you give me a bit more detail?" {
		t.Fatalf("expected English default, got %q", got)
	}
}

func TestBuildPromptAndContactLine(t *testing.T) {
	sc := dto4sneatai.ContextResponse{
		Space: dto4sneatai.SpaceInfo{ID: "sp1", Timezone: "UTC"},
		Me: &ports.Contact{
			ID:    "me",
			Title: "Myself",
			Nick:  "Alex",
		},
		Contacts: []ports.Contact{
			{ID: "c1", First: "John", Last: "Doe", Nick: "Johnny", Type: "company"},
			{ID: "c2", First: "Jane", Last: "Smith"},
		},
		Happenings: []ports.Happening{
			{ID: "h1", Title: "Dentist", Type: "appointment"},
		},
	}
	history := []dto4sneatai.ChatMessage{
		{Role: string(dbo4sneatai.RoleAssistant), Text: "leading assistant to drop"},
		{Role: string(dbo4sneatai.RoleUser), Text: "first user"},
		{Role: string(dbo4sneatai.RoleUser), Text: "second user (consecutive)"},
		{Role: string(dbo4sneatai.RoleUser), Text: "   "}, // blank
	}
	p := buildPrompt(sc, ports.ChatTurnRequest{Text: "and third user"}, history, nil)
	if !strings.Contains(p.System, "me: me: Myself (Alex)") {
		t.Fatalf("expected me in system prompt: %s", p.System)
	}
	if !strings.Contains(p.System, "Dentist [appointment]") {
		t.Fatalf("expected happening in system prompt: %s", p.System)
	}
	if len(p.Messages) != 1 || !strings.Contains(p.Messages[0].Text, "second user (consecutive)\nand third user") {
		t.Fatalf("expected merged user messages, got: %+v", p.Messages)
	}
}

func TestRenderQueryBranches(t *testing.T) {
	// Empty query with questions
	resQ := dto4sneatai.QueryResponse{
		Questions: []semlint.Question{{Text: "Which list?"}},
	}
	if got := renderQuery(resQ, "en", nil); got != "Which list?" {
		t.Fatalf("expected question text, got %q", got)
	}

	// Empty query without questions (ru and en)
	resEmpty := dto4sneatai.QueryResponse{}
	if got := renderQuery(resEmpty, "ru", nil); got != "Ничего не найдено." {
		t.Fatalf("expected 'Ничего не найдено.', got %q", got)
	}
	if got := renderQuery(resEmpty, "en", nil); got != "Nothing found." {
		t.Fatalf("expected 'Nothing found.', got %q", got)
	}

	// English query with items and happenings
	resFull := dto4sneatai.QueryResponse{
		Items: []dto4sneatai.QueryItem{
			{
				Item:     ports.ListItem{Title: "Apples"},
				Contacts: []string{"c1", "c_unknown"},
				Deadline: "2026-09-10",
				Link:     "https://sneat.app/item/1",
			},
			{
				Item:     ports.ListItem{Title: "Milk for Alice"},
				Contacts: []string{"c2"}, // title already mentions Alice if c2 is Alice
			},
		},
		Happenings: []dto4sneatai.QueryHappening{
			{
				Happening: ports.Happening{Title: "Meeting"},
				Next:      "tomorrow",
				Link:      "https://sneat.app/hap/1",
			},
		},
	}
	names := map[string]string{
		"c1": "Bob",
		"c2": "Alice",
	}
	outEn := renderQuery(resFull, "en", names)
	if !strings.Contains(outEn, "To buy:") || !strings.Contains(outEn, "(for Bob, c_unknown)") || !strings.Contains(outEn, ", by 2026-09-10") || !strings.Contains(outEn, "Planned:") {
		t.Fatalf("unexpected English output: %s", outEn)
	}
	// Russian query with happenings
	outRu := renderQuery(resFull, "ru", names)
	if !strings.Contains(outRu, "Нужно купить:") || !strings.Contains(outRu, "Запланировано:") || !strings.Contains(outRu, "до 2026-09-10") {
		t.Fatalf("unexpected Russian output: %s", outRu)
	}
}

func TestRunnerNameAndRouteErrors(t *testing.T) {
	r := &Runner{}
	if r.Name() != "gateway" {
		t.Fatalf("expected gateway, got %s", r.Name())
	}
	// No providers
	if _, _, err := r.route(ports.ChatTurnRequest{}); !errors.Is(err, ErrNoClient) {
		t.Fatalf("expected ErrNoClient, got %v", err)
	}

	// Provider with nil Client
	rNilClient := NewWithProviders([]Provider{{ID: "p1", Client: nil}}, Options{})
	if _, _, err := rNilClient.route(ports.ChatTurnRequest{}); !errors.Is(err, ErrNoClient) {
		t.Fatalf("expected ErrNoClient for nil Client, got %v", err)
	}

	// Model selection fallback to r.opts.Model
	rFallbackModel := NewWithProviders([]Provider{{ID: "p2", Client: &fakeClient{}}}, Options{Model: "opts-model"})
	_, model, err := rFallbackModel.route(ports.ChatTurnRequest{})
	if err != nil || model != "opts-model" {
		t.Fatalf("expected opts-model, got %s, err=%v", model, err)
	}
}

func TestRunnerLoadContextAndProtocolErrors(t *testing.T) {
	// Protocol Context error in RunTurn
	client := &fakeClient{text: `{"action":{"kind":"buy"}}`}
	protoErr := &errProtocol{contextErr: errors.New("ctx fail")}
	r := newRunner(client, &protoErr.fakeProtocol)
	r.protocol = protoErr
	_, err := r.RunTurn(context.Background(), ports.ChatTurnRequest{SpaceID: "sp1", UserID: "u1", Text: "something"})
	if err == nil || !strings.Contains(err.Error(), "load context: ctx fail") {
		t.Fatalf("expected load context error, got %v", err)
	}

	// Fastpath loadContext error
	protoFastErr := &errProtocol{contextErr: errors.New("fast ctx fail")}
	rFast := newRunner(client, &protoFastErr.fakeProtocol)
	rFast.protocol = protoFastErr
	_, err = rFast.RunTurn(context.Background(), ports.ChatTurnRequest{SpaceID: "sp1", UserID: "u1", Text: "clear wishlist"})
	if err == nil || !strings.Contains(err.Error(), "fast ctx fail") {
		t.Fatalf("expected fast ctx fail error, got %v", err)
	}

	// loadHistory edge cases
	proto := &fakeProtocol{
		conversation: dto4sneatai.GetConversationResponse{
			Messages: []dto4sneatai.ChatMessage{
				{Role: string(dbo4sneatai.RoleUser), Text: "old user msg"},
				{Role: string(dbo4sneatai.RoleAssistant), Text: "non-action assistant"},
			},
		},
	}
	rHist := newRunner(client, proto)
	rHist.opts.HistoryTurns = 1
	// ConversationID empty
	msgs, draft := rHist.loadHistory(facade.NewContextWithUserID(context.Background(), "u1"), ports.ChatTurnRequest{SpaceID: "sp1", UserID: "u1"})
	if msgs != nil || draft != nil {
		t.Fatal("expected nil history for empty ConversationID")
	}

	// Conversation load error
	protoConvErr := &errProtocol{getConvErr: errors.New("conv err")}
	rConvErr := newRunner(client, &protoConvErr.fakeProtocol)
	rConvErr.protocol = protoConvErr
	msgs, draft = rConvErr.loadHistory(facade.NewContextWithUserID(context.Background(), "u1"), ports.ChatTurnRequest{SpaceID: "sp1", ConversationID: "conv_1", UserID: "u1"})
	if msgs != nil || draft != nil {
		t.Fatal("expected nil history when GetConversation errors")
	}

	// History trimming and non-action assistant
	msgs, draft = rHist.loadHistory(facade.NewContextWithUserID(context.Background(), "u1"), ports.ChatTurnRequest{SpaceID: "sp1", ConversationID: "conv_1", UserID: "u1"})
	if len(msgs) != 1 || draft != nil {
		t.Fatalf("expected trimmed history without draft, got %d msgs", len(msgs))
	}
}

func TestRunActionErrorsAndFallbacks(t *testing.T) {
	client := &fakeClient{}
	// CreateAction error
	pCreateErr := &errProtocol{createErr: errors.New("create fail")}
	r := newRunner(client, &pCreateErr.fakeProtocol)
	r.protocol = pCreateErr
	var resp ports.ChatTurnResponse
	userCtx := facade.NewContextWithUserID(context.Background(), "u1")
	err := r.runAction(userCtx, ports.ChatTurnRequest{SpaceID: "sp1", UserID: "u1"}, nil, actionspec.Semantic{Kind: actionspec.KindBuy}, "en", &resp)
	if err == nil || !strings.Contains(err.Error(), "create action: create fail") {
		t.Fatalf("expected create action error, got %v", err)
	}

	// PatchAction error
	pPatchErr := &errProtocol{patchErr: errors.New("patch fail")}
	rPatch := newRunner(client, &pPatchErr.fakeProtocol)
	rPatch.protocol = pPatchErr
	draft := &openDraft{ActionID: "act_123", Semantic: actionspec.Semantic{Kind: actionspec.KindBuy}}
	err = rPatch.runAction(userCtx, ports.ChatTurnRequest{SpaceID: "sp1", UserID: "u1"}, draft, actionspec.Semantic{Kind: actionspec.KindBuy}, "en", &resp)
	if err == nil || !strings.Contains(err.Error(), "patch action: patch fail") {
		t.Fatalf("expected patch action error, got %v", err)
	}

	// CommitAction error
	pCommitErr := &errProtocol{
		fakeProtocol: fakeProtocol{create: dto4sneatai.ActionResponse{ActionID: "act_123", Validation: semlint.Validation{CanCommit: true}}},
		commitErr:    errors.New("commit fail"),
	}
	rCommit := newRunner(client, &pCommitErr.fakeProtocol)
	rCommit.protocol = pCommitErr
	err = rCommit.runAction(userCtx, ports.ChatTurnRequest{SpaceID: "sp1", UserID: "u1"}, nil, actionspec.Semantic{Kind: actionspec.KindBuy}, "en", &resp)
	if err == nil || !strings.Contains(err.Error(), "commit action: commit fail") {
		t.Fatalf("expected commit action error, got %v", err)
	}

	// CommitAction without Reply or Summary (falls back to doneText)
	pDone := &fakeProtocol{
		create: dto4sneatai.ActionResponse{ActionID: "act_123", Validation: semlint.Validation{CanCommit: true}},
		commit: dto4sneatai.CommitActionResponse{ActionID: "act_123"},
	}
	rDone := newRunner(client, pDone)
	resp = ports.ChatTurnResponse{}
	err = rDone.runAction(userCtx, ports.ChatTurnRequest{SpaceID: "sp1", UserID: "u1"}, nil, actionspec.Semantic{Kind: actionspec.KindBuy}, "ru", &resp)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Reply != "Готово." {
		t.Fatalf("expected 'Готово.', got %q", resp.Reply)
	}
}

func TestRunQueryErrorAndLinks(t *testing.T) {
	client := &fakeClient{}
	pQueryErr := &errProtocol{queryErr: errors.New("query fail")}
	r := newRunner(client, &pQueryErr.fakeProtocol)
	r.protocol = pQueryErr
	var resp ports.ChatTurnResponse
	userCtx := facade.NewContextWithUserID(context.Background(), "u1")
	err := r.runQuery(userCtx, dto4spaceus.NewSpaceRequest("sp1"), queryOutput{}, "en", nil, &resp)
	if err == nil || !strings.Contains(err.Error(), "query: query fail") {
		t.Fatalf("expected query error, got %v", err)
	}

	// Happening link addition
	pHap := &fakeProtocol{
		query: dto4sneatai.QueryResponse{
			Happenings: []dto4sneatai.QueryHappening{
				{Happening: ports.Happening{Title: "Hap"}, Link: "https://sneat.app/hap/1"},
			},
		},
	}
	rHap := newRunner(client, pHap)
	resp = ports.ChatTurnResponse{}
	err = rHap.runQuery(userCtx, dto4spaceus.NewSpaceRequest("sp1"), queryOutput{}, "en", nil, &resp)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Links) != 1 || resp.Links[0] != "https://sneat.app/hap/1" {
		t.Fatalf("expected happening link, got %+v", resp.Links)
	}
}

func TestContactNames(t *testing.T) {
	sc := dto4sneatai.ContextResponse{
		Contacts: []ports.Contact{
			{ID: "c1", First: "FirstOnly"},
			{ID: "c2", Nick: "NickOnly"},
		},
		Me: &ports.Contact{ID: "c3", Title: "Me"},
	}
	names := contactNames(sc)
	if names["c1"] != "FirstOnly" || names["c2"] != "NickOnly" || names["c3"] != "Me" {
		t.Fatalf("unexpected contact names: %+v", names)
	}
}
