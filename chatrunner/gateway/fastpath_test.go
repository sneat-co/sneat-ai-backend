package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/semlint"
)

func TestFastPathMatchesOnlyTheUnambiguous(t *testing.T) {
	for _, text := range []string{"buy milk", "Buy Milk", "  buy   milk  ", "BUY bread"} {
		s := fastPath(text)
		if s == nil || s.Kind != actionspec.KindBuy || len(s.Operations) != 1 || len(s.Operations[0].Objects) != 1 {
			t.Fatalf("%q did not fast-path a buy: %+v", text, s)
		}
	}
	// The object keeps the user's own capitalisation, not the matcher's.
	if got := fastPath("buy Nutella").Operations[0].Objects[0].Text; got != "Nutella" {
		t.Fatalf("object = %q, want the user's own word", got)
	}
	for _, text := range []string{"clear groceries", "Clear Groceries", " clear  groceries "} {
		s := fastPath(text)
		if s == nil || s.Kind != actionspec.KindClear || len(s.Operations) != 1 {
			t.Fatalf("%q did not fast-path a clear: %+v", text, s)
		}
		if len(s.Operations[0].Objects) != 0 || s.Operations[0].ListID != "" {
			t.Fatalf("clear must leave the list to the validator's default: %+v", s.Operations[0])
		}
	}
	// Everything with structure the pattern cannot represent must reach the
	// model rather than be guessed at.
	for _, text := range []string{
		"buy milk and bread", "buy milk for Alice", "buy milk 3l", "buy milk by Friday",
		"buy", "buy me a coffee please", "купить молоко", "clear groceries and toys",
		"clear the milk off groceries", "clear my calendar", "what do I need to buy?",
	} {
		if s := fastPath(text); s != nil {
			t.Fatalf("%q was fast-pathed as %+v; it must go to the model", text, s)
		}
	}
}

// The whole point is that no provider is called at all, and that the reply is
// still produced by the ordinary create/validate/commit path.
func TestRunTurnFastPathSkipsTheModel(t *testing.T) {
	p := &fakeProtocol{
		create: dto4sneatai.ActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusValidated, Validation: semlint.Validation{CanCommit: true}},
		commit: dto4sneatai.CommitActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusCommitted, Reply: "Added milk to Groceries", Result: dbo4sneatai.CommitResult{Links: []string{"https://sneat.app/l/1"}}},
	}
	client := &fakeClient{text: `{"reply":"never asked"}`}
	got, err := newRunner(client, p).RunTurn(context.Background(), turn("buy milk"))
	if err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 0 {
		t.Fatalf("the model was called %d time(s) for a fast-path turn", len(client.requests))
	}
	if len(p.created) != 1 || p.created[0].Semantic.Kind != actionspec.KindBuy || p.created[0].Semantic.Operations[0].Objects[0].Text != "milk" {
		t.Fatalf("create: %+v", p.created)
	}
	if len(p.committed) != 1 {
		t.Fatalf("commit: %+v", p.committed)
	}
	if !strings.HasPrefix(got.Reply, "Added milk to Groceries") {
		t.Fatalf("reply: %q", got.Reply)
	}
	if got.Usage.Route != RouteFastPath || got.Usage.ModelMS != 0 || got.Usage.CostMicroUSD != 0 {
		t.Fatalf("usage must record a free, model-less turn: %+v", got.Usage)
	}
	if got.Provider != "" || got.Model != "" {
		t.Fatalf("no provider served this turn, but got %q/%q", got.Provider, got.Model)
	}
}

// "buy milk" means something else when it is the answer to a pending
// question, so an open draft disables the shortcut entirely.
func TestRunTurnFastPathDefersToAnOpenDraft(t *testing.T) {
	p := &fakeProtocol{
		conversation: dto4sneatai.GetConversationResponse{Messages: []dto4sneatai.ChatMessage{
			{Role: string(dbo4sneatai.RoleUser), Text: "Dentist on Friday"},
			{Role: string(dbo4sneatai.RoleAssistant), Text: "What time?", ActionIDs: []string{"act_1"}},
		}},
		validate: dto4sneatai.ActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusNeedsInput},
		patch:    dto4sneatai.ActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusNeedsInput, Validation: semlint.Validation{Questions: []semlint.Question{{Text: "What time?", Blocking: true}}}},
	}
	client := &fakeClient{text: `{"semantic":{"schedule":{"slots":[{"time":"16:30"}]}},"language":"en"}`}
	req := turn("buy milk")
	req.ConversationID = "conv1"
	got, err := newRunner(client, p).RunTurn(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 1 {
		t.Fatalf("an open draft must send the turn to the model, got %d call(s)", len(client.requests))
	}
	if got.Usage.Route != RouteModel {
		t.Fatalf("route = %q", got.Usage.Route)
	}
}
