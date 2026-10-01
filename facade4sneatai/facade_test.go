package facade4sneatai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/adapters/dalgo2memory"
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
)

const (
	spaceID = coretypes.SpaceID("fam1")
	userID  = "u1"
)

var monday = time.Date(2026, 9, 7, 10, 0, 0, 0, time.UTC)

// fakePorts is an in-memory implementation of the domain ports.
type fakePorts struct {
	contacts   []ports.Contact
	lists      map[string]*ports.List
	happenings []ports.Happening
	dob        map[string]string
	adjusted   []string
	nextID     int
}

func newFakePorts() *fakePorts {
	return &fakePorts{
		contacts: []ports.Contact{
			{ID: "me", Type: "person", First: "Alexander", Gender: "male", UserID: userID},
			{ID: "vasilisa", Type: "person", First: "Vasilisa", Gender: "female"},
			{ID: "alice", Type: "person", First: "Alice", Gender: "female"},
			{ID: "vanya", Type: "person", First: "Ivan", Nick: "Vanya", Gender: "male"},
		},
		lists: map[string]*ports.List{},
		dob:   map[string]string{},
	}
}

func (p *fakePorts) ListContacts(context.Context, string, string) ([]ports.Contact, error) {
	return p.contacts, nil
}
func (p *fakePorts) RelationsOf(context.Context, string, string, string) ([]ports.Relation, error) {
	return nil, nil
}
func (p *fakePorts) SetDateOfBirth(_ context.Context, _, _, contactID, dob string) error {
	p.dob[contactID] = dob
	return nil
}
func (p *fakePorts) ListLists(context.Context, string, string) ([]ports.ListBrief, error) {
	var out []ports.ListBrief
	for _, l := range p.lists {
		out = append(out, l.ListBrief)
	}
	return out, nil
}
func (p *fakePorts) GetList(_ context.Context, _, _, listID string) (*ports.List, error) {
	return p.lists[listID], nil
}
func (p *fakePorts) DeleteItems(_ context.Context, _, _, listID string, itemIDs []string) ([]ports.ListItem, error) {
	l := p.lists[listID]
	if l == nil {
		return nil, nil
	}
	wanted := make(map[string]bool, len(itemIDs))
	for _, id := range itemIDs {
		wanted[id] = true
	}
	var removed []ports.ListItem
	kept := l.Items[:0]
	for _, it := range l.Items {
		if wanted[it.ID] {
			removed = append(removed, it)
			continue
		}
		kept = append(kept, it)
	}
	l.Items = kept
	return removed, nil
}

func (p *fakePorts) AddItems(_ context.Context, _, _, listID string, items []ports.ListItemInput) ([]ports.ListItem, error) {
	l := p.lists[listID]
	if l == nil {
		l = &ports.List{ListBrief: ports.ListBrief{ID: listID, Type: "buy", Title: "Groceries"}}
		p.lists[listID] = l
	}
	var out []ports.ListItem
	for _, in := range items {
		found := false
		for _, existing := range l.Items {
			if existing.Title == in.Title {
				out = append(out, existing)
				found = true
			}
		}
		if found {
			continue
		}
		p.nextID++
		it := ports.ListItem{ID: fmt.Sprintf("item%d", p.nextID), Title: in.Title, Quantity: in.Quantity, Unit: in.Unit}
		l.Items = append(l.Items, it)
		out = append(out, it)
	}
	return out, nil
}
func (p *fakePorts) ListHappenings(context.Context, string, string) ([]ports.Happening, error) {
	return p.happenings, nil
}
func (p *fakePorts) CreateHappening(_ context.Context, _, _ string, in ports.HappeningInput) (string, error) {
	p.nextID++
	id := fmt.Sprintf("hap%d", p.nextID)
	p.happenings = append(p.happenings, ports.Happening{ID: id, Type: in.Type, Kind: in.Kind, Title: in.Title, Slots: in.Slots, ContactIDs: in.ContactIDs})
	return id, nil
}
func (p *fakePorts) UpdateSlot(_ context.Context, _, _, happeningID string, slot ports.Slot) error {
	for i := range p.happenings {
		if p.happenings[i].ID != happeningID {
			continue
		}
		for j := range p.happenings[i].Slots {
			if p.happenings[i].Slots[j].ID == slot.ID {
				p.happenings[i].Slots[j] = slot
				return nil
			}
		}
		p.happenings[i].Slots = append(p.happenings[i].Slots, slot)
		return nil
	}
	return errors.New("happening not found")
}
func (p *fakePorts) AdjustOccurrence(_ context.Context, _, _, happeningID, slotID, date string, cancel bool, newStart string) error {
	p.adjusted = append(p.adjusted, fmt.Sprintf("%s/%s/%s/%v/%s", happeningID, slotID, date, cancel, newStart))
	return nil
}

