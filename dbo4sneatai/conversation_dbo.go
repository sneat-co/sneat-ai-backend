package dbo4sneatai

import (
	"time"

	"github.com/strongo/validation"
)

// MessageRole distinguishes who sent a chat message.
type MessageRole string

const (
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
)

// Message is one turn of a chat conversation.
type Message struct {
	At   time.Time   `json:"at" firestore:"at"`
	Role MessageRole `json:"role" firestore:"role"`
	Text string      `json:"text" firestore:"text"`
	// ActionIDs are act_* records this message caused or references.
	ActionIDs []string `json:"actionIDs,omitempty" firestore:"actionIDs,omitempty"`
	// Provider and Model record which AI answered (assistant messages).
	Provider string `json:"provider,omitempty" firestore:"provider,omitempty"`
	Model    string `json:"model,omitempty" firestore:"model,omitempty"`
	// Links are Sneat UI deep links surfaced by this message.
	Links []string `json:"links,omitempty" firestore:"links,omitempty"`
}

// ConversationDbo is the persisted chat record. It lives under
// spaces/{spaceID}/modules/sneatai/conversations/{conversationID}.
type ConversationDbo struct {
	CreatedAt time.Time `json:"createdAt" firestore:"createdAt"`
	CreatedBy string    `json:"createdBy" firestore:"createdBy"`
	UpdatedAt time.Time `json:"updatedAt" firestore:"updatedAt"`
	Messages  []Message `json:"messages,omitempty" firestore:"messages,omitempty"`
	// Runner is the name of the ChatRunner that produced the latest reply
	// (e.g. "claude-cli").
	Runner string `json:"runner,omitempty" firestore:"runner,omitempty"`
	// LastUsage is the accounting of the latest turn.
	LastUsage *ChatUsageDbo `json:"lastUsage,omitempty" firestore:"lastUsage,omitempty"`
}

// ChatUsageDbo is the persisted form of ports.ChatUsage (dbo4sneatai does
// not import ports to avoid a dependency cycle risk; the facade converts).
type ChatUsageDbo struct {
	Turns        int   `json:"turns" firestore:"turns"`
	CostMicroUSD int64 `json:"costMicroUSD" firestore:"costMicroUSD"`
	DurationMS   int64 `json:"durationMS" firestore:"durationMS"`
}

// Validate returns an error if the record is not valid.
func (v *ConversationDbo) Validate() error {
	if v.CreatedAt.IsZero() {
		return validation.NewErrRecordIsMissingRequiredField("createdAt")
	}
	if v.CreatedBy == "" {
		return validation.NewErrRecordIsMissingRequiredField("createdBy")
	}
	return nil
}
