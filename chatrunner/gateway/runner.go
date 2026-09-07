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

// Options configure the runner.
type Options struct {
	// Model overrides the gateway's default model when set.
	Model string
	// Product is the metering attribution; defaults to "sneatai".
	Product string
	// MaxTokens caps the model's output; defaults to 1024.
	MaxTokens int
	// HistoryTurns is how many prior conversation messages are shown to the
	// model; defaults to 12.
	HistoryTurns int
}

// Runner implements ports.ChatRunner over an aigateway.Client.
type Runner struct {
	client   aigateway.Client
	protocol Protocol
	opts     Options
}

// ErrNotBound is returned when RunTurn is called before BindProtocol.
var ErrNotBound = errors.New("gateway chat runner: protocol not bound")

// ErrNoClient is returned when the runner was built without a gateway client.
var ErrNoClient = errors.New("gateway chat runner: no AI gateway client")

var _ ports.ChatRunner = (*Runner)(nil)

// New builds a runner over client. The facade is attached later with
// BindProtocol because the facade itself is built with the runner.
func New(client aigateway.Client, opts Options) *Runner {
	if opts.Product == "" {
		opts.Product = "sneatai"
	}
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = 1024
	}
	if opts.HistoryTurns <= 0 {
		opts.HistoryTurns = 12
	}
	return &Runner{client: client, opts: opts}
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
	if r.client == nil {
		return response, ErrNoClient
	}
	started := time.Now()
	userCtx := facade.NewContextWithUserID(ctx, request.UserID)
	spaceReq := dto4spaceus.NewSpaceRequest(coretypes.SpaceID(request.SpaceID))

	sc, err := r.protocol.Context(userCtx, spaceReq)
	if err != nil {
		return response, fmt.Errorf("load context: %w", err)
	}
	history, draft := r.loadHistory(userCtx, request)

	prompt := buildPrompt(sc, request, history, draft)
	completion, err := r.client.Complete(ctx, aigateway.Request{
		Product:   r.opts.Product,
		UserID:    request.UserID,
		SpaceID:   request.SpaceID,
		Purpose:   "chat-turn",
		Model:     r.opts.Model,
		System:    prompt.System,
		Messages:  prompt.Messages,
		MaxTokens: r.opts.MaxTokens,
	})
	response.Usage = ports.ChatUsage{Turns: 1, CostMicroUSD: completion.CostMicroUSD}
	if err != nil {
		return response, fmt.Errorf("model call: %w", err)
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
	switch {
	case out.Semantic != nil:
		err = r.runAction(userCtx, request, draft, *out.Semantic, lang, &response)
	case out.Query != nil:
		err = r.runQuery(userCtx, spaceReq, *out.Query, lang, &response)
	default:
		response.Reply = out.Reply
	}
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
func (r *Runner) runQuery(ctx facade.ContextWithUser, spaceReq dto4spaceus.SpaceRequest, q queryOutput, lang string, response *ports.ChatTurnResponse) error {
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
	response.Reply = renderQuery(result, lang)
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

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