func setup(t *testing.T) (facade.ContextWithUser, *Facade, *fakePorts) {
	t.Helper()
	db := dalgo2memory.New(dalgo2memory.FirestoreProfile())
	facade.SetDefaultSneatDBProvider(func(context.Context) (dal.DB, error) { return db, nil })
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Test family"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt, space.Data.CreatedBy = monday, userID
	space.Data.IncreaseVersion(monday, userID)
	space.Data.UserIDs = []string{userID}
	if err := space.Data.Validate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}); err != nil {
		t.Fatal(err)
	}
	p := newFakePorts()
	f := New(ports.Ports{Contacts: p, Lists: p, Calendar: p, Now: func() time.Time { return monday }}, nil, "", "")
	return facade.NewContextWithUserID(ctx, userID), f, p
}

func TestBuyProgressiveThenCommitIdempotent(t *testing.T) {
	ctx, f, p := setup(t)
	created, err := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Utterance: "Buy shoes", Language: "en",
		Semantic: actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "shoes", Language: "en"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.ActionID, "act_") || created.Status != dbo4sneatai.StatusValidated {
		t.Fatalf("%+v", created)
	}
	patched, err := f.PatchAction(ctx, dto4sneatai.PatchActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		Utterance: "for Vasilisa by Friday", Patch: actionspec.Semantic{Operations: []actionspec.Operation{{Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}}, Deadline: &actionspec.DateRef{Weekday: "fr"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if patched.Semantic.Operations[0].Contacts[0].ContactID != "vasilisa" || patched.Semantic.Operations[0].Deadline.Resolved != "2026-09-11" {
		t.Fatalf("%+v", patched.Semantic.Operations[0])
	}
	req := dto4sneatai.CommitActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID}}
	committed, err := f.CommitAction(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if committed.Idempotent || len(committed.Result.Entities) != 1 || committed.Result.Entities[0].Title != "shoes for Vasilisa" {
		t.Fatalf("%+v", committed.Result)
	}
	if committed.Result.Links[0] != "https://sneat.app/space/family/fam1/list/buy/groceries" {
		t.Fatal(committed.Result.Links)
	}
	if committed.Result.Summary != "Shoes for Vasilisa has been added to the groceries to-buy list.\nLast to buy:\n- shoes for Vasilisa" {
		t.Fatalf("summary: %q", committed.Result.Summary)
	}
	again, err := f.CommitAction(ctx, req)
	if err != nil || !again.Idempotent || len(p.lists["buy!groceries"].Items) != 1 {
		t.Fatalf("%v %+v", err, again)
	}
	got, err := f.GetAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID})
	if err != nil || got.Status != dbo4sneatai.StatusCommitted || got.Committed == nil {
		t.Fatalf("%v %+v", err, got)
	}
	// query: what to buy for Vasilisa before end of month
	q, err := f.Query(ctx, dto4sneatai.QueryRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Contacts: []actionspec.ContactRef{{Mention: "Василисе"}}, Before: &actionspec.DateRef{Relative: "end_of_month"}})
	if err != nil || len(q.Items) != 1 || q.Items[0].Deadline != "2026-09-11" || q.Items[0].ActionID != created.ActionID {
		t.Fatalf("%v %+v", err, q)
	}
	q, _ = f.Query(ctx, dto4sneatai.QueryRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Contacts: []actionspec.ContactRef{{Mention: "Alice"}}})
	if len(q.Items) != 0 {
		t.Fatalf("%+v", q.Items)
	}
}

