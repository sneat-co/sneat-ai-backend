// Package gateway is the production ChatRunner: an in-process caller of
// the platform AI gateway (aigateway.Client, SDK-free and metered) that
// drives the Action Protocol directly through the facade.
//
// The model's only job is to turn the user's message into a semantic
// candidate (actionspec.Semantic), a query, or a plain reply, as JSON. The
// backend then does everything deterministic: create or patch the draft,
// validate, ask the validator's question, or commit and return the deep
// links. No tool use is needed from the model, which keeps the runner on the
// gateway's narrow completion contract and keeps the cost at one model call
// per turn.
package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/i18n4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-core-modules/aigateway"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// Protocol is the slice of the Action Protocol facade the runner drives.
// facade4sneatai.Facade satisfies it; tests use a fake.
type Protocol interface {
	Context(ctx facade.ContextWithUser, request dto4spaceus.SpaceRequest) (dto4sneatai.ContextResponse, error)
	GetConversation(ctx facade.ContextWithUser, request dto4sneatai.GetConversationRequest) (dto4sneatai.GetConversationResponse, error)
	CreateAction(ctx facade.ContextWithUser, request dto4sneatai.CreateActionRequest) (dto4sneatai.ActionResponse, error)
	PatchAction(ctx facade.ContextWithUser, request dto4sneatai.PatchActionRequest) (dto4sneatai.ActionResponse, error)
	ValidateAction(ctx facade.ContextWithUser, request dto4sneatai.ValidateActionRequest) (dto4sneatai.ActionResponse, error)
	CommitAction(ctx facade.ContextWithUser, request dto4sneatai.CommitActionRequest) (dto4sneatai.CommitActionResponse, error)
	Query(ctx facade.ContextWithUser, request dto4sneatai.QueryRequest) (dto4sneatai.QueryResponse, error)
}

// Provider is one AI provider the runner can route a turn to.
type Provider struct {
	// ID is what ChatTurnRequest.Provider names, e.g. "anthropic", "zai".
	ID    string
	Title string
	// Client is the metered gateway client for this provider.
	Client aigateway.Client
	// Models the UI may offer; a request may still name any model id.
	Models []ports.ChatModel
	// DefaultModel is used when the request names none ("" = the client's
	// own default).
	DefaultModel string
}

// Options configure the runner.
type Options struct {
	// Model is the fallback model when neither the request nor the provider
	// names one.
	Model string
	// Product is the metering attribution; defaults to "sneatai".
	Product string
	// MaxTokens caps the model's output; defaults to 1024.
	MaxTokens int
	// HistoryTurns is how many prior conversation messages are shown to the
	// model; defaults to 12.
	HistoryTurns int
}

// Runner implements ports.ChatRunner over one or more aigateway.Clients.
type Runner struct {
	providers []Provider
	protocol  Protocol
	opts      Options
}

// ErrNotBound is returned when RunTurn is called before BindProtocol.
var ErrNotBound = errors.New("gateway chat runner: protocol not bound")

// ErrNoClient is returned when the runner was built without a gateway client.
var ErrNoClient = errors.New("gateway chat runner: no AI gateway client")

// ErrUnknownProvider is returned when a request names a provider the runner
// does not have.
var ErrUnknownProvider = errors.New("gateway chat runner: unknown provider")

var (
	_ ports.ChatRunner  = (*Runner)(nil)
	_ ports.ChatCatalog = (*Runner)(nil)
)

// New builds a runner over one client registered as provider "anthropic".
// The facade is attached later with BindProtocol because the facade itself
// is built with the runner.
func New(client aigateway.Client, opts Options) *Runner {
	return NewWithProviders([]Provider{{ID: "anthropic", Title: "Anthropic", Client: client, DefaultModel: opts.Model}}, opts)
}

// NewWithProviders builds a runner that routes each turn to the provider
// the request names (the first one by default).
func NewWithProviders(providers []Provider, opts Options) *Runner {
	if opts.Product == "" {
		opts.Product = "sneatai"
	}
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = 1024
	}
	if opts.HistoryTurns <= 0 {
		opts.HistoryTurns = 12
	}
	return &Runner{providers: providers, opts: opts}
}

// ChatProviders implements ports.ChatCatalog.
func (r *Runner) ChatProviders() []ports.ChatProvider {
	out := make([]ports.ChatProvider, 0, len(r.providers))
	for _, p := range r.providers {
		out = append(out, ports.ChatProvider{ID: p.ID, Title: p.Title, Models: p.Models, DefaultModel: p.DefaultModel})
	}
	return out
}

