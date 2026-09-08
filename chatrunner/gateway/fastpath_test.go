package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/semlint"
)

func TestFastPathMatchesOnlyTheUnambiguous(t *testing.T) {
	for _, text := range []string{"buy milk", "Buy Milk", "  buy   milk  ", "BUY bread", "купи молоко", "Купить хлеб"} {
		m := fastPath(text)
		if m == nil || m.Semantic.Kind != actionspec.KindBuy || len(m.Semantic.Operations) != 1 || len(m.Semantic.Operations[0].Objects) != 1 {
			t.Fatalf("%q did not fast-path a buy: %+v", text, m)
		}
		if m.ListName != "" {
			t.Fatalf("%q needs no list lookup: %+v", text, m)
		}
	}
	// The object keeps the user's own capitalisation, not the matcher's, and
	// its language is read from the word itself.
	if got := fastPath("buy Nutella").Semantic.Operations[0].Objects[0]; got.Text != "Nutella" {
		t.Fatalf("object = %q, want the user's own word", got.Text)
	}
	if got := fastPath("купи молоко").Semantic.Operations[0].Objects[0].Language; got != "ru" {
		t.Fatalf("language = %q, want ru", got)
	}

	for _, tc := range []struct {
		text     string
		quantity float64
		unit     string
	}{
		{"buy milk 3l", 3, "l"},
		{"buy milk 2 kg", 2, "kg"},
		{"buy milk 1.5L", 1.5, "L"},
		{"купи молоко 1,5 л", 1.5, "л"},
		{"buy eggs 12", 12, ""},
	} {
		object := fastPath(tc.text).Semantic.Operations[0].Objects[0]
		if object.Quantity != tc.quantity || object.Unit != tc.unit {
			t.Fatalf("%q -> quantity %v unit %q, want %v %q", tc.text, object.Quantity, object.Unit, tc.quantity, tc.unit)
		}
	}

	// The default shopping list needs no lookup; any other name does, and
	// carries no listID of its own until the Space's lists confirm one.
	for _, text := range []string{"clear groceries", "Clear Groceries", " clear  groceries ", "очисти продукты"} {
		m := fastPath(text)
		if m == nil || m.Semantic.Kind != actionspec.KindClear || m.ListName != "" {
			t.Fatalf("%q did not fast-path the default clear: %+v", text, m)
		}
		if len(m.Semantic.Operations) != 1 || len(m.Semantic.Operations[0].Objects) != 0 || m.Semantic.Operations[0].ListID != "" {
			t.Fatalf("clear must leave the list to the validator's default: %+v", m.Semantic.Operations[0])
		}
	}
	for _, tc := range []struct{ text, name string }{
		{"clear toys", "toys"},
		{"Clear   Shopping  List", "Shopping List"},
		{"очисти игрушки", "игрушки"},
	} {
		m := fastPath(tc.text)
		if m == nil || m.Semantic.Kind != actionspec.KindClear || m.ListName != tc.name {
			t.Fatalf("%q -> %+v, want a lookup of %q", tc.text, m, tc.name)
		}
	}

	// Everything with structure the pattern cannot represent must reach the
	// model rather than be guessed at.
	for _, text := range []string{
		"buy milk and bread", "buy milk for Alice", "buy milk by Friday",
		"buy", "buy me a coffee please", "buy 3 apples", "buy milk 0",
		"clear", "clear groceries and toys", "clear the milk off groceries",
		"what do I need to buy?", "should I buy milk?",
	} {
		if m := fastPath(text); m != nil {
			t.Fatalf("%q was fast-pathed as %+v; it must go to the model", text, m)
		}
	}
}

// A named list is only ever taken when exactly one list answers to the name.
func TestMatchListIsAllOrNothing(t *testing.T) {
	lists := []ports.ListBrief{
		{ID: "buy!groceries", Title: "Groceries"},
		{ID: "to-do!toys", Title: "Toys"},
		{ID: "to-do!chores", Title: "Chores"},
	}
	for name, want := range map[string]string{
		"Toys": "to-do!toys", "toys": "to-do!toys", "  chores  ": "to-do!chores", "groceries": "buy!groceries",
	} {
		if got, ok := matchList(lists, name); !ok || got != want {
			t.Fatalf("%q -> %q (%v), want %q", name, got, ok, want)
		}
	}
	for _, name := range []string{"toy", "shopping", "", "to-do"} {
		if got, ok := matchList(lists, name); ok {
			t.Fatalf("%q must not resolve, got %q", name, got)
		}
	}
	// Two lists answering to one name is a question for the model, never a
	// coin toss over which one to empty.
	ambiguous := append(lists, ports.ListBrief{ID: "buy!toys", Title: "Toys"})
	if got, ok := matchList(ambiguous, "toys"); ok {
		t.Fatalf("ambiguous name resolved to %q", got)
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

// A named list is the one fast-path case that must read the Space: it costs
// a cheap lookup instead of a model call, and only when the name resolves to
// exactly one list.
func TestRunTurnFastPathResolvesANamedList(t *testing.T) {
	newProtocol := func() *fakeProtocol {
		return &fakeProtocol{
			lists: []ports.ListBrief{
				{ID: "buy!groceries", Title: "Groceries"},
				{ID: "to-do!toys", Title: "Toys"},
			},
			create: dto4sneatai.ActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusValidated, Validation: semlint.Validation{CanCommit: true}},
			commit: dto4sneatai.CommitActionResponse{ActionID: "act_1", Status: dbo4sneatai.StatusCommitted, Reply: "Toys is empty now."},
		}
	}

	p := newProtocol()
	client := &fakeClient{text: `{"reply":"never asked"}`}
	got, err := newRunner(client, p).RunTurn(context.Background(), turn("clear toys"))
	if err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 0 {
		t.Fatalf("the model was called %d time(s)", len(client.requests))
	}
	if p.contextCalls != 1 {
		t.Fatalf("the Space was read %d time(s); a named list needs exactly one look", p.contextCalls)
	}
	if len(p.created) != 1 || p.created[0].Semantic.Operations[0].ListID != "to-do!toys" {
		t.Fatalf("create: %+v", p.created)
	}
	if got.Usage.Route != RouteFastPath {
		t.Fatalf("route = %q", got.Usage.Route)
	}

	// A name no list answers to is the model's problem, not a guess -- and
	// the Space is not read a second time to hand the model its context.
	p = newProtocol()
	client = &fakeClient{text: `{"reply":"I don't see a list called that."}`}
	if _, err = newRunner(client, p).RunTurn(context.Background(), turn("clear shopping")); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 1 {
		t.Fatalf("an unresolvable name must reach the model, got %d call(s)", len(client.requests))
	}
	if p.contextCalls != 1 {
		t.Fatalf("the Space was read %d time(s); the failed lookup's context must be reused", p.contextCalls)
	}
	if len(p.created) != 0 {
		t.Fatalf("nothing may be created from an unresolved list name: %+v", p.created)
	}
}
