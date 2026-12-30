// Package facade4sneatai implements the Action Protocol: create a pending
// action from a semantic candidate, patch it progressively, validate it
// deterministically, and commit it through the owning extensions' ports.
//
// Reads of Space context go through ports (which call the owning facades);
// action records are persisted with DALgo under the Space's sneatai module.
package facade4sneatai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	dalrecord "github.com/dal-go/record"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dal4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/i18n4sneatai"
	"github.com/sneat-co/sneat-ai-backend/links"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/resolve"
	"github.com/sneat-co/sneat-ai-backend/semlint"
	"github.com/sneat-co/sneat-ai-backend/temporal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/strongo/validation"
)

// Facade is the Action Protocol service.
type Facade struct {
	ports          ports.Ports
	links          links.Builder
	runner         ports.ChatRunner
	chatAPIBaseURL string
}

// New builds a Facade over the given ports. appBaseURL is the UI host used
// for deep links ("" = https://sneat.app). runner may be nil: chat_send then
// returns an error ("chat runner not configured") rather than failing to
// build the facade. chatAPIBaseURL is the Sneat API host handed to the
// ChatRunner in every ChatTurnRequest (e.g. https://api.sneat.cloud/v0/ in
// production, or the local server's own URL in dev); it is a fixed,
// process-wide value because the runner always calls back the same host it
// was invoked through.
func New(p ports.Ports, runner ports.ChatRunner, appBaseURL, chatAPIBaseURL string) *Facade {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Facade{ports: p, links: links.New(appBaseURL), runner: runner, chatAPIBaseURL: chatAPIBaseURL}
}

// ErrCommitInProgress is returned when another commit of the same action is running.
var ErrCommitInProgress = errors.New("commit already in progress")

// ErrNotCommittable is returned when validation does not allow a commit.
var ErrNotCommittable = errors.New("action cannot be committed: validation requires input")

// ErrOccurrenceEditsPaused is returned when Calendar occurrence edits are
// temporarily paused by the host and a commit would call AdjustOccurrence.
var ErrOccurrenceEditsPaused = ports.ErrOccurrenceEditsPaused

// spaceCtx is the Space context loaded for validation and commit.
type spaceCtx struct {
	space      dbo4spaceus.SpaceEntry
	info       dto4sneatai.SpaceInfo
	now        time.Time
	me         *ports.Contact
	contacts   []ports.Contact
	lists      []ports.ListBrief
	happenings []ports.Happening
	relations  map[string][]ports.Relation
}

func (f *Facade) loadSpace(ctx facade.ContextWithUser, spaceID coretypes.SpaceID) (dbo4spaceus.SpaceEntry, error) {
	var space dbo4spaceus.SpaceEntry
	err := dal4sneatai.RunSpaceWorker(ctx, dto4spaceus.NewSpaceRequest(spaceID), func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		space = params.Space
		return nil
	})
	return space, err
}

func (f *Facade) loadContext(ctx facade.ContextWithUser, spaceID coretypes.SpaceID, withLists, withCalendar bool) (*spaceCtx, error) {
	space, err := f.loadSpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	userID := ctx.User().GetUserID()
	sc := &spaceCtx{space: space}
	sc.info = dto4sneatai.SpaceInfo{ID: string(spaceID), Type: string(space.Data.Type), Title: space.Data.Title, Locale: space.Data.PreferredLocale}
	if space.Data.Timezone != nil {
		sc.info.Timezone = space.Data.Timezone.Iana
	}
	sc.now = f.ports.Now().In(temporal.LoadLocation(sc.info.Timezone))
	if f.ports.Contacts != nil {
		if sc.contacts, err = f.ports.Contacts.ListContacts(ctx, userID, string(spaceID)); err != nil {
			return nil, fmt.Errorf("list contacts: %w", err)
		}
		for i := range sc.contacts {
			if sc.contacts[i].UserID == userID {
				sc.me = &sc.contacts[i]
			}
		}
		sc.relations = map[string][]ports.Relation{}
		if sc.me != nil {
			if rels, err := f.ports.Contacts.RelationsOf(ctx, userID, string(spaceID), sc.me.ID); err == nil {
				sc.relations[sc.me.ID] = rels
			}
		}
	}
	if withLists && f.ports.Lists != nil {
		if sc.lists, err = f.ports.Lists.ListLists(ctx, userID, string(spaceID)); err != nil {
			return nil, fmt.Errorf("list lists: %w", err)
		}
	}
	if withCalendar && f.ports.Calendar != nil {
		if sc.happenings, err = f.ports.Calendar.ListHappenings(ctx, userID, string(spaceID)); err != nil {
			return nil, fmt.Errorf("list happenings: %w", err)
		}
	}
	return sc, nil
}

func (f *Facade) lintContext(ctx facade.ContextWithUser, sc *spaceCtx, lang string, committedHappeningID string) semlint.Context {
	userID := ctx.User().GetUserID()
	meID := ""
	if sc.me != nil {
		meID = sc.me.ID
	}
	lc := semlint.Context{
		Now:      sc.now,
		Language: lang,
		Space: resolve.Space{Contacts: sc.contacts, MeContactID: meID, RelationsOf: func(id string) []ports.Relation {
			return sc.relations[id]
		}},
		Lists:                sc.lists,
		Happenings:           sc.happenings,
		CommittedHappeningID: committedHappeningID,
	}
	if f.ports.Lists != nil {
		cache := map[string][]ports.ListItem{}
		lc.ListItems = func(listID string) []ports.ListItem {
			if items, ok := cache[listID]; ok {
				return items
			}
			list, err := f.ports.Lists.GetList(ctx, userID, string(sc.space.ID), listID)
			var items []ports.ListItem
			if err == nil && list != nil {
				items = list.Items
			}
			cache[listID] = items
			return items
		}
	}
	return lc
}

func pickLanguage(utteranceLang, semanticLang, spaceLocale string) string {
	return i18n4sneatai.Pick(utteranceLang, semanticLang, spaceLocale)
}

func semanticLanguage(s actionspec.Semantic) string {
	for _, op := range s.Operations {
		for _, o := range op.Objects {
			if o.Language != "" {
				return o.Language
			}
		}
	}
	if s.Schedule != nil && s.Schedule.Activity != nil {
		return s.Schedule.Activity.Language
	}
	return ""
}

