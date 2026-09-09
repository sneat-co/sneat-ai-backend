package gateway

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/semlint"
	"github.com/sneat-co/sneat-core-modules/aigateway"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
)

type fakeClient struct {
	text     string
	err      error
	delay    time.Duration
	requests []aigateway.Request
}

func (c *fakeClient) Complete(_ context.Context, req aigateway.Request) (aigateway.Response, error) {
	c.requests = append(c.requests, req)
	if c.delay > 0 {
		time.Sleep(c.delay)
	}
	if c.err != nil {
		return aigateway.Response{}, c.err
	}
	return aigateway.Response{Text: c.text, Model: "test", CostMicroUSD: 42}, nil
}

type fakeProtocol struct {
	lists        []ports.ListBrief
	contextCalls int
	conversation dto4sneatai.GetConversationResponse
	validate     dto4sneatai.ActionResponse
	create       dto4sneatai.ActionResponse
	patch        dto4sneatai.ActionResponse
	commit       dto4sneatai.CommitActionResponse
	query        dto4sneatai.QueryResponse
	created      []dto4sneatai.CreateActionRequest
	patched      []dto4sneatai.PatchActionRequest
	committed    []dto4sneatai.CommitActionRequest
	queried      []dto4sneatai.QueryRequest
}

func (p *fakeProtocol) Context(facade.ContextWithUser, dto4spaceus.SpaceRequest) (dto4sneatai.ContextResponse, error) {
	p.contextCalls++
	lists := p.lists
	if lists == nil {
		lists = []ports.ListBrief{{ID: "buy!groceries", Title: "Groceries", Count: 2}}
	}
	return dto4sneatai.ContextResponse{
		Space:    dto4sneatai.SpaceInfo{ID: "s1", Timezone: "Europe/Dublin"},
		Today:    "2026-09-07",
		Weekday:  "mo",
		Contacts: []ports.Contact{{ID: "v", Type: "person", Title: "Vasilisa"}},
		Lists:    lists,
	}, nil
}

func (p *fakeProtocol) GetConversation(facade.ContextWithUser, dto4sneatai.GetConversationRequest) (dto4sneatai.GetConversationResponse, error) {
	return p.conversation, nil
}

func (p *fakeProtocol) CreateAction(_ facade.ContextWithUser, r dto4sneatai.CreateActionRequest) (dto4sneatai.ActionResponse, error) {
	p.created = append(p.created, r)
	return p.create, nil
}

func (p *fakeProtocol) PatchAction(_ facade.ContextWithUser, r dto4sneatai.PatchActionRequest) (dto4sneatai.ActionResponse, error) {
	p.patched = append(p.patched, r)
	return p.patch, nil
}

func (p *fakeProtocol) ValidateAction(facade.ContextWithUser, dto4sneatai.ValidateActionRequest) (dto4sneatai.ActionResponse, error) {
	return p.validate, nil
}

func (p *fakeProtocol) CommitAction(_ facade.ContextWithUser, r dto4sneatai.CommitActionRequest) (dto4sneatai.CommitActionResponse, error) {
	p.committed = append(p.committed, r)
	return p.commit, nil
}

func (p *fakeProtocol) Query(_ facade.ContextWithUser, r dto4sneatai.QueryRequest) (dto4sneatai.QueryResponse, error) {
	p.queried = append(p.queried, r)
	return p.query, nil
}

func newRunner(client *fakeClient, p *fakeProtocol) *Runner {
	r := New(client, Options{Model: "test-model"})
	r.BindProtocol(p)
	return r
}

func turn(text string) ports.ChatTurnRequest {
	return ports.ChatTurnRequest{UserID: "u1", SpaceID: "s1", ConversationID: "conv_1", Text: text}
}

