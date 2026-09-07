// Package dbo4sneatai defines the persisted records of the Action Protocol.
package dbo4sneatai

import (
	"errors"
	"strings"
	"time"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/semlint"
	"github.com/strongo/validation"
)

// Status is the lifecycle state of an action.
type Status string

const (
	StatusDraft      Status = "draft"
	StatusNeedsInput Status = "needs_input"
	StatusValidated  Status = "validated"
	StatusCommitting Status = "committing"
	StatusCommitted  Status = "committed"
	StatusCancelled  Status = "cancelled"
)

// Utterance is one user message that contributed to the action (audit).
type Utterance struct {
	At       time.Time `json:"at" firestore:"at"`
	Text     string    `json:"text" firestore:"text"`
	Language string    `json:"language,omitempty" firestore:"language,omitempty"`
}

// Patch is one semantic patch applied to the action (audit).
type Patch struct {
	At       time.Time           `json:"at" firestore:"at"`
	Semantic actionspec.Semantic `json:"semantic" firestore:"semantic"`
}

// EntityRef points at a domain entity created or updated by a commit.
type EntityRef struct {
	Extension  string `json:"extension" firestore:"extension"` // listus|calendarius|contactus
	Collection string `json:"collection" firestore:"collection"`
	ID         string `json:"id" firestore:"id"`
	Title      string `json:"title,omitempty" firestore:"title,omitempty"`
	// Op is created|updated|linked|unchanged.
	Op string `json:"op" firestore:"op"`
	// Link is the Sneat UI deep link to the entity.
	Link string `json:"link,omitempty" firestore:"link,omitempty"`
}

// CommitResult records what a commit did.
type CommitResult struct {
	At       time.Time   `json:"at" firestore:"at"`
	Entities []EntityRef `json:"entities" firestore:"entities"`
	Links    []string    `json:"links,omitempty" firestore:"links,omitempty"`
	Summary  string      `json:"summary,omitempty" firestore:"summary,omitempty"`
	// SemanticHash identifies the semantic candidate that was committed, so a
	// repeated commit with the same candidate returns this result unchanged.
	SemanticHash string `json:"semanticHash" firestore:"semanticHash"`
	// HappeningID is the calendar entity a schedule action owns (for amendments).
	HappeningID string `json:"happeningID,omitempty" firestore:"happeningID,omitempty"`
}

// ActionDbo is the persisted act_* record. It lives under
// spaces/{spaceID}/modules/sneatai/actions/{actionID}.
type ActionDbo struct {
	Status    Status    `json:"status" firestore:"status"`
	Kind      string    `json:"kind,omitempty" firestore:"kind,omitempty"`
	CreatedAt time.Time `json:"createdAt" firestore:"createdAt"`
	CreatedBy string    `json:"createdBy" firestore:"createdBy"`
	UpdatedAt time.Time `json:"updatedAt" firestore:"updatedAt"`
	// Language is the response language chosen for this action.
	Language string `json:"language,omitempty" firestore:"language,omitempty"`
	// Conversation is an optional transport reference (chat/session id).
	Conversation string      `json:"conversation,omitempty" firestore:"conversation,omitempty"`
	Utterances   []Utterance `json:"utterances,omitempty" firestore:"utterances,omitempty"`
	Patches      []Patch     `json:"patches,omitempty" firestore:"patches,omitempty"`
	// Semantic is the current merged candidate (with resolved values).
	Semantic actionspec.Semantic `json:"semantic" firestore:"semantic"`
	// CandidateHash identifies the candidate AS RECEIVED from the agent
	// (before resolution and defaults); commits store it so a retry with the
	// same candidate is recognised.
	CandidateHash string `json:"candidateHash,omitempty" firestore:"candidateHash,omitempty"`
	// Validation is the latest validation result.
	Validation *semlint.Validation `json:"validation,omitempty" firestore:"validation,omitempty"`
	// Commits records every commit (first creation and later amendments).
	Commits []CommitResult `json:"commits,omitempty" firestore:"commits,omitempty"`
	// CommitAttemptAt guards against concurrent commits of one action.
	CommitAttemptAt *time.Time `json:"commitAttemptAt,omitempty" firestore:"commitAttemptAt,omitempty"`
}

// Validate returns an error if the record is not valid.
func (v *ActionDbo) Validate() error {
	switch v.Status {
	case StatusDraft, StatusNeedsInput, StatusValidated, StatusCommitting, StatusCommitted, StatusCancelled:
	case "":
		return validation.NewErrRecordIsMissingRequiredField("status")
	default:
		return validation.NewErrBadRecordFieldValue("status", "unknown value: "+string(v.Status))
	}
	if strings.TrimSpace(v.CreatedBy) == "" {
		return validation.NewErrRecordIsMissingRequiredField("createdBy")
	}
	if v.CreatedAt.IsZero() {
		return validation.NewErrRecordIsMissingRequiredField("createdAt")
	}
	return nil
}

// LastCommit returns the latest commit result, if any.
func (v *ActionDbo) LastCommit() *CommitResult {
	if len(v.Commits) == 0 {
		return nil
	}
	return &v.Commits[len(v.Commits)-1]
}

// IsTerminal reports whether the action can no longer be patched.
func (v *ActionDbo) IsTerminal() bool {
	return v.Status == StatusCancelled
}

// ErrActionCancelled is returned when a cancelled action is used.
var ErrActionCancelled = errors.New("action is cancelled")

// SneatAISpaceDbo is the space-module record of the Sneat.ai extension.
type SneatAISpaceDbo struct {
	ActionsCount int `json:"actionsCount,omitempty" firestore:"actionsCount,omitempty"`
}

// Validate returns an error if the record is not valid.
func (v *SneatAISpaceDbo) Validate() error {
	if v.ActionsCount < 0 {
		return validation.NewErrBadRecordFieldValue("actionsCount", "must not be negative")
	}
	return nil
}