// CreateAction starts a pending action, validates it and stores it.
func (f *Facade) CreateAction(ctx facade.ContextWithUser, request dto4sneatai.CreateActionRequest) (dto4sneatai.ActionResponse, error) {
	var response dto4sneatai.ActionResponse
	if err := request.Validate(); err != nil {
		return response, err
	}
	sc, err := f.loadContext(ctx, request.SpaceID, true, true)
	if err != nil {
		return response, err
	}
	lang := pickLanguage(request.Language, semanticLanguage(request.Semantic), sc.info.Locale)
	semantic := actionspec.Merge(actionspec.Semantic{}, request.Semantic)
	v := semlint.Validate(f.lintContext(ctx, sc, lang, ""), semantic)
	now := f.ports.Now()
	err = dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		id, err := dal4sneatai.NewActionID(ctx, tx, request.SpaceID)
		if err != nil {
			return err
		}
		entry := dal4sneatai.NewActionEntry(request.SpaceID, id)
		dbo := entry.Data
		dbo.Status = statusFromValidation(v)
		dbo.Kind = string(v.Semantic.Kind)
		dbo.CreatedAt, dbo.UpdatedAt, dbo.CreatedBy = now, now, ctx.User().GetUserID()
		dbo.Language = lang
		dbo.Conversation = request.Conversation
		if request.Utterance != "" {
			dbo.Utterances = []dbo4sneatai.Utterance{{At: now, Text: request.Utterance, Language: request.Language}}
		}
		dbo.Patches = []dbo4sneatai.Patch{{At: now, Semantic: request.Semantic}}
		dbo.Semantic = v.Semantic
		dbo.CandidateHash = semanticHash(semantic)
		dbo.Validation = &v
		if err := dbo.Validate(); err != nil {
			return err
		}
		if err := tx.Insert(ctx, entry.Record); err != nil {
			return err
		}
		response = toResponse(id, dbo)
		return nil
	})
	return response, err
}

// PatchAction merges a semantic patch into an action and re-validates it.
// Patching a committed action prepares an amendment; commit applies it.
func (f *Facade) PatchAction(ctx facade.ContextWithUser, request dto4sneatai.PatchActionRequest) (dto4sneatai.ActionResponse, error) {
	var response dto4sneatai.ActionResponse
	if err := request.Validate(); err != nil {
		return response, err
	}
	sc, err := f.loadContext(ctx, request.SpaceID, true, true)
	if err != nil {
		return response, err
	}
	now := f.ports.Now()
	err = dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry, err := dal4sneatai.GetAction(ctx, tx, request.SpaceID, request.ActionID)
		if err != nil {
			return err
		}
		dbo := entry.Data
		if dbo.IsTerminal() {
			return validation.NewBadRequestError(dbo4sneatai.ErrActionCancelled)
		}
		if dbo.Status == dbo4sneatai.StatusCommitting {
			return validation.NewBadRequestError(ErrCommitInProgress)
		}
		lang := dbo.Language
		if request.Language != "" {
			lang = pickLanguage(request.Language, "", sc.info.Locale)
		}
		merged := actionspec.Merge(dbo.Semantic, request.Patch)
		committedHappening := ""
		if lc := dbo.LastCommit(); lc != nil {
			committedHappening = lc.HappeningID
		}
		v := semlint.Validate(f.lintContext(ctx, sc, lang, committedHappening), merged)
		if request.Utterance != "" {
			dbo.Utterances = append(dbo.Utterances, dbo4sneatai.Utterance{At: now, Text: request.Utterance, Language: request.Language})
		}
		dbo.Patches = append(dbo.Patches, dbo4sneatai.Patch{At: now, Semantic: request.Patch})
		dbo.Semantic = v.Semantic
		dbo.CandidateHash = semanticHash(merged)
		dbo.Validation = &v
		dbo.Language = lang
		dbo.Kind = string(v.Semantic.Kind)
		dbo.UpdatedAt = now
		if dbo.Status != dbo4sneatai.StatusCommitted || !v.CanCommit {
			dbo.Status = statusFromValidation(v)
		}
		if err := dbo.Validate(); err != nil {
			return err
		}
		if err := tx.Set(ctx, entry.Record); err != nil {
			return err
		}
		response = toResponse(request.ActionID, dbo)
		return nil
	})
	return response, err
}

// GetAction returns an action with its latest validation.
func (f *Facade) GetAction(ctx facade.ContextWithUser, request dto4sneatai.ActionRequest) (dto4sneatai.ActionResponse, error) {
	var response dto4sneatai.ActionResponse
	if err := request.Validate(); err != nil {
		return response, err
	}
	err := dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry, err := dal4sneatai.GetAction(ctx, tx, request.SpaceID, request.ActionID)
		if err != nil {
			return err
		}
		response = toResponse(request.ActionID, entry.Data)
		return nil
	})
	return response, err
}

// ValidateAction validates either a stored action (ActionID only) or an
// inline semantic candidate (stateless; nothing is persisted). The stateless
// form is what the CLI uses while it keeps the draft locally.
func (f *Facade) ValidateAction(ctx facade.ContextWithUser, request dto4sneatai.ValidateActionRequest) (dto4sneatai.ActionResponse, error) {
	if err := request.Validate(); err != nil {
		return dto4sneatai.ActionResponse{}, err
	}
	if request.Semantic == nil {
		return f.PatchAction(ctx, dto4sneatai.PatchActionRequest{ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: request.SpaceRequest, ActionID: request.ActionID}})
	}
	sc, err := f.loadContext(ctx, request.SpaceID, true, true)
	if err != nil {
		return dto4sneatai.ActionResponse{}, err
	}
	lang := pickLanguage(request.Language, semanticLanguage(*request.Semantic), sc.info.Locale)
	semantic := actionspec.Merge(actionspec.Semantic{}, *request.Semantic)
	v := semlint.Validate(f.lintContext(ctx, sc, lang, request.CommittedHappeningID), semantic)
	return dto4sneatai.ActionResponse{ActionID: request.ActionID, Status: statusFromValidation(v), Kind: string(v.Semantic.Kind), Language: lang, Semantic: v.Semantic, Validation: v}, nil
}

// CancelAction cancels a pending action.
func (f *Facade) CancelAction(ctx facade.ContextWithUser, request dto4sneatai.ActionRequest) (dto4sneatai.ActionResponse, error) {
	var response dto4sneatai.ActionResponse
	if err := request.Validate(); err != nil {
		return response, err
	}
	now := f.ports.Now()
	err := dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry, err := dal4sneatai.GetAction(ctx, tx, request.SpaceID, request.ActionID)
		if err != nil {
			return err
		}
		if entry.Data.Status == dbo4sneatai.StatusCommitting {
			return validation.NewBadRequestError(ErrCommitInProgress)
		}
		entry.Data.Status = dbo4sneatai.StatusCancelled
		entry.Data.UpdatedAt = now
		if err := tx.Set(ctx, entry.Record); err != nil {
			return err
		}
		response = toResponse(request.ActionID, entry.Data)
		return nil
	})
	return response, err
}

