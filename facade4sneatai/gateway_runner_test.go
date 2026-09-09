package facade4sneatai

import (
	"context"
	"strings"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/chatrunner/gateway"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/semlint"
	"github.com/sneat-co/sneat-core-modules/aigateway"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
)

// scriptedClient answers each Complete call with the next scripted text.
type scriptedClient struct {
	texts    []string
	requests []aigateway.Request
}

func (c *scriptedClient) Complete(_ context.Context, req aigateway.Request) (aigateway.Response, error) {
	c.requests = append(c.requests, req)
	text := c.texts[0]
	if len(c.texts) > 1 {
		c.texts = c.texts[1:]
	}
	return aigateway.Response{Text: text, Model: "scripted", CostMicroUSD: 7}, nil
}

// TestGatewayRunner_EndToEnd drives chat_send through the real facade with
// the in-process gateway runner and a scripted model: a purchase commits on
// the first turn, an appointment asks and then commits after the answer.
func TestGatewayRunner_EndToEnd(t *testing.T) {
	client := &scriptedClient{texts: []string{
		`{"semantic":{"kind":"buy","operations":[{"objects":[{"text":"shoes","language":"en"}]}]},"language":"en"}`,
		`{"semantic":{"kind":"schedule","schedule":{"activity":{"text":"dentist","language":"en"},"slots":[{"weekday":"fr"}]}},"language":"en"}`,
		`{"semantic":{"schedule":{"contacts":[{"mention":"Vasilisa"}],"slots":[{"weekday":"fr","time":"16:30","repeats":"once"}]}},"language":"en"}`,
	}}
	runner := gateway.New(client, gateway.Options{})
	ctx, f := setupChat(t, runner)
	runner.BindProtocol(f)
	space := dto4spaceus.NewSpaceRequest(spaceID)

	// Turn 1: a purchase, complete enough to commit.
	resp, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: space, Text: "Buy shoes for Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.ActionIDs) != 1 || len(resp.Links) == 0 || resp.Reply == "" {
		t.Fatalf("turn 1: %+v", resp)
	}
	action, err := f.GetAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: space, ActionID: resp.ActionIDs[0]})
	if err != nil || action.Status != dbo4sneatai.StatusCommitted {
		t.Fatalf("turn 1 action: %v %+v", err, action)
	}

	// Turn 2: an appointment without time asks the validator's question.
	resp2, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: space, ConversationID: resp.ConversationID, Text: "Dentist on Friday"})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp2.ActionIDs) != 1 || len(resp2.Links) != 0 || !strings.Contains(strings.ToLower(resp2.Reply), "time") {
		t.Fatalf("turn 2: %+v", resp2)
	}

	// Turn 3: the answer patches the open draft and commits it.
	resp3, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: space, ConversationID: resp.ConversationID, Text: "For Vasilisa at 4:30pm"})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp3.ActionIDs) != 1 || resp3.ActionIDs[0] != resp2.ActionIDs[0] || len(resp3.Links) == 0 {
		t.Fatalf("turn 3 must commit the same action: %+v", resp3)
	}
	third := client.requests[2]
	if !strings.Contains(third.System, "DRAFT (open action "+resp2.ActionIDs[0]) {
		t.Fatal("turn 3 prompt must show the open draft")
	}
	if len(third.Messages) < 2 || third.Messages[len(third.Messages)-1].Text != "For Vasilisa at 4:30pm" {
		t.Fatalf("turn 3 history: %+v", third.Messages)
	}

	opts := f.ChatOptions(ctx)
	if len(opts.Providers) != 1 || opts.Providers[0].ID != "anthropic" || opts.DefaultProvider != "anthropic" {
		t.Fatalf("chat options: %+v", opts)
	}
	if resp3.Provider != "anthropic" || resp3.Model != "scripted" {
		t.Fatalf("provider/model on response: %+v", resp3)
	}

	conv, err := f.GetConversation(ctx, dto4sneatai.GetConversationRequest{SpaceRequest: space, ConversationID: resp.ConversationID})
	if err != nil || len(conv.Messages) != 6 {
		t.Fatalf("conversation: %v %d messages", err, len(conv.Messages))
	}
}

// TestFastPathTurnsCommitWithoutAModel drives the two deterministic patterns
// end to end through the facade. The scripted client must never be reached:
// if it is, the turn silently cost a model call it did not need.
func TestFastPathTurnsCommitWithoutAModel(t *testing.T) {
	client := &scriptedClient{texts: []string{`{"reply":"the model must not be asked"}`}}
	runner := gateway.New(client, gateway.Options{})
	ctx, f := setupChat(t, runner)
	runner.BindProtocol(f)
	space := dto4spaceus.NewSpaceRequest(spaceID)

	resp, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: space, Text: "buy milk"})
	if err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 0 {
		t.Fatalf("a fast-path turn called the model %d time(s)", len(client.requests))
	}
	if resp.Usage.Route != gateway.RouteFastPath || resp.Usage.CostMicroUSD != 0 {
		t.Fatalf("usage: %+v", resp.Usage)
	}
	if len(resp.ActionIDs) != 1 || len(resp.Links) == 0 {
		t.Fatalf("buy: %+v", resp)
	}
	list := chatPorts.lists[semlint.DefaultListID]
	if list == nil || len(list.Items) != 1 || list.Items[0].Title != "milk" {
		t.Fatalf("the list should hold exactly milk: %+v", list)
	}

	cleared, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: space, ConversationID: resp.ConversationID, Text: "clear groceries"})
	if err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 0 {
		t.Fatalf("clear called the model %d time(s)", len(client.requests))
	}
	if len(chatPorts.lists[semlint.DefaultListID].Items) != 0 {
		t.Fatalf("clear left items behind: %+v", chatPorts.lists[semlint.DefaultListID].Items)
	}
	// The one irreversible action must say what it removed: the list is gone
	// from the user's view, so the reply is all they have left of it.
	if !strings.Contains(cleared.Reply, "empty") || !strings.Contains(cleared.Reply, "milk") {
		t.Fatalf("reply must name the deleted items: %q", cleared.Reply)
	}

	// Clearing an already empty list is a satisfied request, not a failure.
	again, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: space, ConversationID: resp.ConversationID, Text: "clear groceries"})
	if err != nil {
		t.Fatalf("clearing an empty list must succeed: %v", err)
	}
	if !strings.Contains(again.Reply, "already empty") {
		t.Fatalf("reply: %q", again.Reply)
	}
}