func TestRunTurnCommitsWhenValid(t *testing.T) {
	p := &fakeProtocol{
		create: dto4sneatai.ActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusValidated, Validation: semlint.Validation{CanCommit: true}},
		commit: dto4sneatai.CommitActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusCommitted, Reply: "Added milk to Groceries", Result: dbo4sneatai.CommitResult{Links: []string{"https://sneat.app/l/1"}}},
	}
	client := &fakeClient{text: "```json\n{\"semantic\":{\"kind\":\"buy\",\"operations\":[{\"objects\":[{\"text\":\"milk\",\"language\":\"en\"}]}]},\"language\":\"en\"}\n```"}
	got, err := newRunner(client, p).RunTurn(context.Background(), turn("Buy milk for Vasilisa"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.created) != 1 || p.created[0].Semantic.Kind != actionspec.KindBuy || p.created[0].Utterance != "Buy milk for Vasilisa" {
		t.Fatalf("create: %+v", p.created)
	}
	if len(p.committed) != 1 || p.committed[0].ActionID != "act_1" {
		t.Fatalf("commit: %+v", p.committed)
	}
	if !strings.HasPrefix(got.Reply, "Added milk to Groceries") || !strings.Contains(got.Reply, "https://sneat.app/l/1") {
		t.Fatalf("reply: %q", got.Reply)
	}
	if got.ActionIDs[0] != "act_1" || got.Links[0] != "https://sneat.app/l/1" || got.Usage.CostMicroUSD != 42 || got.Usage.Turns != 1 {
		t.Fatalf("%+v", got)
	}
	req := client.requests[0]
	if req.Model != "test-model" || req.Product != "sneatai" || req.UserID != "u1" || req.SpaceID != "s1" {
		t.Fatalf("attribution: %+v", req)
	}
	if !strings.Contains(req.System, "v: Vasilisa") || !strings.Contains(req.System, "buy!groceries") || !strings.Contains(req.System, "today=2026-09-07") {
		t.Fatal("system prompt lacks context")
	}
	if len(req.Messages) != 1 || req.Messages[0].Text != "Buy milk for Vasilisa" {
		t.Fatalf("messages: %+v", req.Messages)
	}
}