// route picks the provider and model for a request.
func (r *Runner) route(request ports.ChatTurnRequest) (Provider, string, error) {
	if len(r.providers) == 0 {
		return Provider{}, "", ErrNoClient
	}
	p := r.providers[0]
	if request.Provider != "" {
		found := false
		for _, candidate := range r.providers {
			if candidate.ID == request.Provider {
				p, found = candidate, true
				break
			}
		}
		if !found {
			return Provider{}, "", fmt.Errorf("%w: %s", ErrUnknownProvider, request.Provider)
		}
	}
	if p.Client == nil {
		return Provider{}, "", ErrNoClient
	}
	model := request.Model
	if model == "" {
		model = p.DefaultModel
	}
	if model == "" {
		model = r.opts.Model
	}
	return p, model, nil
}

// Name identifies this runner for audit.
func (r *Runner) Name() string { return "gateway" }

// BindProtocol attaches the facade the runner acts through.
func (r *Runner) BindProtocol(p Protocol) { r.protocol = p }

// RunTurn produces the assistant's reply for one user message.
func (r *Runner) RunTurn(ctx context.Context, request ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	var response ports.ChatTurnResponse
	if r.protocol == nil {
		return response, ErrNotBound
	}
	provider, model, err := r.route(request)
	if err != nil {
		return response, err
	}
	response.Provider, response.Model = provider.ID, model
	started := time.Now()
	userCtx := facade.NewContextWithUserID(ctx, request.UserID)
	spaceReq := dto4spaceus.NewSpaceRequest(coretypes.SpaceID(request.SpaceID))

	// History first: it is what tells us whether the user is answering an
	// open question, and that is the one thing the fast path must know
	// before it may skip everything else.
	history, draft := r.loadHistory(userCtx, request)

	var sc dto4sneatai.ContextResponse
	contextLoaded := false
	loadContext := func() error {
		if contextLoaded {
			return nil
		}
		loaded, err := r.protocol.Context(userCtx, spaceReq)
		if err != nil {
			return fmt.Errorf("load context: %w", err)
		}
		sc, contextLoaded = loaded, true
		return nil
	}

	if draft == nil {
		if match := fastPath(request.Text); match != nil {
			ready := match.ListName == ""
			if !ready {
				// Naming a list is the one thing a pattern cannot settle on
				// its own. Read the Space's lists -- still far cheaper than a
				// model call -- and only take the shortcut on an exact,
				// unambiguous match.
				if err := loadContext(); err != nil {
					return response, err
				}
				if listID, ok := matchList(sc.Lists, match.ListName); ok {
					match.Semantic.Operations[0].ListID = listID
					ready = true
				}
			}
			if ready {
				return r.runFastPath(userCtx, request, match.Semantic, started)
			}
		}
	}

	if err := loadContext(); err != nil {
		return response, err
	}
	contextMS := time.Since(started).Milliseconds()

	prompt := buildPrompt(sc, request, history, draft)
	modelStarted := time.Now()
	completion, served, servedModel, err := r.complete(ctx, request, provider, model, prompt)
	response.Provider, response.Model = served, servedModel
	response.Usage = ports.ChatUsage{
		Turns:        1,
		Route:        RouteModel,
		CostMicroUSD: completion.CostMicroUSD,
		ContextMS:    contextMS,
		// The whole time spent talking to providers, including an attempt
		// that failed before a fallback answered: it is time the user waited.
		ModelMS:      time.Since(modelStarted).Milliseconds(),
		InputTokens:  completion.Usage.InputTokens,
		OutputTokens: completion.Usage.OutputTokens,
	}
	if err != nil {
		return response, fmt.Errorf("model call: %w", err)
	}
	if completion.Model != "" {
		response.Model = completion.Model
	}
	out, err := parseOutput(completion.Text)
	if err != nil {
		// A model that did not follow the contract still produced text the
		// user can read; surface it rather than fail the turn.
		response.Reply = strings.TrimSpace(completion.Text)
		response.Usage.DurationMS = time.Since(started).Milliseconds()
		return response, nil
	}
	lang := request.Language
	if lang == "" {
		lang = out.Language
	}
	if lang == "" {
		lang = detectLanguage(request.Text)
	}
	actionStarted := time.Now()
	switch {
	case out.Semantic != nil:
		err = r.runAction(userCtx, request, draft, *out.Semantic, lang, &response)
	case out.Query != nil:
		err = r.runQuery(userCtx, spaceReq, *out.Query, lang, contactNames(sc), &response)
	default:
		response.Reply = out.Reply
	}
	response.Usage.ActionMS = time.Since(actionStarted).Milliseconds()
	response.Usage.DurationMS = time.Since(started).Milliseconds()
	return response, err
}

