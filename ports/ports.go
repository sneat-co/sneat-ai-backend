// Package ports declares the value-only interfaces through which the Sneat.ai
// backend reads Space context and commits domain mutations. Adapters live in
// the composition root (sneat-go) and call the owning extensions' facades;
// this module never imports another extension's implementation.
package ports

import (
	"context"
	"time"
)

// Contact is the presentation-safe view of a contact brief.
type Contact struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"` // person|company|location|animal
	Title    string   `json:"title,omitempty"`
	First    string   `json:"first,omitempty"`
	Last     string   `json:"last,omitempty"`
	Nick     string   `json:"nick,omitempty"`
	Full     string   `json:"full,omitempty"`
	Gender   string   `json:"gender,omitempty"`
	DoB      string   `json:"dob,omitempty"` // YYYY-MM-DD
	AgeGroup string   `json:"ageGroup,omitempty"`
	UserID   string   `json:"userID,omitempty"` // set when the contact is a Space member
	Roles    []string `json:"roles,omitempty"`
	// RelatedAs is the legacy relationship label of this contact relative to
	// the Space (e.g. "child", "parent").
	RelatedAs string `json:"relatedAs,omitempty"`
}

// DisplayName returns the best human-facing name.
func (c Contact) DisplayName() string {
	switch {
	case c.First != "":
		return c.First
	case c.Nick != "":
		return c.Nick
	case c.Full != "":
		return c.Full
	}
	return c.Title
}

// Relation is one relationship edge from a contact to another contact.
type Relation struct {
	ContactID string   `json:"contactID"`
	Roles     []string `json:"roles"` // roles of the related contact towards the subject: parent, child, spouse, ...
}

// ContactsPort reads and updates contacts of a Space.
type ContactsPort interface {
	ListContacts(ctx context.Context, userID, spaceID string) ([]Contact, error)
	// RelationsOf returns the relationship edges of one contact (roles of the
	// related contacts towards it). Implementations may return nil when the
	// contact record has no linkage.
	RelationsOf(ctx context.Context, userID, spaceID, contactID string) ([]Relation, error)
	// SetDateOfBirth sets the contact's dob (YYYY-MM-DD).
	SetDateOfBirth(ctx context.Context, userID, spaceID, contactID, dob string) error
}

// ListBrief summarises a list of a Space.
type ListBrief struct {
	ID    string `json:"id"` // "buy!groceries"
	Type  string `json:"type"`
	Title string `json:"title"`
	Count int    `json:"count,omitempty"`
}

// ListItem is the presentation-safe view of a list item.
type ListItem struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Done     bool    `json:"done,omitempty"`
	Quantity float64 `json:"quantity,omitempty"`
	Unit     string  `json:"unit,omitempty"`
}

// List is a list with its items.
type List struct {
	ListBrief
	Items []ListItem `json:"items"`
}

// ListItemInput is an item to add.
type ListItemInput struct {
	Title    string
	Quantity float64
	Unit     string
}

// ListsPort reads and mutates Listus lists.
type ListsPort interface {
	ListLists(ctx context.Context, userID, spaceID string) ([]ListBrief, error)
	// GetList returns (nil, nil) when the list does not exist yet.
	GetList(ctx context.Context, userID, spaceID, listID string) (*List, error)
	AddItems(ctx context.Context, userID, spaceID, listID string, items []ListItemInput) ([]ListItem, error)
	// DeleteItems removes the named items from the list and returns the ones
	// actually removed. An empty itemIDs is a no-op, not an error.
	DeleteItems(ctx context.Context, userID, spaceID, listID string, itemIDs []string) ([]ListItem, error)
}

// Slot mirrors a Calendarius slot in value form.
type Slot struct {
	ID              string   `json:"id"`
	Repeats         string   `json:"repeats"` // once|weekly
	Weekdays        []string `json:"weekdays,omitempty"`
	Date            string   `json:"date,omitempty"` // for once
	Start           string   `json:"start"`          // HH:MM
	End             string   `json:"end,omitempty"`  // HH:MM
	DurationMinutes int      `json:"durationMinutes,omitempty"`
}

// Happening is the presentation-safe view of a happening.
type Happening struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"` // single|recurring
	Kind       string   `json:"kind,omitempty"`
	Title      string   `json:"title"`
	Status     string   `json:"status,omitempty"`
	Slots      []Slot   `json:"slots"`
	ContactIDs []string `json:"contactIDs,omitempty"`
}

// HappeningInput describes a happening to create.
type HappeningInput struct {
	Type       string // single|recurring
	Kind       string
	Title      string
	Slots      []Slot
	ContactIDs []string
	TimeZone   string
}

// CalendarPort reads and mutates Calendarius happenings.
type CalendarPort interface {
	ListHappenings(ctx context.Context, userID, spaceID string) ([]Happening, error)
	CreateHappening(ctx context.Context, userID, spaceID string, input HappeningInput) (happeningID string, err error)
	// UpdateSlot permanently changes one slot of a happening.
	UpdateSlot(ctx context.Context, userID, spaceID, happeningID string, slot Slot) error
	// AdjustOccurrence cancels or moves ONE occurrence (date) of a slot.
	AdjustOccurrence(ctx context.Context, userID, spaceID, happeningID, slotID, date string, cancel bool, newStart string) error
}