func TestRunTurnAsksWhenNeedsInput(t *testing.T) {
	p := &fakeProtocol{
		create: dto4sneatai.ActionResponse{ActionID: "act_2", Status: dbo4sneatai.StatusNeedsInput, Validation: semlint.Validation{
			Questions: []semlint.Question{{Text: "Who is the dentist appointment for, and at what time?"}},
		}},
	}
	client := &fakeClient{text: `{"semantic":{"kind":"schedule","schedule":{"activity":{"text":"dentist","language":"en"},"slots":[{"weekday":"fr"}]}}}`}
	got, err := newRunner(client, p).RunTurn(context.Background(), turn("Dentist on Friday"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.committed) != 0 {
		t.Fatal("must not commit")
	}
	if got.Reply != "Who is the dentist appointment for, and at what time?" || got.ActionIDs[0] != "act_2" {
		t.Fatalf("%+v", got)
	}
}

func TestRunTurnPatchesOpenDraft(t *testing.T) {
	p := &fakeProtocol{
		conversation: dto4sneatai.GetConversationResponse{Messages: []dto4sneatai.ChatMessage{
			{Role: "user", Text: "Dentist on Friday"},
			{Role: "assistant", Text: "Who is it for, and at what time?", ActionIDs: []string{"act_2"}},
			{Role: "user", Text: "Vasilisa at 4:30pm"},
		}},
		validate: dto4sneatai.ActionResponse{ActionID: "act_2", Status: dbo4sneatai.StatusNeedsInput, Semantic: actionspec.Semantic{Kind: actionspec.KindSchedule}},
		patch:    dto4sneatai.ActionResponse{ActionID: "act_2", Status: dbo4sneatai.StatusValidated, Validation: semlint.Validation{CanCommit: true}},
		commit:   dto4sneatai.CommitActionResponse{ActionID: "act_2", Status: dbo4sneatai.StatusCommitted, Result: dbo4sneatai.CommitResult{Summary: "Dentist for Vasilisa on Fri 16:30", Links: []string{"https://sneat.app/h/2"}}},
	}
	client := &fakeClient{text: `{"semantic":{"schedule":{"contacts":[{"mention":"Vasilisa"}],"slots":[{"weekday":"fr","time":"16:30"}]}}}`}
	got, err := newRunner(client, p).RunTurn(context.Background(), turn("Vasilisa at 4:30pm"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.created) != 0 || len(p.patched) != 1 || p.patched[0].ActionID != "act_2" {
		t.Fatalf("expected a patch of act_2: created=%d patched=%+v", len(p.created), p.patched)
	}
	if !strings.HasPrefix(got.Reply, "Dentist for Vasilisa on Fri 16:30") || got.Links[0] != "https://sneat.app/h/2" {
		t.Fatalf("%+v", got)
	}
	req := client.requests[0]
	if !strings.Contains(req.System, "DRAFT (open action act_2") || !strings.Contains(req.System, "Who is it for") {
		t.Fatal("draft not shown to the model")
	}
	// History: the stored copy of the current message must not be duplicated.
	if len(req.Messages) != 3 || req.Messages[2].Text != "Vasilisa at 4:30pm" || req.Messages[0].Role != aigateway.RoleUser {
		t.Fatalf("messages: %+v", req.Messages)
	}
}

func TestRunTurnQueryRendersItems(t *testing.T) {
	p := &fakeProtocol{query: dto4sneatai.QueryResponse{Items: []dto4sneatai.QueryItem{
		{ListID: "buy!groceries", Item: ports.ListItem{Title: "кроссовки"}, Contacts: []string{"v"}, Deadline: "2026-09-30", Link: "https://sneat.app/l/g"},
		{ListID: "buy!groceries", Item: ports.ListItem{Title: "носки для Vasilisa"}, Contacts: []string{"v"}, Link: "https://sneat.app/l/g"},
	}}}
	client := &fakeClient{text: `{"query":{"contacts":[{"mention":"Василисе"}]},"language":"ru"}`}
	got, err := newRunner(client, p).RunTurn(context.Background(), turn("Что нужно купить Василисе?"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.queried) != 1 || p.queried[0].Contacts[0].Mention != "Василисе" {
		t.Fatalf("%+v", p.queried)
	}
	want := "Нужно купить:\n- кроссовки (для Vasilisa), до 2026-09-30\n- носки для Vasilisa\nhttps://sneat.app/l/g"
	if got.Reply != want {
		t.Fatalf("reply:\n%s\nwant:\n%s", got.Reply, want)
	}
	if len(got.Links) != 1 {
		t.Fatalf("links: %v", got.Links)
	}
}

func TestRunTurnPlainReplyAndFallbacks(t *testing.T) {
	p := &fakeProtocol{}
	got, err := newRunner(&fakeClient{text: `{"reply":"Привет! Чем помочь?","language":"ru"}`}, p).RunTurn(context.Background(), turn("Привет"))
	if err != nil || got.Reply != "Привет! Чем помочь?" {
		t.Fatalf("%v %+v", err, got)
	}
	got, err = newRunner(&fakeClient{text: "Sure, I can help with that."}, p).RunTurn(context.Background(), turn("hi"))
	if err != nil || got.Reply != "Sure, I can help with that." {
		t.Fatalf("non-JSON output must be surfaced: %v %+v", err, got)
	}
	if _, err = newRunner(&fakeClient{err: errors.New("boom")}, p).RunTurn(context.Background(), turn("hi")); err == nil {
		t.Fatal("model error must fail the turn")
	}
	if _, err = New(&fakeClient{}, Options{}).RunTurn(context.Background(), turn("hi")); !errors.Is(err, ErrNotBound) {
		t.Fatalf("unbound: %v", err)
	}
	if _, err = New(nil, Options{}).RunTurn(context.Background(), turn("hi")); err == nil {
		t.Fatal("nil client must fail")
	}
}

func TestParseOutput(t *testing.T) {
	out, err := parseOutput("Here you go:\n{\"semantic\":{\"operations\":[{\"objects\":[{\"text\":\"milk\"}]}]}}\nThanks")
	if err != nil || out.Semantic == nil || out.Semantic.Kind != actionspec.KindBuy {
		t.Fatalf("%v %+v", err, out)
	}
	if _, err := parseOutput(`{"foo":1}`); err == nil {
		t.Fatal("empty output must be rejected")
	}
	if _, err := parseOutput("{not json"); err == nil {
		t.Fatal("broken json must be rejected")
	}
	if detectLanguage("Купить молоко") != "ru" || detectLanguage("Buy milk") != "en" {
		t.Fatal("language detection")
	}
}

func TestProvidersAndModelRouting(t *testing.T) {
	anth := &fakeClient{text: `{"reply":"from anthropic"}`}
	zai := &fakeClient{text: `{"reply":"from zai"}`}
	r := NewWithProviders([]Provider{
		{ID: "anthropic", Title: "Anthropic", Client: anth, Models: []ports.ChatModel{{ID: "claude-haiku-4-5"}}, DefaultModel: "claude-haiku-4-5"},
		{ID: "zai", Title: "z.ai", Client: zai, Models: []ports.ChatModel{{ID: "glm-4.7"}}, DefaultModel: "glm-4.7"},
	}, Options{})
	r.BindProtocol(&fakeProtocol{})
	if got := r.ChatProviders(); len(got) != 2 || got[1].ID != "zai" || got[0].DefaultModel != "claude-haiku-4-5" {
		t.Fatalf("%+v", got)
	}
	resp, err := r.RunTurn(context.Background(), turn("hi"))
	if err != nil || resp.Provider != "anthropic" || resp.Model != "test" || anth.requests[0].Model != "claude-haiku-4-5" {
		t.Fatalf("default: %v %+v", err, resp)
	}
	req := turn("hi")
	req.Provider, req.Model = "zai", "glm-4.5-air"
	resp, err = r.RunTurn(context.Background(), req)
	if err != nil || resp.Provider != "zai" || resp.Reply != "from zai" || zai.requests[0].Model != "glm-4.5-air" {
		t.Fatalf("zai: %v %+v", err, resp)
	}
	req.Provider = "nope"
	if _, err = r.RunTurn(context.Background(), req); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestParseOutputToleratesBareSemanticAndThinking(t *testing.T) {
	out, err := parseOutput(`{"kind":"buy","operations":[{"objects":[{"text":"apples","language":"en"}],"contacts":[{"mention":"Vasilisa"}],"deadline":{"weekday":"fr"}}],"language":"en"}`)
	if err != nil || out.Semantic == nil || out.Semantic.Kind != actionspec.KindBuy || out.Semantic.Operations[0].Contacts[0].Mention != "Vasilisa" {
		t.Fatalf("bare semantic: %v %+v", err, out)
	}
	out, err = parseOutput("<think>the user wants a patch</think>\n{\"schedule\":{\"contacts\":[{\"mention\":\"Vasilisa\"}],\"slots\":[{\"weekday\":\"fr\",\"time\":\"16:30\"}]},\"language\":\"en\"}")
	if err != nil || out.Semantic == nil || out.Semantic.Schedule == nil || out.Semantic.Schedule.Slots[0].Time != "16:30" {
		t.Fatalf("bare patch after thinking: %v %+v", err, out)
	}
	if _, err = parseOutput(`{"kind":"buy","bogus":1}`); err == nil {
		t.Fatal("unknown fields in a bare semantic must be rejected")
	}
}

// A slow turn raises exactly one question: the model, or us? The phase
// timings answer it without a profiler, so a slow provider cannot be
// mistaken for slow context loading or slow commits.
func TestRunTurnReportsWhereTheTimeWent(t *testing.T) {
	p := &fakeProtocol{
		create: dto4sneatai.ActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusValidated, Validation: semlint.Validation{CanCommit: true}},
		commit: dto4sneatai.CommitActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusCommitted, Reply: "Added milk"},
	}
	client := &fakeClient{
		delay: 30 * time.Millisecond,
		text:  `{"semantic":{"kind":"buy","operations":[{"objects":[{"text":"milk","language":"en"}]}]},"language":"en"}`,
	}
	got, err := newRunner(client, p).RunTurn(context.Background(), turn("Buy milk for Vasilisa"))
	if err != nil {
		t.Fatal(err)
	}
	usage := got.Usage
	if usage.ModelMS < 25 {
		t.Fatalf("the provider call took 30ms but modelMS = %d", usage.ModelMS)
	}
	if usage.DurationMS < usage.ModelMS {
		t.Fatalf("total %dms is below the model call alone (%dms)", usage.DurationMS, usage.ModelMS)
	}
	if usage.ContextMS+usage.ModelMS+usage.ActionMS > usage.DurationMS {
		t.Fatalf("phases %d+%d+%d exceed the total %d", usage.ContextMS, usage.ModelMS, usage.ActionMS, usage.DurationMS)
	}
}

// A provider outage must not take chat down for everyone on the default.
func TestRunTurnFallsBackToTheNextProvider(t *testing.T) {
	answer := `{"semantic":{"kind":"buy","operations":[{"objects":[{"text":"milk","language":"en"}]}]},"language":"en"}`
	newProtocol := func() *fakeProtocol {
		return &fakeProtocol{
			create: dto4sneatai.ActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusValidated, Validation: semlint.Validation{CanCommit: true}},
			commit: dto4sneatai.CommitActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusCommitted, Reply: "Added milk"},
		}
	}
	build := func(first, second *fakeClient) *Runner {
		r := NewWithProviders([]Provider{
			{ID: "zai", Client: first, DefaultModel: "glm-5.3-flash"},
			{ID: "anthropic", Client: second, DefaultModel: "haiku"},
		}, Options{})
		return r
	}

	// Default turn: the first provider is out, the second answers, and the
	// response attributes the answer to whoever actually produced it.
	down := &fakeClient{err: errors.New("insufficient balance")}
	up := &fakeClient{text: answer}
	p := newProtocol()
	r := build(down, up)
	r.BindProtocol(p)
	got, err := r.RunTurn(context.Background(), turn("Buy milk for Vasilisa"))
	if err != nil {
		t.Fatalf("a working fallback must answer the turn: %v", err)
	}
	if got.Provider != "anthropic" || got.Model != "test" {
		t.Fatalf("the answer must name who served it: %+v", got)
	}
	if len(down.requests) != 1 || len(up.requests) != 1 {
		t.Fatalf("attempts: first=%d second=%d", len(down.requests), len(up.requests))
	}
	// The fallback's own default model, not the dead provider's.
	if up.requests[0].Model != "haiku" {
		t.Fatalf("fallback model = %q", up.requests[0].Model)
	}
	if len(p.committed) != 1 || got.Usage.CostMicroUSD != 42 {
		t.Fatalf("only the successful call counts: %+v", got.Usage)
	}

	// An explicit choice is honoured, including its failure: the message is
	// never quietly sent to a vendor the caller did not pick.
	down = &fakeClient{err: errors.New("insufficient balance")}
	up = &fakeClient{text: answer}
	r = build(down, up)
	r.BindProtocol(newProtocol())
	req := turn("Buy milk for Vasilisa")
	req.Provider = "zai"
	if _, err = r.RunTurn(context.Background(), req); err == nil {
		t.Fatal("an explicitly chosen provider must fail visibly")
	}
	if len(up.requests) != 0 {
		t.Fatalf("the unchosen provider was called %d time(s)", len(up.requests))
	}

	// Every provider down is still an error, not a silent empty reply.
	r = build(&fakeClient{err: errors.New("down")}, &fakeClient{err: errors.New("also down")})
	r.BindProtocol(newProtocol())
	if _, err = r.RunTurn(context.Background(), turn("Buy milk for Vasilisa")); err == nil {
		t.Fatal("all providers failing must return an error")
	}
}