// CommitAction commits a validated action through the domain ports. It is
// idempotent: committing the same candidate again returns the stored result.
func (f *Facade) CommitAction(ctx facade.ContextWithUser, request dto4sneatai.CommitActionRequest) (dto4sneatai.CommitActionResponse, error) {
	var response dto4sneatai.CommitActionResponse
	if err := request.Validate(); err != nil {
		return response, err
	}
	sc, err := f.loadContext(ctx, request.SpaceID, true, true)
	if err != nil {
		return response, err
	}
	now := f.ports.Now()
	if request.Semantic != nil {
		// Client-held draft: persist it under the client's action ID first so
		// audit and idempotency work exactly as for server-held drafts. A
		// repeated commit with the same candidate is answered from the record.
		if err = f.upsertClientDraft(ctx, sc, request, now); err != nil {
			return response, err
		}
	}
	var dbo *dbo4sneatai.ActionDbo
	var entry dal4sneatai.ActionEntry
	idempotent := false
	claimedHash := ""
	// Phase 1: claim the commit.
	err = dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		var err error
		if entry, err = dal4sneatai.GetAction(ctx, tx, request.SpaceID, request.ActionID); err != nil {
			return err
		}
		dbo = entry.Data
		if dbo.IsTerminal() {
			return validation.NewBadRequestError(dbo4sneatai.ErrActionCancelled)
		}
		claimedHash = dbo.CandidateHash
		if claimedHash == "" {
			claimedHash = semanticHash(dbo.Semantic)
		}
		if lc := dbo.LastCommit(); lc != nil && lc.SemanticHash == claimedHash {
			idempotent = true
			return nil
		}
		if dbo.Status == dbo4sneatai.StatusCommitting && dbo.CommitAttemptAt != nil && now.Sub(*dbo.CommitAttemptAt) < 2*time.Minute {
			return validation.NewBadRequestError(ErrCommitInProgress)
		}
		if err := f.checkOccurrenceEditsPaused(ctx, sc, dbo.Language, dbo.Semantic, dbo.LastCommit()); err != nil {
			return err
		}
		dbo.Status = dbo4sneatai.StatusCommitting
		dbo.CommitAttemptAt = &now
		dbo.UpdatedAt = now
		return tx.Set(ctx, entry.Record)
	})
	if err != nil {
		return response, err
	}
	if idempotent {
		lc := dbo.LastCommit()
		return dto4sneatai.CommitActionResponse{ActionID: request.ActionID, Status: dbo.Status, Result: *lc, Idempotent: true, Reply: lc.Summary}, nil
	}
	// Phase 2: validate against fresh context and perform the mutations.
	prev := dbo.LastCommit()
	committedHappening := ""
	if prev != nil {
		committedHappening = prev.HappeningID
	}
	v := semlint.Validate(f.lintContext(ctx, sc, dbo.Language, committedHappening), dbo.Semantic)
	result, commitErr := f.performCommit(ctx, sc, dbo, v, prev)
	result.SemanticHash = claimedHash
	// Phase 3: record the outcome.
	err = dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		e, err := dal4sneatai.GetAction(ctx, tx, request.SpaceID, request.ActionID)
		if err != nil {
			return err
		}
		d := e.Data
		d.Semantic = v.Semantic
		d.Validation = &v
		d.CommitAttemptAt = nil
		d.UpdatedAt = now
		if commitErr != nil {
			if prev != nil {
				d.Status = dbo4sneatai.StatusCommitted
			} else {
				d.Status = statusFromValidation(v)
			}
		} else {
			d.Status = dbo4sneatai.StatusCommitted
			d.Commits = append(d.Commits, result)
		}
		return tx.Set(ctx, e.Record)
	})
	if commitErr != nil {
		return response, commitErr
	}
	if err != nil {
		return response, err
	}
	return dto4sneatai.CommitActionResponse{ActionID: request.ActionID, Status: dbo4sneatai.StatusCommitted, Result: result, Reply: result.Summary}, nil
}

// upsertClientDraft stores (or merges into) the record of a client-held draft.
func (f *Facade) upsertClientDraft(ctx facade.ContextWithUser, sc *spaceCtx, request dto4sneatai.CommitActionRequest, now time.Time) error {
	return dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry, err := dal4sneatai.GetAction(ctx, tx, request.SpaceID, request.ActionID)
		exists := err == nil
		if err != nil && !dalrecord.IsNotFound(err) {
			return err
		}
		dbo := entry.Data
		lang := pickLanguage(request.Language, semanticLanguage(*request.Semantic), sc.info.Locale)
		if !exists {
			dbo.Status = dbo4sneatai.StatusDraft
			dbo.CreatedAt, dbo.CreatedBy = now, ctx.User().GetUserID()
			dbo.Language = lang
			dbo.Conversation = request.Conversation
		} else if dbo.IsTerminal() {
			return validation.NewBadRequestError(dbo4sneatai.ErrActionCancelled)
		} else if dbo.CandidateHash == semanticHash(*request.Semantic) {
			// Same candidate as already stored (e.g. a retried commit): keep the
			// resolved semantic and the audit trail untouched.
			return nil
		}
		sem := actionspec.Merge(actionspec.Semantic{}, *request.Semantic)
		effectiveLang := lang
		var prev *dbo4sneatai.CommitResult
		if exists {
			effectiveLang = dbo.Language
			prev = dbo.LastCommit()
		}
		// A repeat of the last completed request is answered from its receipt.
		if prev == nil || prev.SemanticHash != semanticHash(*request.Semantic) {
			if err := f.checkOccurrenceEditsPaused(ctx, sc, effectiveLang, sem, prev); err != nil {
				return err
			}
		}
		if request.Utterance != "" {
			dbo.Utterances = append(dbo.Utterances, dbo4sneatai.Utterance{At: now, Text: request.Utterance, Language: request.Language})
		}
		dbo.Patches = append(dbo.Patches, dbo4sneatai.Patch{At: now, Semantic: *request.Semantic})
		dbo.Semantic = sem
		dbo.CandidateHash = semanticHash(*request.Semantic)
		dbo.Kind = string(dbo.Semantic.Kind)
		dbo.UpdatedAt = now
		if err := dbo.Validate(); err != nil {
			return err
		}
		if exists {
			return tx.Set(ctx, entry.Record)
		}
		return tx.Insert(ctx, entry.Record)
	})
}