// complete calls the routed provider and, when the caller expressed no
// preference, falls back to the next configured one. It returns the
// completion together with the provider and model that actually served it,
// so nothing downstream attributes an answer -- or its cost -- to a provider
// that did not produce it.
//
// An explicit request.Provider is never overridden. Someone who chose a
// vendor is entitled to have that choice fail visibly rather than have their
// message quietly sent somewhere else.
//
// Any error triggers the fallback, including one the request itself caused.
// aigateway.Client returns a bare error with no status, so a provider outage
// and a malformed request are indistinguishable here; guessing from the
// message text would be worse than the cost of being wrong, which is one
// extra failed call on a request that was going to fail anyway. Not falling
// back costs every default turn while a provider is down.
func (r *Runner) complete(ctx context.Context, request ports.ChatTurnRequest, provider Provider, model string, prompt prompt) (aigateway.Response, string, string, error) {
	attempts := []Provider{provider}
	if request.Provider == "" {
		for _, candidate := range r.providers {
			if candidate.ID != provider.ID && candidate.Client != nil {
				attempts = append(attempts, candidate)
			}
		}
	}
	var lastErr error
	for _, attempt := range attempts {
		// The chosen model belongs to the chosen provider: "glm-5.3-flash"
		// means nothing to Anthropic, so a fallback uses its own default.
		attemptModel := model
		if attempt.ID != provider.ID {
			attemptModel = attempt.DefaultModel
		}
		completion, err := attempt.Client.Complete(ctx, aigateway.Request{
			Product:   r.opts.Product,
			UserID:    request.UserID,
			SpaceID:   request.SpaceID,
			Purpose:   "chat-turn",
			Model:     attemptModel,
			System:    prompt.System,
			Messages:  prompt.Messages,
			MaxTokens: r.opts.MaxTokens,
		})
		if err == nil {
			return completion, attempt.ID, attemptModel, nil
		}
		lastErr = err
	}
	return aigateway.Response{}, provider.ID, model, lastErr
}

// runFastPath answers a turn a deterministic pattern already understood.
// It skips the Space context read and the model call outright, then runs the
// candidate through the same create/validate/commit path as a model's, so
// the validator, the audit record and the deep links are identical -- only
// the guess about what the user meant was made differently.
func (r *Runner) runFastPath(ctx facade.ContextWithUser, request ports.ChatTurnRequest, candidate actionspec.Semantic, started time.Time) (ports.ChatTurnResponse, error) {
	response := ports.ChatTurnResponse{
		// No provider served this turn; saying otherwise would misattribute
		// both the cost and the reply.
		Usage: ports.ChatUsage{Turns: 1, Route: RouteFastPath, ContextMS: time.Since(started).Milliseconds()},
	}
	lang := request.Language
	if lang == "" {
		lang = detectLanguage(request.Text)
	}
	actionStarted := time.Now()
	err := r.runAction(ctx, request, nil, candidate, lang, &response)
	response.Usage.ActionMS = time.Since(actionStarted).Milliseconds()
	response.Usage.DurationMS = time.Since(started).Milliseconds()
	return response, err
}

// openDraft is an action from earlier in the conversation that still needs
// input; the user's next message is most likely the answer.
type openDraft struct {
	ActionID string
	Semantic actionspec.Semantic
	Question string
}

// loadHistory returns the prior conversation messages (excluding the one
// just sent, which the facade already stored) and the open draft, if any.
func (r *Runner) loadHistory(ctx facade.ContextWithUser, request ports.ChatTurnRequest) ([]dto4sneatai.ChatMessage, *openDraft) {
	if request.ConversationID == "" {
		return nil, nil
	}
	conv, err := r.protocol.GetConversation(ctx, dto4sneatai.GetConversationRequest{
		SpaceRequest:   dto4spaceus.NewSpaceRequest(coretypes.SpaceID(request.SpaceID)),
		ConversationID: request.ConversationID,
	})
	if err != nil {
		return nil, nil
	}
	messages := conv.Messages
	// The facade persists the current user message before calling the runner.
	if n := len(messages); n > 0 && messages[n-1].Role == string(dbo4sneatai.RoleUser) && messages[n-1].Text == request.Text {
		messages = messages[:n-1]
	}
	if len(messages) > r.opts.HistoryTurns {
		messages = messages[len(messages)-r.opts.HistoryTurns:]
	}
	var draft *openDraft
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role != string(dbo4sneatai.RoleAssistant) || len(m.ActionIDs) == 0 {
			continue
		}
		actionID := m.ActionIDs[len(m.ActionIDs)-1]
		v, err := r.protocol.ValidateAction(ctx, dto4sneatai.ValidateActionRequest{
			SpaceRequest: dto4spaceus.NewSpaceRequest(coretypes.SpaceID(request.SpaceID)),
			ActionID:     actionID,
			Language:     request.Language,
		})
		if err == nil && v.Status == dbo4sneatai.StatusNeedsInput {
			draft = &openDraft{ActionID: actionID, Semantic: v.Semantic, Question: m.Text}
		}
		break
	}
	return messages, draft
}