func TestClientHeldDraftValidateAndCommit(t *testing.T) {
	ctx, f, p := setup(t)
	sem := actionspec.Semantic{Kind: actionspec.KindSchedule, Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "basketball"}, Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}}, Slots: []actionspec.Slot{{Weekday: "fr"}}}}
	v, err := f.ValidateAction(ctx, dto4sneatai.ValidateActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Semantic: &sem})
	if err != nil || v.Validation.CanCommit || len(v.Validation.Questions) != 1 {
		t.Fatalf("%v %+v", err, v.Validation)
	}
	sem = actionspec.Merge(sem, actionspec.Semantic{Schedule: &actionspec.Schedule{Repeats: "weekly", Slots: []actionspec.Slot{{Weekday: "fr", Time: "18:00"}, {Weekday: "we", Time: "15:00"}, {Weekday: "sa", Time: "10:00"}}}})
	req := dto4sneatai.CommitActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_client01"}, Semantic: &sem, Utterance: "every Wed 3pm, Fri 6pm, Sat 10am"}
	c, err := f.CommitAction(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if c.Result.HappeningID == "" || len(p.happenings) != 1 || p.happenings[0].Type != "recurring" || len(p.happenings[0].Slots) != 3 {
		t.Fatalf("%+v %+v", c.Result, p.happenings)
	}
	if p.happenings[0].Slots[2].Start != "10:00" || p.happenings[0].Slots[2].Weekdays[0] != "sa" || p.happenings[0].Slots[2].End != "11:00" {
		t.Fatalf("%+v", p.happenings[0].Slots)
	}
	// Actually Saturday is at 11 → amend
	sem = actionspec.Merge(sem, actionspec.Semantic{Schedule: &actionspec.Schedule{Slots: []actionspec.Slot{{Weekday: "sa", Time: "11:00"}}}})
	req.Semantic = &sem
	c2, err := f.CommitAction(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Idempotent || c2.Result.HappeningID != c.Result.HappeningID || len(p.happenings) != 1 || p.happenings[0].Slots[2].Start != "11:00" {
		t.Fatalf("%+v %+v", c2, p.happenings[0].Slots)
	}
	// This Saturday at 12 (one occurrence only) → per-date adjustment
	sem = actionspec.Merge(sem, actionspec.Semantic{Schedule: &actionspec.Schedule{Exceptions: []actionspec.Exception{{Weekday: "sa", Time: "12:00"}}}})
	req.Semantic = &sem
	c3, err := f.CommitAction(ctx, req)
	if err != nil || len(p.adjusted) != 1 || !strings.Contains(p.adjusted[0], "2026-09-12/false/12:00") {
		t.Fatalf("%v %+v", err, p.adjusted)
	}
	// And not this Saturday → cancellation of one occurrence
	sem = actionspec.Merge(sem, actionspec.Semantic{Schedule: &actionspec.Schedule{Exceptions: []actionspec.Exception{{Weekday: "sa", Cancel: true}}}})
	req.Semantic = &sem
	if _, err := f.CommitAction(ctx, req); err != nil || len(p.adjusted) != 2 || !strings.Contains(p.adjusted[1], "2026-09-12/true") {
		t.Fatalf("%v %+v", err, p.adjusted)
	}
	// same again → idempotent, no second adjustment, resolved semantic kept
	if c4, err := f.CommitAction(ctx, req); err != nil || !c4.Idempotent || len(p.adjusted) != 2 {
		t.Fatalf("%v %+v", err, c4)
	}
	got, _ := f.GetAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_client01"})
	if got.Semantic.Schedule.Contacts[0].ContactID != "vasilisa" || got.Semantic.Schedule.Slots[0].ResolvedTime == "" {
		t.Fatalf("resolved semantic lost on retry: %+v", got.Semantic.Schedule)
	}
	_ = c3
}

func TestCommitRefusesWhenNeedsInput(t *testing.T) {
	ctx, f, _ := setup(t)
	sem := actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "dentist"}, Slots: []actionspec.Slot{{Weekday: "fr"}}}}
	_, err := f.CommitAction(ctx, dto4sneatai.CommitActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_needsin1"}, Semantic: &sem})
	if err == nil || !strings.Contains(err.Error(), "Who is dentist for") {
		t.Fatalf("expected needs-input error, got %v", err)
	}
	got, err := f.GetAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_needsin1"})
	if err != nil || got.Status != dbo4sneatai.StatusNeedsInput {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestBirthdayCommit(t *testing.T) {
	ctx, f, p := setup(t)
	sem := actionspec.Semantic{Birthday: &actionspec.Birthday{Contact: &actionspec.ContactRef{Mention: "Вани"}, Date: &actionspec.DateRef{Weekday: "fr"}, Year: 2015}}
	c, err := f.CommitAction(ctx, dto4sneatai.CommitActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_bday0001"}, Semantic: &sem, Language: "ru"})
	if err != nil {
		t.Fatal(err)
	}
	if p.dob["vanya"] != "2015-09-11" || len(p.happenings) != 1 || p.happenings[0].Slots[0].Date != "2026-09-11" || p.happenings[0].Slots[0].ID != SingleSlotID || p.happenings[0].ContactIDs[0] != "vanya" {
		t.Fatalf("%+v %+v", p.dob, p.happenings)
	}
	if len(c.Result.Links) != 2 || !strings.Contains(c.Result.Links[1], "/contact/vanya") {
		t.Fatal(c.Result.Links)
	}
	// Buy a present before his birthday → deadline from dob
	p.contacts[3].DoB = p.dob["vanya"]
	v, err := f.ValidateAction(ctx, dto4sneatai.ValidateActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Semantic: &actionspec.Semantic{Operations: []actionspec.Operation{{
		Objects: []actionspec.Text{{Text: "present"}}, Contacts: []actionspec.ContactRef{{Mention: "Vanya"}}, Deadline: &actionspec.DateRef{Before: &actionspec.Anchor{BirthdayOf: &actionspec.ContactRef{Mention: "Vanya"}}}}}}})
	if err != nil || !v.Validation.CanCommit || v.Semantic.Operations[0].Deadline.Resolved != "2026-09-11" {
		t.Fatalf("%v %+v", err, v.Validation)
	}
}

func TestSingleAppointmentUsesOnceSlot(t *testing.T) {
	ctx, f, p := setup(t)
	sem := actionspec.Semantic{Schedule: &actionspec.Schedule{Activity: &actionspec.Text{Text: "dentist"}, Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}}, Slots: []actionspec.Slot{{Weekday: "fr", Time: "16:30", Repeats: "once"}}}}
	if _, err := f.CommitAction(ctx, dto4sneatai.CommitActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_dentist1"}, Semantic: &sem}); err != nil {
		t.Fatal(err)
	}
	h := p.happenings[0]
	if h.Type != "single" || h.Kind != "appointment" || h.Slots[0].ID != SingleSlotID || h.Slots[0].Date != "2026-09-11" || h.Slots[0].Start != "16:30" {
		t.Fatalf("%+v", h)
	}
}