func (f *Facade) performCommit(ctx facade.ContextWithUser, sc *spaceCtx, dbo *dbo4sneatai.ActionDbo, v semlint.Validation, prev *dbo4sneatai.CommitResult) (dbo4sneatai.CommitResult, error) {
	if !v.CanCommit {
		return dbo4sneatai.CommitResult{}, validation.NewBadRequestError(fmt.Errorf("%w: %s", ErrNotCommittable, firstQuestion(v)))
	}
	userID := ctx.User().GetUserID()
	spaceID := string(sc.space.ID)
	lang := dbo.Language
	result := dbo4sneatai.CommitResult{At: f.ports.Now(), Summary: v.Summary}
	s := v.Semantic
	switch s.Kind {
	case actionspec.KindBuy:
		if f.ports.Lists == nil {
			return result, errors.New("lists port is not configured")
		}
		var summaries []string
		for _, op := range s.Operations {
			var inputs []ports.ListItemInput
			for _, o := range op.Objects {
				inputs = append(inputs, ports.ListItemInput{Title: itemTitle(lang, o, op.Contacts), Quantity: o.Quantity, Unit: o.Unit})
			}
			items, err := f.ports.Lists.AddItems(ctx, userID, spaceID, op.ListID, inputs)
			if err != nil {
				return result, fmt.Errorf("add items to %s: %w", op.ListID, err)
			}
			link := f.links.List(sc.info.Type, spaceID, op.ListID)
			for _, it := range items {
				result.Entities = append(result.Entities, dbo4sneatai.EntityRef{Extension: "listus", Collection: op.ListID, ID: it.ID, Title: it.Title, Op: "created", Link: link})
			}
			appendUnique(&result.Links, link)
			added := make([]string, 0, len(inputs))
			for _, in := range inputs {
				added = append(added, in.Title)
			}
			list, err := f.ports.Lists.GetList(ctx, userID, spaceID, op.ListID)
			if err != nil {
				return result, fmt.Errorf("read list %s: %w", op.ListID, err)
			}
			summaries = append(summaries, buyDoneSummary(lang, op.ListID, list, added))
		}
		result.Summary = strings.Join(summaries, "\n\n")
	case actionspec.KindClear:
		if f.ports.Lists == nil {
			return result, errors.New("lists port is not configured")
		}
		listID := s.Operations[0].ListID
		link := f.links.List(sc.info.Type, spaceID, listID)
		list, err := f.ports.Lists.GetList(ctx, userID, spaceID, listID)
		if err != nil {
			return result, fmt.Errorf("read list %s: %w", listID, err)
		}
		title := listID
		var itemIDs []string
		if list != nil {
			if list.Title != "" {
				title = list.Title
			}
			for _, it := range list.Items {
				itemIDs = append(itemIDs, it.ID)
			}
		}
		// A list that is already empty is a successful commit with nothing to
		// undo, not a failure: the user asked for an end state, and it holds.
		if len(itemIDs) == 0 {
			result.Summary = i18n4sneatai.T(lang, "done.clear.already", title)
			appendUnique(&result.Links, link)
			break
		}
		removed, err := f.ports.Lists.DeleteItems(ctx, userID, spaceID, listID, itemIDs)
		if err != nil {
			return result, fmt.Errorf("clear list %s: %w", listID, err)
		}
		names := make([]string, 0, len(removed))
		for _, it := range removed {
			result.Entities = append(result.Entities, dbo4sneatai.EntityRef{Extension: "listus", Collection: listID, ID: it.ID, Title: it.Title, Op: "deleted", Link: link})
			names = append(names, it.Title)
		}
		// Clearing a list is the only thing here that cannot be undone, so
		// the reply says what went. The full set stays in the action record;
		// this is the readable head of it.
		result.Summary = i18n4sneatai.T(lang, "done.clear", title, i18n4sneatai.Join(lang, namesWithOverflow(lang, names, clearNamesShown)))
		appendUnique(&result.Links, link)
	case actionspec.KindSchedule:
		if f.ports.Calendar == nil {
			return result, errors.New("calendar port is not configured")
		}
		if prev != nil && prev.HappeningID != "" {
			return f.amendSchedule(ctx, sc, lang, s, prev, result)
		}
		input := happeningInput(lang, s, sc.info.Timezone)
		id, err := f.ports.Calendar.CreateHappening(ctx, userID, spaceID, input)
		if err != nil {
			return result, fmt.Errorf("create happening: %w", err)
		}
		result.HappeningID = id
		link := f.links.Happening(sc.info.Type, spaceID, id)
		result.Entities = append(result.Entities, dbo4sneatai.EntityRef{Extension: "calendarius", Collection: "happenings", ID: id, Title: input.Title, Op: "created", Link: link})
		result.Links = []string{link}
		for _, ex := range pendingExceptions(s, nil) {
			if err := f.ports.Calendar.AdjustOccurrence(ctx, userID, spaceID, id, ex.Weekday, ex.ResolvedDate, ex.Cancel, ex.Time); err != nil {
				return result, fmt.Errorf("apply exception %s: %w", ex.ResolvedDate, err)
			}
		}
	case actionspec.KindBirthday:
		if f.ports.Calendar == nil || f.ports.Contacts == nil {
			return result, errors.New("calendar/contacts ports are not configured")
		}
		b := s.Birthday
		name := b.Contact.Title
		if b.Year != 0 {
			d, _ := temporal.ParseDate(b.Date.Resolved)
			dob := fmt.Sprintf("%04d-%02d-%02d", b.Year, int(d.Month()), d.Day())
			if err := f.ports.Contacts.SetDateOfBirth(ctx, userID, spaceID, b.Contact.ContactID, dob); err != nil {
				return result, fmt.Errorf("set date of birth: %w", err)
			}
			result.Entities = append(result.Entities, dbo4sneatai.EntityRef{Extension: "contactus", Collection: "contacts", ID: b.Contact.ContactID, Title: name, Op: "updated", Link: f.links.Contact(sc.info.Type, spaceID, b.Contact.ContactID)})
		} else {
			result.Entities = append(result.Entities, dbo4sneatai.EntityRef{Extension: "contactus", Collection: "contacts", ID: b.Contact.ContactID, Title: name, Op: "linked", Link: f.links.Contact(sc.info.Type, spaceID, b.Contact.ContactID)})
		}
		title := i18n4sneatai.T(lang, "title.birthday", name)
		if prev != nil && prev.HappeningID != "" {
			// amend date/title of the existing birthday event
			if err := f.ports.Calendar.UpdateSlot(ctx, userID, spaceID, prev.HappeningID, ports.Slot{ID: SingleSlotID, Repeats: "once", Date: b.Date.Resolved, Start: "00:00", End: "23:59"}); err != nil {
				return result, err
			}
			result.HappeningID = prev.HappeningID
		} else {
			// No Kind on purpose: kind=event is Calendarius' event-planning
			// projection with its own strict schedule rules; a birthday is a
			// plain dated happening linked to the contact.
			id, err := f.ports.Calendar.CreateHappening(ctx, userID, spaceID, ports.HappeningInput{Type: "single", Title: title,
				Slots: []ports.Slot{{ID: SingleSlotID, Repeats: "once", Date: b.Date.Resolved, Start: "00:00", End: "23:59"}}, ContactIDs: []string{b.Contact.ContactID}, TimeZone: firstNonEmpty(sc.info.Timezone, "UTC")})
			if err != nil {
				return result, fmt.Errorf("create birthday event: %w", err)
			}
			result.HappeningID = id
		}
		link := f.links.Happening(sc.info.Type, spaceID, result.HappeningID)
		result.Entities = append(result.Entities, dbo4sneatai.EntityRef{Extension: "calendarius", Collection: "happenings", ID: result.HappeningID, Title: title, Op: "created", Link: link})
		appendUnique(&result.Links, link)
		appendUnique(&result.Links, f.links.Contact(sc.info.Type, spaceID, b.Contact.ContactID))
	default:
		return result, fmt.Errorf("unsupported kind %q", s.Kind)
	}
	return result, nil
}

