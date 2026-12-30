// Package api4sneatai exposes the Action Protocol over HTTP under
// /v0/sneatai/*. Every mutation is authenticated with the caller's Firebase
// token and authorised by Space membership inside the facade.
package api4sneatai

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/facade4sneatai"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/apicore"
	"github.com/sneat-co/sneat-go-core/apicore/verify"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/extension"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/httpserver"
)

// Routes of the Action Protocol (relative to the API host).
const (
	PathActionCreate   = "/v0/sneatai/action_create"
	PathActionPatch    = "/v0/sneatai/action_patch"
	PathActionGet      = "/v0/sneatai/action_get"
	PathActionValidate = "/v0/sneatai/action_validate"
	PathActionCommit   = "/v0/sneatai/action_commit"
	PathActionCancel   = "/v0/sneatai/action_cancel"
	PathContext        = "/v0/sneatai/context"
	PathQuery          = "/v0/sneatai/query"
	PathSchema         = "/v0/sneatai/schema"
	PathChatSend       = "/v0/sneatai/chat_send"
	PathConversation   = "/v0/sneatai/conversation"
	PathChatOptions    = "/v0/sneatai/chat_options"
)

// RegisterHttpRoutes registers the routes on handle.
func RegisterHttpRoutes(handle extension.HTTPHandleFunc, f *facade4sneatai.Facade) {
	h := handlers{f: f}
	handle(http.MethodPost, PathActionCreate, h.create)
	handle(http.MethodPost, PathActionPatch, h.patch)
	handle(http.MethodGet, PathActionGet, h.get)
	handle(http.MethodPost, PathActionValidate, h.validate)
	handle(http.MethodPost, PathActionCommit, h.commit)
	handle(http.MethodPost, PathActionCancel, h.cancel)
	handle(http.MethodGet, PathContext, h.context)
	handle(http.MethodPost, PathQuery, h.query)
	handle(http.MethodGet, PathSchema, h.schema)
	handle(http.MethodPost, PathChatSend, h.chatSend)
	handle(http.MethodGet, PathConversation, h.conversation)
	handle(http.MethodGet, PathChatOptions, h.chatOptions)
}

type handlers struct {
	f *facade4sneatai.Facade
}

func (h handlers) create(w http.ResponseWriter, r *http.Request) {
	var request dto4sneatai.CreateActionRequest
	apicore.HandleAuthenticatedRequestWithBody(w, r, &request, verify.DefaultJsonWithAuthRequired, http.StatusCreated,
		func(ctx facade.ContextWithUser) (any, error) {
			return h.f.CreateAction(ctx, request)
		})
}

func (h handlers) patch(w http.ResponseWriter, r *http.Request) {
	var request dto4sneatai.PatchActionRequest
	apicore.HandleAuthenticatedRequestWithBody(w, r, &request, verify.DefaultJsonWithAuthRequired, http.StatusOK,
		func(ctx facade.ContextWithUser) (any, error) {
			return h.f.PatchAction(ctx, request)
		})
}

func (h handlers) get(w http.ResponseWriter, r *http.Request) {
	ctx, err := apicore.VerifyRequestAndCreateUserContext(w, r, verify.NoContentAuthRequired)
	if err != nil {
		return
	}
	q := r.URL.Query()
	request := dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(coretypes.SpaceID(q.Get("spaceID"))), ActionID: q.Get("actionID")}
	response, err := h.f.GetAction(ctx, request)
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, response)
}

func (h handlers) validate(w http.ResponseWriter, r *http.Request) {
	var request dto4sneatai.ValidateActionRequest
	apicore.HandleAuthenticatedRequestWithBody(w, r, &request, verify.DefaultJsonWithAuthRequired, http.StatusOK,
		func(ctx facade.ContextWithUser) (any, error) {
			return h.f.ValidateAction(ctx, request)
		})
}

// retryAfterSeconds is the Retry-After delay returned with HTTP 503 when
// Calendar occurrence edits are temporarily paused.
const retryAfterSeconds = "30"