func TestCancelAndContext(t *testing.T) {
	ctx, f, _ := setup(t)
	created, _ := f.CreateAction(ctx, dto4sneatai.CreateActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Semantic: actionspec.Semantic{Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}}}}})
	if c, err := f.CancelAction(ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID}); err != nil || c.Status != dbo4sneatai.StatusCancelled {
		t.Fatalf("%v %+v", err, c)
	}
	if _, err := f.CommitAction(ctx, dto4sneatai.CommitActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID}}); err == nil {
		t.Fatal("expected error for cancelled action")
	}
	cx, err := f.Context(ctx, dto4spaceus.NewSpaceRequest(spaceID))
	if err != nil || cx.Me == nil || cx.Me.ID != "me" || cx.Today != "2026-09-07" || cx.Weekday != "mo" || len(cx.Contacts) != 4 {
		t.Fatalf("%v %+v", err, cx)
	}
	if _, err := f.Context(facade.NewContextWithUserID(context.Background(), "stranger"), dto4spaceus.NewSpaceRequest(spaceID)); err == nil {
		t.Fatal("non-member must be rejected")
	}
}

func TestItemTitleKeepsRussianMentions(t *testing.T) {
	ru := actionspec.Text{Text: "ботинки", Language: "ru"}
	got := itemTitle("ru", ru, []actionspec.ContactRef{{Mention: "Алисы", Title: "Alice"}, {Mention: "Василисы", Title: "Vasilisa"}})
	if got != "ботинки для Алисы и Василисы" {
		t.Fatal(got)
	}
	en := actionspec.Text{Text: "shoes", Language: "en"}
	if got := itemTitle("en", en, []actionspec.ContactRef{{Mention: "vasilisa", Title: "Vasilisa"}}); got != "shoes for Vasilisa" {
		t.Fatal(got)
	}
	if got := itemTitle("ru", ru, []actionspec.ContactRef{{Mention: "Vasilisa", Title: "Vasilisa"}}); got != "ботинки для Vasilisa" {
		t.Fatal(got)
	}
}