// amendSchedule applies the difference between the committed schedule and the
// current one to the existing happening: changed/new slots are updated, new
// exceptions are applied as per-date adjustments.
func (f *Facade) amendSchedule(ctx facade.ContextWithUser, sc *spaceCtx, lang string, s actionspec.Semantic, prev *dbo4sneatai.CommitResult, result dbo4sneatai.CommitResult) (dbo4sneatai.CommitResult, error) {
	userID := ctx.User().GetUserID()
	spaceID := string(sc.space.ID)
	result.HappeningID = prev.HappeningID
	link := f.links.Happening(sc.info.Type, spaceID, prev.HappeningID)
	result.Links = []string{link}
	var existing *ports.Happening
	for i := range sc.happenings {
		if sc.happenings[i].ID == prev.HappeningID {
			existing = &sc.happenings[i]
		}
	}
	var changes []string
	for _, sl := range s.Schedule.Slots {
		ps := portSlot(sl, sc.info.Timezone)
		if existing != nil && existing.Type == "single" && len(s.Schedule.Slots) == 1 {
			ps.ID = SingleSlotID
		}
		if existing != nil {
			same := false
			for _, es := range existing.Slots {
				if es.ID == ps.ID && es.Start == ps.Start && es.Repeats == ps.Repeats {
					same = true
				}
			}
			if same {
				continue
			}
		}
		if err := f.ports.Calendar.UpdateSlot(ctx, userID, spaceID, prev.HappeningID, ps); err != nil {
			return result, fmt.Errorf("update slot %s: %w", ps.ID, err)
		}
		changes = append(changes, i18n4sneatai.T(lang, "summary.amend.slot", i18n4sneatai.Weekday(lang, sl.Weekday, "nom"), ps.Start))
	}
	for _, ex := range pendingExceptions(s, prev) {
		key := adjustmentKey(ex)
		if err := f.ports.Calendar.AdjustOccurrence(ctx, userID, spaceID, prev.HappeningID, ex.Weekday, ex.ResolvedDate, ex.Cancel, ex.Time); err != nil {
			return result, fmt.Errorf("adjust %s: %w", ex.ResolvedDate, err)
		}
		result.Entities = append(result.Entities, dbo4sneatai.EntityRef{Extension: "calendarius", Collection: "adjustments", ID: key, Op: "adjusted", Link: link})
		if ex.Cancel {
			changes = append(changes, i18n4sneatai.T(lang, "summary.amend.cancel", i18n4sneatai.Weekday(lang, ex.Weekday, "nom"), ex.ResolvedDate))
		} else {
			changes = append(changes, i18n4sneatai.T(lang, "summary.amend.move", i18n4sneatai.Weekday(lang, ex.Weekday, "nom"), ex.ResolvedDate, ex.Time))
		}
	}
	// carry forward previously applied adjustments so they are not re-applied
	for _, e := range prev.Entities {
		if e.Op == "adjusted" {
			result.Entities = append(result.Entities, e)
		}
	}
	result.Entities = append(result.Entities, dbo4sneatai.EntityRef{Extension: "calendarius", Collection: "happenings", ID: prev.HappeningID, Op: "updated", Link: link})
	if len(changes) > 0 {
		result.Summary = strings.Join(changes, "; ")
	}
	return result, nil
}

// adjustmentKey identifies one per-date exception effect, so "move Saturday
// to 12" followed by "and not this Saturday" applies both in turn.
func adjustmentKey(ex actionspec.Exception) string {
	return fmt.Sprintf("%s/%s/cancel=%v/time=%s", ex.ResolvedDate, ex.Weekday, ex.Cancel, ex.Time)
}

// pendingExceptions returns the exceptions of s that have not already been
// applied in prev. For a new schedule (prev == nil or without a HappeningID),
// every exception is pending.
func pendingExceptions(s actionspec.Semantic, prev *dbo4sneatai.CommitResult) []actionspec.Exception {
	if s.InferKind() != actionspec.KindSchedule || s.Schedule == nil || len(s.Schedule.Exceptions) == 0 {
		return nil
	}
	if prev == nil || prev.HappeningID == "" {
		return s.Schedule.Exceptions
	}
	applied := make(map[string]bool, len(prev.Entities))
	for _, e := range prev.Entities {
		if e.Op == "adjusted" {
			applied[e.ID] = true
		}
	}
	var pending []actionspec.Exception
	for _, ex := range s.Schedule.Exceptions {
		if !applied[adjustmentKey(ex)] {
			pending = append(pending, ex)
		}
	}
	return pending
}

// checkOccurrenceEditsPaused refuses a commit before any claim or write when
// Calendar occurrence edits are paused and the commit would call
// AdjustOccurrence at least once.
func (f *Facade) checkOccurrenceEditsPaused(ctx facade.ContextWithUser, sc *spaceCtx, lang string, sem actionspec.Semantic, prev *dbo4sneatai.CommitResult) error {
	if !f.ports.OccurrenceEditsPaused || sem.Schedule == nil || len(sem.Schedule.Exceptions) == 0 {
		// Validation never adds exceptions, so skip its reads when there are none.
		return nil
	}
	committedHappening := ""
	if prev != nil {
		committedHappening = prev.HappeningID
	}
	v := semlint.Validate(f.lintContext(ctx, sc, lang, committedHappening), sem)
	if !v.CanCommit {
		return nil
	}
	if len(pendingExceptions(v.Semantic, prev)) > 0 {
		return ErrOccurrenceEditsPaused
	}
	return nil
}

func portSlot(sl actionspec.Slot, tz string) ports.Slot {
	ps := ports.Slot{ID: sl.Key(), Repeats: sl.Repeats, Start: sl.ResolvedTime, DurationMinutes: sl.DurationMinutes}
	if ps.Repeats == "" {
		ps.Repeats = actionspec.RepeatOnce
	}
	if ps.Start == "" {
		ps.Start = sl.Time
	}
	ps.End = temporal.AddMinutes(ps.Start, sl.DurationMinutes)
	if ps.Repeats == actionspec.RepeatWeekly {
		ps.Weekdays = []string{sl.Weekday}
	} else {
		ps.Date = sl.ResolvedDate
	}
	_ = tz
	return ps
}