// ErrOccurrenceEditsPaused is returned when Calendar occurrence edits are
// temporarily paused by the host and a commit would call AdjustOccurrence.
// Callers should treat this error as retryable (HTTP 503 with Retry-After).
var ErrOccurrenceEditsPaused = &retryableError{msg: "calendar occurrence edits are temporarily paused; please retry shortly"}

type retryableError struct{ msg string }

func (e *retryableError) Error() string   { return e.msg }
func (e *retryableError) Retryable() bool { return true }

// Ports bundles every dependency the facade needs.
type Ports struct {
	Contacts ContactsPort
	Lists    ListsPort
	Calendar CalendarPort
	// Now is the clock; defaults to time.Now.
	Now func() time.Time
	// OccurrenceEditsPaused, when true, refuses schedule commits that would
	// call Calendar.AdjustOccurrence before any write or claim is made.
	// Defaults to false; set by the host (never read from env by this library).
	OccurrenceEditsPaused bool
}

// ToolCallSummary is a presentation-safe record of one tool invocation a
// ChatRunner made while producing a turn's reply (e.g. a `sneat action
// commit`). It is audit/telemetry only; the runner is responsible for
// actually performing whatever the tool call did.
type ToolCallSummary struct {
	Name    string `json:"name"`
	Summary string `json:"summary,omitempty"`
}

// ChatUsage is the accounting a ChatRunner reports for one turn.
//
// The phase timings answer the only question a slow turn raises: was it the
// model or was it us. They sum to a little less than DurationMS -- the
// remainder is parsing and assembling the reply.
type ChatUsage struct {
	Turns        int   `json:"turns"`
	CostMicroUSD int64 `json:"costMicroUSD"`
	DurationMS   int64 `json:"durationMS"`
	// ContextMS is the Space context and conversation history read, before
	// the prompt is assembled.
	ContextMS int64 `json:"contextMS,omitempty"`
	// ModelMS is the single provider completion call.
	ModelMS int64 `json:"modelMS,omitempty"`
	// ActionMS is everything the model's output triggers: create or patch,
	// validate, and commit through the domain facades.
	ActionMS int64 `json:"actionMS,omitempty"`
	// InputTokens and OutputTokens are what the provider metered for the
	// completion; both are zero when no model was called.
	InputTokens  int64 `json:"inputTokens,omitempty"`
	OutputTokens int64 `json:"outputTokens,omitempty"`
	// Route is how the turn was answered: "model", or "fastpath" when a
	// deterministic pattern matched and no model was called at all.
	Route string `json:"route,omitempty"`
}

// ChatTurnRequest is one user message a ChatRunner must reply to on behalf
// of a Space member. Token and APIBaseURL let the runner act through the
// Action Protocol (or any other Sneat API) as the caller, exactly like the
// `sneat` CLI does.
type ChatTurnRequest struct {
	UserID         string
	SpaceID        string
	ConversationID string
	Text           string
	Language       string
	// Token is the caller's bearer credential (e.g. "Bearer dev:u1" or a
	// Firebase ID token), passed through verbatim so the runner can act as
	// the same user.
	Token string
	// APIBaseURL is the Sneat API host the runner should call (e.g.
	// http://127.0.0.1:4310/v0/ or https://api.sneat.cloud/v0/).
	APIBaseURL string
	// Provider and Model select which AI provider/model answers this turn;
	// empty means the runner's default. See ChatCatalog for what is offered.
	Provider string
	Model    string
}

// ChatModel is one selectable model of a provider.
type ChatModel struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

// ChatProvider is one selectable AI provider with its models.
type ChatProvider struct {
	ID           string      `json:"id"`
	Title        string      `json:"title,omitempty"`
	Models       []ChatModel `json:"models,omitempty"`
	DefaultModel string      `json:"defaultModel,omitempty"`
}

// ChatCatalog is implemented by runners that let the caller choose the
// provider and model per turn (ChatTurnRequest.Provider/Model).
type ChatCatalog interface {
	ChatProviders() []ChatProvider
}

// ChatTurnResponse is what a ChatRunner produced for one turn.
type ChatTurnResponse struct {
	Reply     string            `json:"reply"`
	Provider  string            `json:"provider,omitempty"`
	Model     string            `json:"model,omitempty"`
	ActionIDs []string          `json:"actionIDs,omitempty"`
	Links     []string          `json:"links,omitempty"`
	ToolCalls []ToolCallSummary `json:"toolCalls,omitempty"`
	Usage     ChatUsage         `json:"usage"`
}

// ChatRunner runs one AI turn of a chat conversation and returns the
// assistant's reply. Implementations live in the backend module itself
// (chatrunner/*) — they are not extension logic, but they are not a domain
// port either: a runner does not read or mutate Space data directly, it
// acts through the Action Protocol (or another Sneat API) as the caller.
type ChatRunner interface {
	RunTurn(ctx context.Context, request ChatTurnRequest) (ChatTurnResponse, error)
}