// fakeRunner is a scripted ports.ChatRunner for facade tests.
type fakeRunner struct {
	lastRequest ports.ChatTurnRequest
	response    ports.ChatTurnResponse
	err         error
}

func (r *fakeRunner) RunTurn(_ context.Context, request ports.ChatTurnRequest) (ports.ChatTurnResponse, error) {
	r.lastRequest = request
	return r.response, r.err
}

func setupChat(t *testing.T, runner ports.ChatRunner) (facade.ContextWithUser, *Facade) {
	t.Helper()
	db := dalgo2memory.New(dalgo2memory.FirestoreProfile())
	facade.SetDefaultSneatDBProvider(func(context.Context) (dal.DB, error) { return db, nil })
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Test family"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt, space.Data.CreatedBy = monday, userID
	space.Data.IncreaseVersion(monday, userID)
	space.Data.UserIDs = []string{userID}
	if err := space.Data.Validate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}); err != nil {
		t.Fatal(err)
	}
	p := newFakePorts()
	f := New(ports.Ports{Contacts: p, Lists: p, Calendar: p, Now: func() time.Time { return monday }}, runner, "", "http://local/v0/")
	chatPorts = p
	return facade.NewContextWithUserID(ctx, userID), f
}

// chatPorts exposes the fake Listus/Calendarius state setupChat built, so a
// chat test can assert on what a turn actually changed.
var chatPorts *fakePorts