func happeningInput(lang string, s actionspec.Semantic, tz string) ports.HappeningInput {
	sc := s.Schedule
	if tz == "" {
		tz = "UTC"
	}
	in := ports.HappeningInput{Kind: string(sc.Kind), Title: capitalize(sc.Activity.Text), TimeZone: tz, Type: "single"}
	if sc.Provider != nil && sc.Provider.Text != "" && !strings.EqualFold(sc.Provider.Text, sc.Activity.Text) {
		in.Title = capitalize(sc.Activity.Text) + " (" + sc.Provider.Text + ")"
	}
	for _, sl := range sc.Slots {
		ps := portSlot(sl, tz)
		if ps.Repeats == actionspec.RepeatWeekly {
			in.Type = "recurring"
		}
		in.Slots = append(in.Slots, ps)
	}
	if in.Type == "single" && len(in.Slots) == 1 {
		// Calendarius requires the single slot of a one-off happening to be
		// keyed "once".
		in.Slots[0].ID = SingleSlotID
	}
	for _, c := range sc.Contacts {
		if c.ContactID != "" {
			in.ContactIDs = append(in.ContactIDs, c.ContactID)
		}
	}
	_ = lang
	return in
}

// SingleSlotID is the slot key Calendarius expects on a one-off happening.
const SingleSlotID = "once"

// itemTitle renders a shopping item title. Part 1 of the MVP has no contact
// link on Listus items, so the contacts are rendered into the title in the
// utterance language ("shoes for Vasilisa" / "ботинки для Василисы"); see
// docs/mvp-part-2.md for the linkage-based replacement.
func itemTitle(lang string, o actionspec.Text, contacts []actionspec.ContactRef) string {
	title := strings.TrimSpace(o.Text)
	if len(contacts) == 0 {
		return title
	}
	l := lang
	if o.Language != "" {
		l = i18n4sneatai.Pick(o.Language, lang, "")
	}
	var names []string
	for _, c := range contacts {
		// In Russian the user's own mention is already in the right case after
		// "для" ("для Алисы"), while the resolved display name is nominative
		// (and often Latin). Keep the mention when it matches the title's script.
		switch {
		case l == i18n4sneatai.RU && hasCyrillic(c.Mention):
			names = append(names, strings.TrimSpace(c.Mention))
		case c.Title != "":
			names = append(names, c.Title)
		case c.Mention != "":
			names = append(names, strings.TrimSpace(c.Mention))
		}
	}
	if len(names) == 0 {
		return title
	}
	return i18n4sneatai.T(l, "title.for", title, i18n4sneatai.Join(l, names))
}