// runAction creates or patches the draft with the model's candidate, then
// commits when the validator allows it or replies with its question.
func (r *Runner) runAction(ctx facade.ContextWithUser, request ports.ChatTurnRequest, draft *openDraft, candidate actionspec.Semantic, lang string, response *ports.ChatTurnResponse) error {
	spaceReq := dto4spaceus.NewSpaceRequest(coretypes.SpaceID(request.SpaceID))
	var action dto4sneatai.ActionResponse
	var err error
	if draft != nil && (candidate.Kind == "" || candidate.Kind == draft.Semantic.Kind) {
		action, err = r.protocol.PatchAction(ctx, dto4sneatai.PatchActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: spaceReq, ActionID: draft.ActionID},
			Utterance:     request.Text,
			Language:      lang,
			Patch:         candidate,
		})
		if err != nil {
			return fmt.Errorf("patch action: %w", err)
		}
	} else {
		action, err = r.protocol.CreateAction(ctx, dto4sneatai.CreateActionRequest{
			SpaceRequest: spaceReq,
			Utterance:    request.Text,
			Language:     lang,
			Conversation: request.ConversationID,
			Semantic:     candidate,
		})
		if err != nil {
			return fmt.Errorf("create action: %w", err)
		}
	}
	response.ActionIDs = append(response.ActionIDs, action.ActionID)
	response.ToolCalls = append(response.ToolCalls, ports.ToolCallSummary{Name: "action", Summary: string(action.Status)})
	if !action.Validation.CanCommit {
		response.Reply = questionText(action.Validation.Questions, lang)
		return nil
	}
	commit, err := r.protocol.CommitAction(ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: spaceReq, ActionID: action.ActionID},
		Language:      lang,
		Utterance:     request.Text,
		Conversation:  request.ConversationID,
	})
	if err != nil {
		if errors.Is(err, ports.ErrOccurrenceEditsPaused) {
			response.Reply = i18n4sneatai.T(i18n4sneatai.Pick(lang, "", ""), i18n4sneatai.KeyOccurrenceEditsPaused)
			return nil
		}
		return fmt.Errorf("commit action: %w", err)
	}
	response.Links = append(response.Links, commit.Result.Links...)
	response.Reply = commit.Reply
	if response.Reply == "" {
		response.Reply = commit.Result.Summary
	}
	if response.Reply == "" {
		response.Reply = doneText(lang)
	}
	if len(commit.Result.Links) > 0 {
		response.Reply += "\n" + strings.Join(commit.Result.Links, "\n")
	}
	return nil
}

// runQuery answers "what do I need to buy…" style questions from the
// protocol's query endpoint, rendered deterministically.
func (r *Runner) runQuery(ctx facade.ContextWithUser, spaceReq dto4spaceus.SpaceRequest, q queryOutput, lang string, names map[string]string, response *ports.ChatTurnResponse) error {
	result, err := r.protocol.Query(ctx, dto4sneatai.QueryRequest{
		SpaceRequest: spaceReq,
		Contacts:     q.Contacts,
		Before:       q.Before,
		ListID:       q.ListID,
	})
	if err != nil {
		return fmt.Errorf("query: %w", err)
	}
	response.ToolCalls = append(response.ToolCalls, ports.ToolCallSummary{Name: "query", Summary: fmt.Sprintf("%d items, %d happenings", len(result.Items), len(result.Happenings))})
	response.Reply = renderQuery(result, lang, names)
	for _, item := range result.Items {
		if item.Link != "" && !contains(response.Links, item.Link) {
			response.Links = append(response.Links, item.Link)
		}
	}
	for _, h := range result.Happenings {
		if h.Link != "" && !contains(response.Links, h.Link) {
			response.Links = append(response.Links, h.Link)
		}
	}
	return nil
}

// contactNames maps contact ids to display names from the Space context.
func contactNames(sc dto4sneatai.ContextResponse) map[string]string {
	names := make(map[string]string, len(sc.Contacts)+1)
	add := func(c ports.Contact) {
		name := c.Title
		if name == "" {
			name = strings.TrimSpace(c.First + " " + c.Last)
		}
		if name == "" {
			name = c.Nick
		}
		if name != "" {
			names[c.ID] = name
		}
	}
	for _, c := range sc.Contacts {
		add(c)
	}
	if sc.Me != nil {
		add(*sc.Me)
	}
	return names
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