func (h handlers) commit(w http.ResponseWriter, r *http.Request) {
	var request dto4sneatai.CommitActionRequest
	ctxWithUser, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	response, err := h.f.CommitAction(ctxWithUser, request)
	if errors.Is(err, facade4sneatai.ErrOccurrenceEditsPaused) {
		log.Printf("action_commit refused: %v", err)
		writeServiceUnavailable(w, r, "action_commit", facade4sneatai.ErrOccurrenceEditsPaused)
		return
	}
	apicore.ReturnJSON(ctxWithUser, w, r, http.StatusOK, err, response)
}

func writeServiceUnavailable(w http.ResponseWriter, r *http.Request, from string, err error) {
	httpserver.AccessControlAllowOrigin(w, r)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", retryAfterSeconds)
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"from":    from,
			"message": err.Error(),
		},
	})
}

func (h handlers) cancel(w http.ResponseWriter, r *http.Request) {
	var request dto4sneatai.ActionRequest
	apicore.HandleAuthenticatedRequestWithBody(w, r, &request, verify.DefaultJsonWithAuthRequired, http.StatusOK,
		func(ctx facade.ContextWithUser) (any, error) {
			return h.f.CancelAction(ctx, request)
		})
}

func (h handlers) context(w http.ResponseWriter, r *http.Request) {
	ctx, err := apicore.VerifyRequestAndCreateUserContext(w, r, verify.NoContentAuthRequired)
	if err != nil {
		return
	}
	request := dto4spaceus.NewSpaceRequest(coretypes.SpaceID(r.URL.Query().Get("spaceID")))
	response, err := h.f.Context(ctx, request)
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, response)
}

func (h handlers) query(w http.ResponseWriter, r *http.Request) {
	var request dto4sneatai.QueryRequest
	apicore.HandleAuthenticatedRequestWithBody(w, r, &request, verify.DefaultJsonWithAuthRequired, http.StatusOK,
		func(ctx facade.ContextWithUser) (any, error) {
			return h.f.Query(ctx, request)
		})
}

func (h handlers) schema(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, h.f.Schema(ctx))
}

// chatOptions handles GET chat_options: the providers/models a signed-in
// caller may pick for chat_send.
func (h handlers) chatOptions(w http.ResponseWriter, r *http.Request) {
	ctx, err := apicore.VerifyRequestAndCreateUserContext(w, r, verify.NoContentAuthRequired)
	if err != nil {
		return
	}
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, nil, h.f.ChatOptions(ctx))
}

// chatSend handles POST chat_send. It reads the raw Authorization header
// (there is no apicore helper for it) and attaches it to the facade context
// so a ChatRunner can act as the same caller.
func (h handlers) chatSend(w http.ResponseWriter, r *http.Request) {
	var request dto4sneatai.ChatSendRequest
	ctxWithUser, err := apicore.VerifyAuthenticatedRequestAndDecodeBody(w, r, verify.DefaultJsonWithAuthRequired, &request)
	if err != nil {
		return
	}
	ctxWithUser = facade4sneatai.WithAuthToken(ctxWithUser, r.Header.Get("Authorization"))
	response, err := h.f.SendMessage(ctxWithUser, request)
	apicore.ReturnJSON(ctxWithUser, w, r, http.StatusOK, err, response)
}

func (h handlers) conversation(w http.ResponseWriter, r *http.Request) {
	ctx, err := apicore.VerifyRequestAndCreateUserContext(w, r, verify.NoContentAuthRequired)
	if err != nil {
		return
	}
	q := r.URL.Query()
	request := dto4sneatai.GetConversationRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(coretypes.SpaceID(q.Get("spaceID"))), ConversationID: q.Get("conversationID")}
	response, err := h.f.GetConversation(ctx, request)
	apicore.ReturnJSON(ctx, w, r, http.StatusOK, err, response)
}