func hasCyrillic(s string) bool {
	for _, r := range s {
		if r >= 0x0400 && r <= 0x04FF {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func capitalize(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func firstQuestion(v semlint.Validation) string {
	if len(v.Questions) > 0 {
		return v.Questions[0].Text
	}
	for _, i := range v.Issues {
		if i.Severity == semlint.SeverityError || i.Severity == semlint.SeverityAsk {
			return i.Message
		}
	}
	return string(v.Status)
}

func semanticHash(s actionspec.Semantic) string {
	// resolved values depend on "now"; hash the agent-facing structure only
	data, _ := json.Marshal(actionspec.Identity(s), jsonv1.DefaultOptionsV1())
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

func statusFromValidation(v semlint.Validation) dbo4sneatai.Status {
	switch v.Status {
	case semlint.StatusValidated:
		return dbo4sneatai.StatusValidated
	case semlint.StatusNeedsInput:
		return dbo4sneatai.StatusNeedsInput
	}
	return dbo4sneatai.StatusDraft
}

func toResponse(id string, dbo *dbo4sneatai.ActionDbo) dto4sneatai.ActionResponse {
	r := dto4sneatai.ActionResponse{ActionID: id, Status: dbo.Status, Kind: dbo.Kind, Language: dbo.Language, Semantic: dbo.Semantic, Committed: dbo.LastCommit()}
	if dbo.Validation != nil {
		r.Validation = *dbo.Validation
	}
	return r
}

// recentToBuyShown is how many still-to-buy items a buy reply lists.
const recentToBuyShown = 3

// buyDoneSummary confirms what was added and lists the last few to-buy items.
func buyDoneSummary(lang, listID string, list *ports.List, added []string) string {
	title := buyListLabel(listID, list)
	key := "done.buy"
	if len(added) != 1 {
		key = "done.buy.many"
	}
	named := make([]string, len(added))
	for i, name := range added {
		named[i] = sentenceCase(name)
	}
	summary := i18n4sneatai.T(lang, key, i18n4sneatai.Join(lang, named), title)
	if list == nil {
		return summary
	}
	var active []ports.ListItem
	for _, it := range list.Items {
		if !it.Done && strings.TrimSpace(it.Title) != "" {
			active = append(active, it)
		}
	}
	if len(active) > recentToBuyShown {
		active = active[len(active)-recentToBuyShown:]
	}
	if len(active) == 0 {
		return summary
	}
	lines := make([]string, len(active))
	for i, it := range active {
		lines[i] = "- " + formatBuyItem(it)
	}
	return summary + "\n" + i18n4sneatai.T(lang, "done.buy.recent", strings.Join(lines, "\n"))
}

func buyListLabel(listID string, list *ports.List) string {
	title := ""
	if list != nil {
		title = strings.TrimSpace(list.Title)
	}
	if title == "" || title == listID {
		if i := strings.Index(listID, "!"); i > 0 && i < len(listID)-1 {
			title = listID[i+1:]
		} else {
			title = listID
		}
	}
	return strings.ToLower(title)
}

func formatBuyItem(it ports.ListItem) string {
	title := strings.TrimSpace(it.Title)
	if it.Quantity <= 0 {
		return title
	}
	qty := strconv.FormatFloat(it.Quantity, 'f', -1, 64)
	if unit := strings.TrimSpace(it.Unit); unit != "" {
		return title + " — " + qty + unit
	}
	return title + " — " + qty
}

func sentenceCase(s string) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// clearNamesShown is how many deleted item titles a reply lists before it
// starts counting. Enough to recognise the list, short enough to read.
const clearNamesShown = 4

// namesWithOverflow keeps the first n names and replaces the rest with a
// localized "N more", so a cleared list of forty items still produces a
// sentence.
func namesWithOverflow(lang string, names []string, n int) []string {
	if len(names) <= n {
		return names
	}
	return append(append([]string{}, names[:n]...), i18n4sneatai.T(lang, "done.clear.more", len(names)-n))
}

func appendUnique(list *[]string, s string) {
	for _, v := range *list {
		if v == s {
			return
		}
	}
	*list = append(*list, s)
}

// Context returns the Space snapshot an agent may read before acting.
func (f *Facade) Context(ctx facade.ContextWithUser, request dto4spaceus.SpaceRequest) (dto4sneatai.ContextResponse, error) {
	if err := request.Validate(); err != nil {
		return dto4sneatai.ContextResponse{}, err
	}
	sc, err := f.loadContext(ctx, request.SpaceID, true, true)
	if err != nil {
		return dto4sneatai.ContextResponse{}, err
	}
	langs := []string{"en"}
	if strings.HasPrefix(strings.ToLower(sc.info.Locale), "ru") {
		langs = []string{"ru", "en"}
	}
	return dto4sneatai.ContextResponse{
		Space: sc.info, Me: sc.me, Contacts: sc.contacts, Lists: sc.lists, Happenings: sc.happenings,
		Now: sc.now.Format(time.RFC3339), Today: temporal.Date(sc.now), Weekday: temporal.WeekdayCode(sc.now.Weekday()),
		Languages: langs, Schema: actionspec.SchemaVersion,
	}, nil
}

// Query answers "what do I need to buy for X / before Y" style questions from
// list items and action records.
func (f *Facade) Query(ctx facade.ContextWithUser, request dto4sneatai.QueryRequest) (dto4sneatai.QueryResponse, error) {
	var response dto4sneatai.QueryResponse
	if err := request.Validate(); err != nil {
		return response, err
	}
	sc, err := f.loadContext(ctx, request.SpaceID, true, true)
	if err != nil {
		return response, err
	}
	lang := i18n4sneatai.Pick("", "", sc.info.Locale)
	lc := f.lintContext(ctx, sc, lang, "")
	// Resolve filters through the same linter machinery.
	probe := actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "?"}}, Contacts: request.Contacts, Deadline: request.Before}}}
	pv := semlint.Validate(lc, probe)
	response.Contacts = pv.Semantic.Operations[0].Contacts
	if pv.Semantic.Operations[0].Deadline != nil {
		response.Before = pv.Semantic.Operations[0].Deadline.Resolved
	}
	for _, q := range pv.Questions {
		if q.Blocking {
			response.Questions = append(response.Questions, q)
		}
	}
	if len(response.Questions) > 0 {
		return response, nil
	}
	userID := ctx.User().GetUserID()
	spaceID := string(request.SpaceID)
	// Index committed actions by created item ID for contacts/deadline annotations.
	type itemMeta struct {
		contacts []string
		deadline string
		actionID string
	}
	meta := map[string]itemMeta{}
	_ = dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		records, err := dal4sneatai.QueryCommittedActions(ctx, tx, request.SpaceID, 200)
		if err != nil {
			return nil // annotations are best-effort
		}
		for _, rec := range records {
			a, ok := rec.Data().(*dbo4sneatai.ActionDbo)
			if !ok || a.Kind != string(actionspec.KindBuy) {
				continue
			}
			lc := a.LastCommit()
			if lc == nil {
				continue
			}
			actionID, _ := rec.Key().ID.(string)
			for _, op := range a.Semantic.Operations {
				var cs []string
				for _, c := range op.Contacts {
					if c.ContactID != "" {
						cs = append(cs, c.ContactID)
					}
				}
				dl := ""
				if op.Deadline != nil {
					dl = op.Deadline.Resolved
				}
				for _, e := range lc.Entities {
					if e.Extension == "listus" && e.Collection == op.ListID {
						meta[e.ID] = itemMeta{contacts: cs, deadline: dl, actionID: actionID}
					}
				}
			}
		}
		return nil
	})
	wantContacts := map[string]string{}
	for _, c := range response.Contacts {
		if c.ContactID != "" {
			wantContacts[c.ContactID] = c.Title
		}
	}
	listIDs := []string{}
	if request.ListID != "" {
		listIDs = append(listIDs, request.ListID)
	} else {
		for _, lb := range sc.lists {
			if lb.Type == "buy" || lb.Type == "do" {
				listIDs = append(listIDs, lb.ID)
			}
		}
		if len(listIDs) == 0 {
			listIDs = append(listIDs, semlint.DefaultListID)
		}
	}
	response.Items = []dto4sneatai.QueryItem{}
	for _, listID := range listIDs {
		list, err := f.ports.Lists.GetList(ctx, userID, spaceID, listID)
		if err != nil || list == nil {
			continue
		}
		link := f.links.List(sc.info.Type, spaceID, listID)
		for _, it := range list.Items {
			if it.Done {
				continue
			}
			m := meta[it.ID]
			if len(wantContacts) > 0 {
				match := false
				for _, cid := range m.contacts {
					if _, ok := wantContacts[cid]; ok {
						match = true
					}
				}
				for _, name := range wantContacts {
					if name != "" && strings.Contains(resolve.Normalize(it.Title), resolve.Normalize(name)) {
						match = true
					}
				}
				if !match {
					continue
				}
			}
			if response.Before != "" && (m.deadline == "" || m.deadline > response.Before) {
				continue
			}
			response.Items = append(response.Items, dto4sneatai.QueryItem{ListID: listID, Item: it, Contacts: m.contacts, Deadline: m.deadline, ActionID: m.actionID, Link: link})
		}
	}
	response.Happenings = []dto4sneatai.QueryHappening{}
	for _, h := range sc.happenings {
		if len(wantContacts) > 0 {
			match := false
			for _, cid := range h.ContactIDs {
				if _, ok := wantContacts[cid]; ok {
					match = true
				}
			}
			if !match {
				continue
			}
		}
		next := ""
		for _, sl := range h.Slots {
			var t time.Time
			var ok bool
			if sl.Date != "" {
				if pt, err := temporal.ParseDate(sl.Date); err == nil && !pt.Before(sc.now.Truncate(24*time.Hour)) {
					t, ok = pt, true
				}
			} else {
				t, ok = temporal.NextOccurrence(sc.now, sl.Weekdays)
			}
			if ok && (next == "" || temporal.Date(t) < next) {
				next = temporal.Date(t)
			}
		}
		if next == "" || (response.Before != "" && next > response.Before) {
			continue
		}
		response.Happenings = append(response.Happenings, dto4sneatai.QueryHappening{Happening: h, Next: next, Link: f.links.Happening(sc.info.Type, spaceID, h.ID)})
	}
	return response, nil
}

// Schema returns the semantic schema.
func (f *Facade) Schema(context.Context) actionspec.Schema { return actionspec.CurrentSchema() }