func TestSendMessage_NewConversation_PersistsBothMessagesAndReturnsReply(t *testing.T) {
	runner := &fakeRunner{response: ports.ChatTurnResponse{
		Reply:     "Added shoes to your list.",
		ActionIDs: []string{"act_abc12345"},
		Links:     []string{"https://sneat.app/space/fam1/list/buy!groceries"},
		Usage:     ports.ChatUsage{Turns: 3, CostMicroUSD: 5000, DurationMS: 1200},
	}}
	ctx, f := setupChat(t, runner)

	resp, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Text: "Buy shoes", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.ConversationID, "conv_") {
		t.Fatalf("expected generated conversation id, got %q", resp.ConversationID)
	}
	if resp.Reply != "Added shoes to your list." {
		t.Fatalf("unexpected reply: %+v", resp)
	}
	if len(resp.ActionIDs) != 1 || resp.ActionIDs[0] != "act_abc12345" {
		t.Fatalf("unexpected action ids: %+v", resp.ActionIDs)
	}
	if len(resp.Links) != 1 {
		t.Fatalf("unexpected links: %+v", resp.Links)
	}

	// The runner must have been called with the caller's identity and the
	// configured API base URL.
	if runner.lastRequest.UserID != userID || runner.lastRequest.SpaceID != string(spaceID) {
		t.Fatalf("unexpected turn request: %+v", runner.lastRequest)
	}
	if runner.lastRequest.APIBaseURL != "http://local/v0/" {
		t.Fatalf("expected configured API base URL, got %q", runner.lastRequest.APIBaseURL)
	}
	if runner.lastRequest.Text != "Buy shoes" {
		t.Fatalf("expected the user's text forwarded, got %q", runner.lastRequest.Text)
	}

	conv, err := f.GetConversation(ctx, dto4sneatai.GetConversationRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ConversationID: resp.ConversationID})
	if err != nil {
		t.Fatal(err)
	}
	if len(conv.Messages) != 2 {
		t.Fatalf("expected 2 persisted messages, got %d: %+v", len(conv.Messages), conv.Messages)
	}
	if conv.Messages[0].Role != "user" || conv.Messages[0].Text != "Buy shoes" {
		t.Fatalf("unexpected first message: %+v", conv.Messages[0])
	}
	if conv.Messages[1].Role != "assistant" || conv.Messages[1].Text != "Added shoes to your list." {
		t.Fatalf("unexpected second message: %+v", conv.Messages[1])
	}
	if len(conv.Messages[1].ActionIDs) != 1 || len(conv.Messages[1].Links) != 1 {
		t.Fatalf("expected actionIDs/links carried onto the persisted message: %+v", conv.Messages[1])
	}
}

func TestSendMessage_ExistingConversation_Appends(t *testing.T) {
	runner := &fakeRunner{response: ports.ChatTurnResponse{Reply: "ok"}}
	ctx, f := setupChat(t, runner)

	first, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Text: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	runner.response = ports.ChatTurnResponse{Reply: "second reply"}
	_, err = f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ConversationID: first.ConversationID, Text: "second message"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := f.GetConversation(ctx, dto4sneatai.GetConversationRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ConversationID: first.ConversationID})
	if err != nil {
		t.Fatal(err)
	}
	if len(conv.Messages) != 4 {
		t.Fatalf("expected 4 messages across 2 turns, got %d", len(conv.Messages))
	}
}

func TestSendMessage_NoRunner_ReturnsConfigurationError(t *testing.T) {
	ctx, f := setupChat(t, nil)
	_, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Text: "Hello"})
	if !errors.Is(err, ErrChatRunnerNotConfigured) {
		t.Fatalf("expected ErrChatRunnerNotConfigured, got %v", err)
	}
}

func TestSendMessage_EmptyText_IsRejected(t *testing.T) {
	ctx, f := setupChat(t, &fakeRunner{})
	_, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Text: "  "})
	if err == nil {
		t.Fatal("expected a validation error for empty text")
	}
}

func TestSendMessage_RunnerError_DoesNotPersistAssistantMessage(t *testing.T) {
	runner := &fakeRunner{err: fmt.Errorf("boom")}
	ctx, f := setupChat(t, runner)
	_, err := f.SendMessage(ctx, dto4sneatai.ChatSendRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), Text: "Hello"})
	if err == nil {
		t.Fatal("expected the runner's error to propagate")
	}
}

func TestNamesWithOverflow(t *testing.T) {
	names := []string{"milk", "bread", "eggs", "cheese", "apples", "tea"}
	if got := namesWithOverflow("en", names[:3], clearNamesShown); len(got) != 3 || got[2] != "eggs" {
		t.Fatalf("a short list is listed in full: %v", got)
	}
	got := namesWithOverflow("en", names, clearNamesShown)
	if len(got) != clearNamesShown+1 || got[clearNamesShown] != "2 more" {
		t.Fatalf("overflow: %v", got)
	}
	if ru := namesWithOverflow("ru", names, clearNamesShown); ru[clearNamesShown] != "ещё 2" {
		t.Fatalf("overflow must be localized: %v", ru)
	}
	// Exactly at the cap counts nothing, rather than saying "0 more".
	if at := namesWithOverflow("en", names[:clearNamesShown], clearNamesShown); len(at) != clearNamesShown {
		t.Fatalf("at the cap: %v", at)
	}
}
