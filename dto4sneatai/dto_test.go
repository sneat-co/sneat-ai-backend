package dto4sneatai

import (
	"testing"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
)

func TestCreateActionRequestValidate(t *testing.T) {
	// Missing SpaceID
	req := CreateActionRequest{}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for missing SpaceID")
	}

	// Missing Semantic.Kind
	req.SpaceRequest = dto4spaceus.NewSpaceRequest("sp1")
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for missing semantic kind")
	}

	// Unknown Semantic.Kind
	req.Semantic.Kind = "unknown_kind"
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for unknown semantic kind")
	}

	// Valid
	req.Semantic.Kind = actionspec.KindBuy
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error for valid request: %v", err)
	}
}

func TestActionRequestAndPatchValidate(t *testing.T) {
	// Missing SpaceID
	req := ActionRequest{ActionID: "act_12345678"}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for missing SpaceID")
	}

	// Invalid ActionID
	req.SpaceRequest = dto4spaceus.NewSpaceRequest("sp1")
	req.ActionID = "invalid_id"
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for invalid ActionID prefix")
	}
	req.ActionID = "act_"
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for short ActionID")
	}

	// Valid ActionRequest
	req.ActionID = "act_12345678"
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// PatchActionRequest
	patch := PatchActionRequest{ActionRequest: req}
	if err := patch.Validate(); err != nil {
		t.Fatalf("unexpected error for valid patch: %v", err)
	}
	patchBad := PatchActionRequest{ActionRequest: ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest("sp1"), ActionID: "bad"}}
	if err := patchBad.Validate(); err == nil {
		t.Fatal("expected error for bad patch action request")
	}
}

func TestValidateActionRequestValidate(t *testing.T) {
	// Missing SpaceID
	vReq := ValidateActionRequest{}
	if err := vReq.Validate(); err == nil {
		t.Fatal("expected error for missing SpaceID")
	}

	vReq.SpaceRequest = dto4spaceus.NewSpaceRequest("sp1")
	// Semantic is nil -> validates ActionID
	vReq.ActionID = "invalid"
	if err := vReq.Validate(); err == nil {
		t.Fatal("expected error for invalid ActionID when Semantic is nil")
	}
	vReq.ActionID = "act_12345678"
	if err := vReq.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Semantic is non-nil with invalid ActionID
	sem := &actionspec.Semantic{Kind: actionspec.KindBuy}
	vReq.Semantic = sem
	vReq.ActionID = "bad"
	if err := vReq.Validate(); err == nil {
		t.Fatal("expected error for invalid ActionID with Semantic")
	}

	// Semantic is non-nil with valid ActionID
	vReq.ActionID = "act_12345678"
	if err := vReq.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Semantic without ActionID
	vReq.ActionID = ""
	if err := vReq.Validate(); err != nil {
		t.Fatalf("unexpected error without ActionID: %v", err)
	}

	// Semantic with unknown Kind
	vReq.Semantic = &actionspec.Semantic{Kind: "invalid"}
	if err := vReq.Validate(); err == nil {
		t.Fatal("expected error for invalid Semantic kind")
	}
}

func TestCommitActionRequestValidate(t *testing.T) {
	// Missing SpaceID
	req := CommitActionRequest{ActionRequest: ActionRequest{ActionID: "act_12345678"}}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for missing SpaceID")
	}

	req.SpaceRequest = dto4spaceus.NewSpaceRequest("sp1")
	// Valid without Semantic
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error without semantic: %v", err)
	}

	// With invalid Semantic Kind
	req.Semantic = &actionspec.Semantic{Kind: "bad"}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for bad semantic kind")
	}

	// With valid Semantic Kind
	req.Semantic = &actionspec.Semantic{Kind: actionspec.KindSchedule}
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error with valid semantic: %v", err)
	}
}

func TestQueryRequestValidate(t *testing.T) {
	q := QueryRequest{}
	if err := q.Validate(); err == nil {
		t.Fatal("expected error for missing SpaceID")
	}
	q.SpaceRequest = dto4spaceus.NewSpaceRequest("sp1")
	if err := q.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestChatSendRequestValidate(t *testing.T) {
	c := ChatSendRequest{Text: "hello"}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for missing SpaceID")
	}
	c.SpaceRequest = dto4spaceus.NewSpaceRequest("sp1")
	c.Text = "   "
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for blank text")
	}
	c.Text = "hello"
	if err := c.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestGetConversationRequestValidate(t *testing.T) {
	g := GetConversationRequest{ConversationID: "conv_1"}
	if err := g.Validate(); err == nil {
		t.Fatal("expected error for missing SpaceID")
	}
	g.SpaceRequest = dto4spaceus.NewSpaceRequest("sp1")
	g.ConversationID = "   "
	if err := g.Validate(); err == nil {
		t.Fatal("expected error for blank conversationID")
	}
	g.ConversationID = "conv_1"
	if err := g.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
