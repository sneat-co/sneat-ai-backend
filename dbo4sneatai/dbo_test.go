package dbo4sneatai

import (
	"testing"
	"time"
)

func TestActionDbo_Comprehensive(t *testing.T) {
	now := time.Now()
	action := &ActionDbo{}

	// Missing status
	if err := action.Validate(); err == nil {
		t.Fatal("expected error on missing status")
	}

	// Unknown status
	action.Status = "unknown"
	if err := action.Validate(); err == nil {
		t.Fatal("expected error on unknown status")
	}

	// Valid status, missing createdBy
	action.Status = StatusDraft
	if err := action.Validate(); err == nil {
		t.Fatal("expected error on missing createdBy")
	}

	// Missing createdAt
	action.CreatedBy = "user1"
	if err := action.Validate(); err == nil {
		t.Fatal("expected error on zero createdAt")
	}

	// Valid
	action.CreatedAt = now
	if err := action.Validate(); err != nil {
		t.Fatalf("unexpected error on valid action: %v", err)
	}

	// All other valid statuses
	for _, st := range []Status{StatusNeedsInput, StatusValidated, StatusCommitting, StatusCommitted, StatusCancelled} {
		action.Status = st
		if err := action.Validate(); err != nil {
			t.Fatalf("expected valid status for %s, got: %v", st, err)
		}
	}

	// LastCommit
	action.Commits = nil
	if got := action.LastCommit(); got != nil {
		t.Fatalf("expected nil LastCommit, got %+v", got)
	}
	c1 := CommitResult{Summary: "commit 1"}
	c2 := CommitResult{Summary: "commit 2"}
	action.Commits = []CommitResult{c1, c2}
	if got := action.LastCommit(); got == nil || got.Summary != "commit 2" {
		t.Fatalf("expected last commit summary 'commit 2', got %+v", got)
	}

	// IsTerminal
	action.Status = StatusDraft
	if action.IsTerminal() {
		t.Fatal("expected non-terminal for draft")
	}
	action.Status = StatusCancelled
	if !action.IsTerminal() {
		t.Fatal("expected terminal for cancelled")
	}
}

func TestSneatAISpaceDbo_Validate(t *testing.T) {
	s := &SneatAISpaceDbo{ActionsCount: -1}
	if err := s.Validate(); err == nil {
		t.Fatal("expected error on negative ActionsCount")
	}
	s.ActionsCount = 0
	if err := s.Validate(); err != nil {
		t.Fatalf("unexpected error on 0 ActionsCount: %v", err)
	}
	s.ActionsCount = 5
	if err := s.Validate(); err != nil {
		t.Fatalf("unexpected error on 5 ActionsCount: %v", err)
	}
}

func TestConversationDbo_Validate(t *testing.T) {
	c := &ConversationDbo{}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error on zero CreatedAt")
	}
	c.CreatedAt = time.Now()
	if err := c.Validate(); err == nil {
		t.Fatal("expected error on empty CreatedBy")
	}
	c.CreatedBy = "user1"
	if err := c.Validate(); err != nil {
		t.Fatalf("unexpected error on valid ConversationDbo: %v", err)
	}
}