// ErrChatRunnerNotConfigured is returned by SendMessage when the host built
// this Facade without a ports.ChatRunner.
var ErrChatRunnerNotConfigured = errors.New("chat runner not configured")

// authTokenCtxKey is the context key SendMessage's caller (the HTTP handler)
// uses to attach the raw bearer credential so the ChatRunner can act as the
// same user.
type authTokenCtxKey struct{}

// WithAuthToken returns a ContextWithUser that also carries the caller's raw
// bearer credential (e.g. "Bearer dev:u1" or a Firebase ID token), so it can
// be handed to a ChatRunner. sneat-go-core's apicore has no helper for the
// raw Authorization header, so api4sneatai reads it off the *http.Request and
// attaches it here.
func WithAuthToken(ctx facade.ContextWithUser, token string) facade.ContextWithUser {
	return authTokenContext{ContextWithUser: ctx, token: token}
}

// AuthTokenFromContext returns the bearer credential attached by
// WithAuthToken, or "" if none was attached.
func AuthTokenFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(authTokenCtxKey{}).(string); ok {
		return v
	}
	return ""
}

type authTokenContext struct {
	facade.ContextWithUser
	token string
}

func (c authTokenContext) Value(key any) any {
	if _, ok := key.(authTokenCtxKey); ok {
		return c.token
	}
	return c.ContextWithUser.Value(key)
}

// SendMessage persists the user's message, calls the configured ChatRunner
// outside the transaction, then persists the assistant's reply.
func (f *Facade) SendMessage(ctx facade.ContextWithUser, request dto4sneatai.ChatSendRequest) (dto4sneatai.ChatSendResponse, error) {
	var response dto4sneatai.ChatSendResponse
	if err := request.Validate(); err != nil {
		return response, err
	}
	if f.runner == nil {
		return response, ErrChatRunnerNotConfigured
	}
	userID := ctx.User().GetUserID()
	now := f.ports.Now()

	// 1. Persist the user's message (create the conversation if needed).
	conversationID := request.ConversationID
	err := dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		var entry dal4sneatai.ConversationEntry
		if conversationID == "" {
			id, err := dal4sneatai.NewConversationID(ctx, tx, request.SpaceID)
			if err != nil {
				return err
			}
			conversationID = id
			entry = dal4sneatai.NewConversationEntry(request.SpaceID, conversationID)
			entry.Data.CreatedAt, entry.Data.CreatedBy = now, userID
		} else {
			var err error
			entry, err = dal4sneatai.GetAndCreateConversation(ctx, tx, request.SpaceID, conversationID, now, userID)
			if err != nil {
				return err
			}
		}
		entry.Data.UpdatedAt = now
		entry.Data.Messages = append(entry.Data.Messages, dbo4sneatai.Message{At: now, Role: dbo4sneatai.RoleUser, Text: request.Text})
		if err := entry.Data.Validate(); err != nil {
			return err
		}
		return tx.Set(ctx, entry.Record)
	})
	if err != nil {
		return response, err
	}

	// 2. Run the AI turn outside the transaction.
	turnReq := ports.ChatTurnRequest{
		UserID:         userID,
		SpaceID:        string(request.SpaceID),
		ConversationID: conversationID,
		Text:           request.Text,
		Language:       request.Language,
		Token:          AuthTokenFromContext(ctx),
		APIBaseURL:     f.chatAPIBaseURL,
		Provider:       request.Provider,
		Model:          request.Model,
	}
	turn, err := f.runner.RunTurn(ctx, turnReq)
	if err != nil {
		return response, err
	}

	// 3. Persist the assistant's reply.
	err = dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry, err := dal4sneatai.GetConversation(ctx, tx, request.SpaceID, conversationID)
		if err != nil {
			return err
		}
		replyAt := f.ports.Now()
		entry.Data.UpdatedAt = replyAt
		entry.Data.Runner = runnerName(f.runner)
		entry.Data.LastUsage = &dbo4sneatai.ChatUsageDbo{Turns: turn.Usage.Turns, CostMicroUSD: turn.Usage.CostMicroUSD, DurationMS: turn.Usage.DurationMS}
		entry.Data.Messages = append(entry.Data.Messages, dbo4sneatai.Message{
			At: replyAt, Role: dbo4sneatai.RoleAssistant, Text: turn.Reply, ActionIDs: turn.ActionIDs, Links: turn.Links,
			Provider: turn.Provider, Model: turn.Model,
		})
		return tx.Set(ctx, entry.Record)
	})
	if err != nil {
		return response, err
	}
	response = dto4sneatai.ChatSendResponse{
		ConversationID: conversationID,
		Reply:          turn.Reply,
		Provider:       turn.Provider,
		Model:          turn.Model,
		ActionIDs:      turn.ActionIDs,
		Links:          turn.Links,
		Usage:          turn.Usage,
	}
	return response, nil
}

// runnerNamer lets a ChatRunner identify itself for audit (e.g.
// "claude-cli"). Optional: a runner that does not implement it is recorded
// as its Go type name.
type runnerNamer interface{ Name() string }

func runnerName(r ports.ChatRunner) string {
	if n, ok := r.(runnerNamer); ok {
		return n.Name()
	}
	return fmt.Sprintf("%T", r)
}

// ChatOptions lists the providers and models the configured runner offers.
func (f *Facade) ChatOptions(context.Context) dto4sneatai.ChatOptionsResponse {
	var response dto4sneatai.ChatOptionsResponse
	if c, ok := f.runner.(ports.ChatCatalog); ok {
		response.Providers = c.ChatProviders()
		if len(response.Providers) > 0 {
			response.DefaultProvider = response.Providers[0].ID
		}
	}
	if response.Providers == nil {
		response.Providers = []ports.ChatProvider{}
	}
	return response
}

// GetConversation returns a chat conversation's full message history.
func (f *Facade) GetConversation(ctx facade.ContextWithUser, request dto4sneatai.GetConversationRequest) (dto4sneatai.GetConversationResponse, error) {
	var response dto4sneatai.GetConversationResponse
	if err := request.Validate(); err != nil {
		return response, err
	}
	err := dal4sneatai.RunSpaceWorker(ctx, request.SpaceRequest, func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4sneatai.SpaceWorkerParams) error {
		entry, err := dal4sneatai.GetConversation(ctx, tx, request.SpaceID, request.ConversationID)
		if err != nil {
			return err
		}
		response.ConversationID = request.ConversationID
		for _, m := range entry.Data.Messages {
			response.Messages = append(response.Messages, dto4sneatai.ChatMessage{
				At: m.At.Format(time.RFC3339), Role: string(m.Role), Text: m.Text, ActionIDs: m.ActionIDs, Links: m.Links,
			})
		}
		return nil
	})
	return response, err
}
