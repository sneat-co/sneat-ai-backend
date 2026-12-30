package facade4sneatai

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/dalgo/recordset"
	dalrecord "github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/chatrunner/gateway"
	"github.com/sneat-co/sneat-ai-backend/dal4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/i18n4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

// recordingDB wraps a dal.DB and records every write and query issued through it.
type recordingDB struct {
	dal.DB
	writes  []string
	queries []string
}

func (db *recordingDB) reset() {
	db.writes = nil
	db.queries = nil
}

func (db *recordingDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadwriteTransaction(ctx, func(c context.Context, tx dal.ReadwriteTransaction) error {
		return f(c, &recordingRWTx{ReadwriteTransaction: tx, db: db})
	}, options...)
}

func (db *recordingDB) RunReadonlyTransaction(ctx context.Context, f dal.ROTxWorker, options ...dal.TransactionOption) error {
	return db.DB.RunReadonlyTransaction(ctx, func(c context.Context, tx dal.ReadTransaction) error {
		return f(c, &recordingROTx{ReadTransaction: tx, db: db})
	}, options...)
}

func (db *recordingDB) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	db.queries = append(db.queries, fmt.Sprintf("db.query:%v", query))
	return db.DB.ExecuteQueryToRecordsReader(ctx, query)
}

func (db *recordingDB) ExecuteQueryToRecordsetReader(ctx context.Context, query dal.Query, options ...recordset.Option) (dal.RecordsetReader, error) {
	db.queries = append(db.queries, fmt.Sprintf("db.recordset:%v", query))
	return db.DB.ExecuteQueryToRecordsetReader(ctx, query, options...)
}

type recordingROTx struct {
	dal.ReadTransaction
	db *recordingDB
}

func (tx *recordingROTx) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	tx.db.queries = append(tx.db.queries, fmt.Sprintf("ro.query:%v", query))
	return tx.ReadTransaction.ExecuteQueryToRecordsReader(ctx, query)
}

func (tx *recordingROTx) ExecuteQueryToRecordsetReader(ctx context.Context, query dal.Query, options ...recordset.Option) (dal.RecordsetReader, error) {
	tx.db.queries = append(tx.db.queries, fmt.Sprintf("ro.recordset:%v", query))
	return tx.ReadTransaction.ExecuteQueryToRecordsetReader(ctx, query, options...)
}

type recordingRWTx struct {
	dal.ReadwriteTransaction
	db *recordingDB
}

func (tx *recordingRWTx) Insert(ctx context.Context, rec dalrecord.Record, opts ...dal.InsertOption) error {
	tx.db.writes = append(tx.db.writes, "Insert:"+rec.Key().String())
	return tx.ReadwriteTransaction.Insert(ctx, rec, opts...)
}

func (tx *recordingRWTx) InsertMulti(ctx context.Context, records []dalrecord.Record, opts ...dal.InsertOption) error {
	tx.db.writes = append(tx.db.writes, fmt.Sprintf("InsertMulti:%d", len(records)))
	return tx.ReadwriteTransaction.InsertMulti(ctx, records, opts...)
}

func (tx *recordingRWTx) Set(ctx context.Context, rec dalrecord.Record) error {
	tx.db.writes = append(tx.db.writes, "Set:"+rec.Key().String())
	return tx.ReadwriteTransaction.Set(ctx, rec)
}

func (tx *recordingRWTx) SetMulti(ctx context.Context, records []dalrecord.Record) error {
	tx.db.writes = append(tx.db.writes, fmt.Sprintf("SetMulti:%d", len(records)))
	return tx.ReadwriteTransaction.SetMulti(ctx, records)
}

func (tx *recordingRWTx) Update(ctx context.Context, key *dalrecord.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	tx.db.writes = append(tx.db.writes, "Update:"+key.String())
	return tx.ReadwriteTransaction.Update(ctx, key, updates, preconditions...)
}

func (tx *recordingRWTx) UpdateRecord(ctx context.Context, rec dalrecord.Record, updates []update.Update, preconditions ...dal.Precondition) error {
	tx.db.writes = append(tx.db.writes, "UpdateRecord:"+rec.Key().String())
	return tx.ReadwriteTransaction.UpdateRecord(ctx, rec, updates, preconditions...)
}

func (tx *recordingRWTx) UpdateMulti(ctx context.Context, keys []*dalrecord.Key, updates []update.Update, preconditions ...dal.Precondition) error {
	tx.db.writes = append(tx.db.writes, fmt.Sprintf("UpdateMulti:%d", len(keys)))
	return tx.ReadwriteTransaction.UpdateMulti(ctx, keys, updates, preconditions...)
}

func (tx *recordingRWTx) Delete(ctx context.Context, key *dalrecord.Key) error {
	tx.db.writes = append(tx.db.writes, "Delete:"+key.String())
	return tx.ReadwriteTransaction.Delete(ctx, key)
}

func (tx *recordingRWTx) DeleteMulti(ctx context.Context, keys []*dalrecord.Key) error {
	tx.db.writes = append(tx.db.writes, fmt.Sprintf("DeleteMulti:%d", len(keys)))
	return tx.ReadwriteTransaction.DeleteMulti(ctx, keys)
}

func (tx *recordingRWTx) ExecuteQueryToRecordsReader(ctx context.Context, query dal.Query) (dal.RecordsReader, error) {
	tx.db.queries = append(tx.db.queries, fmt.Sprintf("rw.query:%v", query))
	return tx.ReadwriteTransaction.ExecuteQueryToRecordsReader(ctx, query)
}

func (tx *recordingRWTx) ExecuteQueryToRecordsetReader(ctx context.Context, query dal.Query, options ...recordset.Option) (dal.RecordsetReader, error) {
	tx.db.queries = append(tx.db.queries, fmt.Sprintf("rw.recordset:%v", query))
	return tx.ReadwriteTransaction.ExecuteQueryToRecordsetReader(ctx, query, options...)
}

// recordingPorts wraps fakePorts and records every domain mutation call.
type recordingPorts struct {
	*fakePorts
	createHappeningCalls  int
	updateSlotCalls       int
	adjustOccurrenceCalls int
	calendarCalls         []string
}

func newRecordingPorts() *recordingPorts {
	return &recordingPorts{fakePorts: newFakePorts()}
}

func (p *recordingPorts) resetCalls() {
	p.createHappeningCalls = 0
	p.updateSlotCalls = 0
	p.adjustOccurrenceCalls = 0
	p.calendarCalls = nil
}

func (p *recordingPorts) CreateHappening(ctx context.Context, u, s string, in ports.HappeningInput) (string, error) {
	p.createHappeningCalls++
	p.calendarCalls = append(p.calendarCalls, "CreateHappening:"+in.Title)
	return p.fakePorts.CreateHappening(ctx, u, s, in)
}

func (p *recordingPorts) UpdateSlot(ctx context.Context, u, s, happeningID string, slot ports.Slot) error {
	p.updateSlotCalls++
	p.calendarCalls = append(p.calendarCalls, "UpdateSlot:"+happeningID+"/"+slot.ID)
	return p.fakePorts.UpdateSlot(ctx, u, s, happeningID, slot)
}

func (p *recordingPorts) AdjustOccurrence(ctx context.Context, u, s, happeningID, slotID, date string, cancel bool, newStart string) error {
	p.adjustOccurrenceCalls++
	p.calendarCalls = append(p.calendarCalls, fmt.Sprintf("AdjustOccurrence:%s/%s/%s/%v/%s", happeningID, slotID, date, cancel, newStart))
	return p.fakePorts.AdjustOccurrence(ctx, u, s, happeningID, slotID, date, cancel, newStart)
}

type pauseEnv struct {
	ctx   facade.ContextWithUser
	rawDB dal.DB
	recDB *recordingDB
	ports *recordingPorts
}

func setupPauseEnv(t *testing.T) *pauseEnv {
	t.Helper()
	rawDB := sneatcoretesting.NewInMemoryTestDB()
	recDB := &recordingDB{DB: rawDB}
	facade.SetDefaultSneatDBProvider(func(context.Context) (dal.DB, error) { return recDB, nil })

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
	if err := rawDB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}); err != nil {
		t.Fatal(err)
	}
	return &pauseEnv{
		ctx:   facade.NewContextWithUserID(ctx, userID),
		rawDB: rawDB,
		recDB: recDB,
		ports: newRecordingPorts(),
	}
}

func (e *pauseEnv) newFacade(paused bool, runner ports.ChatRunner) *Facade {
	return New(ports.Ports{
		Contacts:              e.ports,
		Lists:                 e.ports,
		Calendar:              e.ports,
		Now:                   func() time.Time { return monday },
		OccurrenceEditsPaused: paused,
	}, runner, "", "http://local/v0/")
}

func (e *pauseEnv) snapshotAction(t *testing.T, actionID string) (*dbo4sneatai.ActionDbo, bool) {
	t.Helper()
	var got *dbo4sneatai.ActionDbo
	var exists bool
	err := e.rawDB.RunReadonlyTransaction(e.ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		entry, err := dal4sneatai.GetAction(ctx, tx, spaceID, actionID)
		if dalrecord.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		exists = true
		got = entry.Data
		return nil
	})
	if err != nil {
		t.Fatalf("snapshotAction(%s): %v", actionID, err)
	}
	return got, exists
}

func assertRetryablePauseErr(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrOccurrenceEditsPaused) {
		t.Fatalf("expected ErrOccurrenceEditsPaused, got %v", err)
	}
	var retryable interface{ Retryable() bool }
	if !errors.As(err, &retryable) || !retryable.Retryable() {
		t.Fatalf("expected retryable error, got %T (%v)", err, err)
	}
}

func scheduleWithExceptionSemantic() actionspec.Semantic {
	return actionspec.Semantic{
		Kind: actionspec.KindSchedule,
		Schedule: &actionspec.Schedule{
			Activity: &actionspec.Text{Text: "basketball"},
			Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}},
			Repeats:  actionspec.RepeatWeekly,
			Slots:    []actionspec.Slot{{Weekday: "sa", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
			Exceptions: []actionspec.Exception{
				{Weekday: "sa", Time: "12:00"},
			},
		},
	}
}

func TestAC1_OccurrenceEditsPausedDefaultsFalseAndIgnoresEnv(t *testing.T) {
	t.Run("zero_value_config_calls_adjust_once", func(t *testing.T) {
		env := setupPauseEnv(t)
		// Zero-value Ports option (OccurrenceEditsPaused omitted -> false).
		f := New(ports.Ports{
			Contacts: env.ports,
			Lists:    env.ports,
			Calendar: env.ports,
			Now:      func() time.Time { return monday },
		}, nil, "", "")

		sem := scheduleWithExceptionSemantic()
		resp, err := f.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac1zero1"},
			Semantic:      &sem,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.Result.HappeningID == "" {
			t.Fatalf("expected happening ID, got %+v", resp)
		}
		if env.ports.adjustOccurrenceCalls != 1 {
			t.Fatalf("expected AdjustOccurrence called once, got %d", env.ports.adjustOccurrenceCalls)
		}
	})

	t.Run("env_var_of_same_name_has_no_effect", func(t *testing.T) {
		t.Setenv("OccurrenceEditsPaused", "true")
		t.Setenv("OCCURRENCE_EDITS_PAUSED", "true")

		env := setupPauseEnv(t)
		f := New(ports.Ports{
			Contacts: env.ports,
			Lists:    env.ports,
			Calendar: env.ports,
			Now:      func() time.Time { return monday },
		}, nil, "", "")

		sem := scheduleWithExceptionSemantic()
		if _, err := f.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac1env01"},
			Semantic:      &sem,
		}); err != nil {
			t.Fatalf("env var must not pause occurrence edits: %v", err)
		}
		if env.ports.adjustOccurrenceCalls != 1 {
			t.Fatalf("expected AdjustOccurrence called once despite env var, got %d", env.ports.adjustOccurrenceCalls)
		}
	})
}

func TestAC2_PausedCreateRefusesBeforeFirstSideEffect(t *testing.T) {
	t.Run("server_held_draft", func(t *testing.T) {
		env := setupPauseEnv(t)
		f := env.newFacade(true, nil)

		created, err := f.CreateAction(env.ctx, dto4sneatai.CreateActionRequest{
			SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
			Utterance:    "Vasilisa basketball every Saturday at 10am, this Saturday at 12",
			Language:     "en",
			Semantic:     scheduleWithExceptionSemantic(),
		})
		if err != nil {
			t.Fatal(err)
		}
		before, exists := env.snapshotAction(t, created.ActionID)
		if !exists {
			t.Fatal("expected action to exist before commit")
		}
		env.recDB.reset()
		env.ports.resetCalls()

		_, err = f.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		})
		assertRetryablePauseErr(t, err)

		if len(env.ports.calendarCalls) != 0 {
			t.Fatalf("expected zero calendar calls, got %v", env.ports.calendarCalls)
		}
		if len(env.recDB.writes) != 0 {
			t.Fatalf("expected zero DB writes on paused refusal, got %v", env.recDB.writes)
		}
		after, exists := env.snapshotAction(t, created.ActionID)
		if !exists || !reflect.DeepEqual(after, before) {
			t.Fatalf("stored action/history/receipt changed on paused refusal:\nbefore=%+v\nafter =%+v", before, after)
		}

		// Reads remain allowed while paused.
		if _, err := f.Context(env.ctx, dto4spaceus.NewSpaceRequest(spaceID)); err != nil {
			t.Fatalf("Context read failed while paused: %v", err)
		}
		if _, err := f.GetAction(env.ctx, dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID}); err != nil {
			t.Fatalf("GetAction read failed while paused: %v", err)
		}
		if _, err := f.Query(env.ctx, dto4sneatai.QueryRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID)}); err != nil {
			t.Fatalf("Query read failed while paused: %v", err)
		}
	})

	t.Run("client_held_draft", func(t *testing.T) {
		env := setupPauseEnv(t)
		f := env.newFacade(true, nil)
		actionID := "act_ac2cli01"
		before, beforeExists := env.snapshotAction(t, actionID)
		env.recDB.reset()
		env.ports.resetCalls()

		sem := scheduleWithExceptionSemantic()
		_, err := f.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: actionID},
			Utterance:     "Vasilisa basketball every Saturday at 10am, this Saturday at 12",
			Semantic:      &sem,
		})
		assertRetryablePauseErr(t, err)

		if len(env.ports.calendarCalls) != 0 {
			t.Fatalf("expected zero calendar calls, got %v", env.ports.calendarCalls)
		}
		if len(env.recDB.writes) != 0 {
			t.Fatalf("expected zero DB writes on paused client-held create, got %v", env.recDB.writes)
		}
		after, afterExists := env.snapshotAction(t, actionID)
		if afterExists != beforeExists || !reflect.DeepEqual(after, before) {
			t.Fatalf("stored action state changed on paused client-held create: exists %v->%v, %+v", beforeExists, afterExists, after)
		}
	})
}

func TestAC2_PausedAmendRefusesBeforeFirstSideEffect(t *testing.T) {
	t.Run("server_held_amend", func(t *testing.T) {
		env := setupPauseEnv(t)
		unpaused := env.newFacade(false, nil)

		baseSem := actionspec.Semantic{
			Kind: actionspec.KindSchedule,
			Schedule: &actionspec.Schedule{
				Activity: &actionspec.Text{Text: "basketball"},
				Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}},
				Repeats:  actionspec.RepeatWeekly,
				Slots:    []actionspec.Slot{{Weekday: "sa", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
			},
		}
		created, err := unpaused.CreateAction(env.ctx, dto4sneatai.CreateActionRequest{
			SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
			Semantic:     baseSem,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := unpaused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		}); err != nil {
			t.Fatal(err)
		}

		// Patch with both a slot change and a new exception so we also prove
		// UpdateSlot is NOT executed before refusing.
		if _, err := unpaused.PatchAction(env.ctx, dto4sneatai.PatchActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
			Utterance:     "move Saturday to 11am and this Saturday to 12pm",
			Patch: actionspec.Semantic{
				Schedule: &actionspec.Schedule{
					Slots:      []actionspec.Slot{{Weekday: "sa", Time: "11:00"}},
					Exceptions: []actionspec.Exception{{Weekday: "sa", Time: "12:00"}},
				},
			},
		}); err != nil {
			t.Fatal(err)
		}

		before, exists := env.snapshotAction(t, created.ActionID)
		if !exists {
			t.Fatal("expected action before paused amend")
		}
		env.recDB.reset()
		env.ports.resetCalls()

		paused := env.newFacade(true, nil)
		_, err = paused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		})
		assertRetryablePauseErr(t, err)

		if len(env.ports.calendarCalls) != 0 {
			t.Fatalf("expected zero calendar calls on paused amend, got %v", env.ports.calendarCalls)
		}
		if len(env.recDB.writes) != 0 {
			t.Fatalf("expected zero DB writes on paused amend, got %v", env.recDB.writes)
		}
		after, exists := env.snapshotAction(t, created.ActionID)
		if !exists || !reflect.DeepEqual(after, before) {
			t.Fatalf("stored action/history/receipt changed on paused amend:\nbefore=%+v\nafter =%+v", before, after)
		}
	})

	t.Run("client_held_amend", func(t *testing.T) {
		env := setupPauseEnv(t)
		unpaused := env.newFacade(false, nil)
		actionID := "act_ac2amd01"

		baseSem := actionspec.Semantic{
			Kind: actionspec.KindSchedule,
			Schedule: &actionspec.Schedule{
				Activity: &actionspec.Text{Text: "basketball"},
				Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}},
				Repeats:  actionspec.RepeatWeekly,
				Slots:    []actionspec.Slot{{Weekday: "sa", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
			},
		}
		if _, err := unpaused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: actionID},
			Semantic:      &baseSem,
		}); err != nil {
			t.Fatal(err)
		}

		before, exists := env.snapshotAction(t, actionID)
		if !exists {
			t.Fatal("expected action before paused client-held amend")
		}
		env.recDB.reset()
		env.ports.resetCalls()

		amendSem := actionspec.Merge(baseSem, actionspec.Semantic{
			Schedule: &actionspec.Schedule{
				Slots:      []actionspec.Slot{{Weekday: "sa", Time: "11:00"}},
				Exceptions: []actionspec.Exception{{Weekday: "sa", Time: "12:00"}},
			},
		})
		paused := env.newFacade(true, nil)
		_, err := paused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: actionID},
			Utterance:     "move Saturday to 11am and this Saturday to 12pm",
			Semantic:      &amendSem,
		})
		assertRetryablePauseErr(t, err)

		if len(env.ports.calendarCalls) != 0 {
			t.Fatalf("expected zero calendar calls on paused client-held amend, got %v", env.ports.calendarCalls)
		}
		if len(env.recDB.writes) != 0 {
			t.Fatalf("expected zero DB writes on paused client-held amend, got %v", env.recDB.writes)
		}
		after, exists := env.snapshotAction(t, actionID)
		if !exists || !reflect.DeepEqual(after, before) {
			t.Fatalf("stored action/history/receipt changed on paused client-held amend:\nbefore=%+v\nafter =%+v", before, after)
		}
	})
}

func TestAC3_PausedAmendAlreadyAppliedExceptionsSucceedsAndNewExceptionRefuses(t *testing.T) {
	env := setupPauseEnv(t)
	unpaused := env.newFacade(false, nil)
	actionID := "act_ac3amd01"

	// 1. Create and commit base recurring schedule while unpaused.
	sem := actionspec.Semantic{
		Kind: actionspec.KindSchedule,
		Schedule: &actionspec.Schedule{
			Activity: &actionspec.Text{Text: "basketball"},
			Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}},
			Repeats:  actionspec.RepeatWeekly,
			Slots:    []actionspec.Slot{{Weekday: "sa", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
		},
	}
	if _, err := unpaused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: actionID},
		Semantic:      &sem,
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Apply exception E1 via amend while unpaused so it is recorded in prev.Entities.
	sem = actionspec.Merge(sem, actionspec.Semantic{
		Schedule: &actionspec.Schedule{
			Exceptions: []actionspec.Exception{{Weekday: "sa", Time: "12:00"}},
		},
	})
	if _, err := unpaused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: actionID},
		Semantic:      &sem,
	}); err != nil {
		t.Fatal(err)
	}
	if env.ports.adjustOccurrenceCalls != 1 {
		t.Fatalf("expected 1 adjustment applied earlier, got %d", env.ports.adjustOccurrenceCalls)
	}

	// 3. Pause: amend slot time while keeping only already-applied exception E1 -> MUST SUCCEED with 0 AdjustOccurrence calls.
	env.recDB.reset()
	env.ports.resetCalls()
	paused := env.newFacade(true, nil)

	semSlotOnly := actionspec.Merge(sem, actionspec.Semantic{
		Schedule: &actionspec.Schedule{
			Slots: []actionspec.Slot{{Weekday: "sa", Time: "11:00"}},
		},
	})
	resp, err := paused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: actionID},
		Semantic:      &semSlotOnly,
	})
	if err != nil {
		t.Fatalf("amend with only already-applied exceptions must succeed while paused: %v", err)
	}
	if resp.Idempotent {
		t.Fatal("expected non-idempotent slot amend commit")
	}
	if env.ports.updateSlotCalls != 1 {
		t.Fatalf("expected 1 UpdateSlot call, got %d", env.ports.updateSlotCalls)
	}
	if env.ports.adjustOccurrenceCalls != 0 {
		t.Fatalf("expected 0 AdjustOccurrence calls, got %d", env.ports.adjustOccurrenceCalls)
	}

	// 4. Pause: amend adding one NEW exception E2 alongside already-applied E1 -> MUST REFUSE with zero side effects.
	before, _ := env.snapshotAction(t, actionID)
	env.recDB.reset()
	env.ports.resetCalls()

	semNewEx := actionspec.Merge(semSlotOnly, actionspec.Semantic{
		Schedule: &actionspec.Schedule{
			Exceptions: []actionspec.Exception{{Weekday: "sa", Date: "2026-09-19", Time: "13:00"}},
		},
	})
	_, err = paused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: actionID},
		Semantic:      &semNewEx,
	})
	assertRetryablePauseErr(t, err)
	if len(env.ports.calendarCalls) != 0 {
		t.Fatalf("expected zero calendar calls when new exception refused, got %v", env.ports.calendarCalls)
	}
	if len(env.recDB.writes) != 0 {
		t.Fatalf("expected zero DB writes when new exception refused, got %v", env.recDB.writes)
	}
	after, _ := env.snapshotAction(t, actionID)
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("action record changed on paused new-exception refusal")
	}
}

func TestAC4_PausedAllowsScheduleWithoutExceptionsAndAllOtherKinds(t *testing.T) {
	cases := []struct {
		name     string
		kind     actionspec.Kind
		actionID string
		semantic actionspec.Semantic
	}{
		{
			name:     "schedule_without_exceptions",
			kind:     actionspec.KindSchedule,
			actionID: "act_ac4sched",
			semantic: actionspec.Semantic{
				Kind: actionspec.KindSchedule,
				Schedule: &actionspec.Schedule{
					Activity: &actionspec.Text{Text: "swimming"},
					Contacts: []actionspec.ContactRef{{Mention: "Alice"}},
					Repeats:  actionspec.RepeatWeekly,
					Slots:    []actionspec.Slot{{Weekday: "mo", Time: "17:00", Repeats: actionspec.RepeatWeekly}},
				},
			},
		},
		{
			name:     "buy",
			kind:     actionspec.KindBuy,
			actionID: "act_ac4buy01",
			semantic: actionspec.Semantic{
				Kind:       actionspec.KindBuy,
				Operations: []actionspec.Operation{{Objects: []actionspec.Text{{Text: "milk"}}}},
			},
		},
		{
			name:     "birthday",
			kind:     actionspec.KindBirthday,
			actionID: "act_ac4bday1",
			semantic: actionspec.Semantic{
				Kind: actionspec.KindBirthday,
				Birthday: &actionspec.Birthday{
					Contact: &actionspec.ContactRef{Mention: "Vanya"},
					Date:    &actionspec.DateRef{Weekday: "fr"},
					Year:    2015,
				},
			},
		},
		{
			name:     "clear",
			kind:     actionspec.KindClear,
			actionID: "act_ac4clr01",
			semantic: actionspec.Semantic{
				Kind:       actionspec.KindClear,
				Operations: []actionspec.Operation{{ListID: "buy!groceries"}},
			},
		},
	}

	covered := map[actionspec.Kind]bool{}
	for _, tc := range cases {
		covered[tc.kind] = true
		t.Run(tc.name, func(t *testing.T) {
			env := setupPauseEnv(t)
			paused := env.newFacade(true, nil)
			sem := tc.semantic.Clone()
			resp, err := paused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
				ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: tc.actionID},
				Semantic:      &sem,
			})
			if err != nil {
				t.Fatalf("kind %s failed while paused: %v", tc.kind, err)
			}
			if resp.Status != dbo4sneatai.StatusCommitted {
				t.Fatalf("expected committed status, got %s", resp.Status)
			}
			if env.ports.adjustOccurrenceCalls != 0 {
				t.Fatalf("expected 0 AdjustOccurrence calls, got %d", env.ports.adjustOccurrenceCalls)
			}
		})
	}
	for _, k := range actionspec.KnownKinds {
		if !covered[k] {
			t.Fatalf("AC4 table test did not cover action kind %q", k)
		}
	}
}

func TestAC5_PausedIdempotentRepeatReturnsStoredResultWithoutWrites(t *testing.T) {
	t.Run("server_held", func(t *testing.T) {
		env := setupPauseEnv(t)
		unpaused := env.newFacade(false, nil)

		created, err := unpaused.CreateAction(env.ctx, dto4sneatai.CreateActionRequest{
			SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
			Semantic:     scheduleWithExceptionSemantic(),
		})
		if err != nil {
			t.Fatal(err)
		}
		req := dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: created.ActionID},
		}
		first, err := unpaused.CommitAction(env.ctx, req)
		if err != nil {
			t.Fatal(err)
		}

		before, _ := env.snapshotAction(t, created.ActionID)
		env.recDB.reset()
		env.ports.resetCalls()

		paused := env.newFacade(true, nil)
		second, err := paused.CommitAction(env.ctx, req)
		if err != nil {
			t.Fatalf("idempotent repeat must succeed while paused: %v", err)
		}
		if !second.Idempotent {
			t.Fatal("expected Idempotent == true")
		}
		if !reflect.DeepEqual(second.Result, first.Result) || second.Reply != first.Reply || second.Status != first.Status {
			t.Fatalf("stored result mismatch:\nfirst =%+v\nsecond=%+v", first, second)
		}
		if len(env.recDB.writes) != 0 {
			t.Fatalf("expected zero DB writes on idempotent repeat, got %v", env.recDB.writes)
		}
		if len(env.ports.calendarCalls) != 0 {
			t.Fatalf("expected zero calendar calls on idempotent repeat, got %v", env.ports.calendarCalls)
		}
		after, _ := env.snapshotAction(t, created.ActionID)
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("stored action changed on idempotent repeat")
		}
	})

	t.Run("client_held", func(t *testing.T) {
		env := setupPauseEnv(t)
		unpaused := env.newFacade(false, nil)
		sem := scheduleWithExceptionSemantic()
		req := dto4sneatai.CommitActionRequest{
			ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac5cli01"},
			Semantic:      &sem,
		}
		first, err := unpaused.CommitAction(env.ctx, req)
		if err != nil {
			t.Fatal(err)
		}

		before, _ := env.snapshotAction(t, req.ActionID)
		env.recDB.reset()
		env.ports.resetCalls()

		paused := env.newFacade(true, nil)
		second, err := paused.CommitAction(env.ctx, req)
		if err != nil {
			t.Fatalf("client-held idempotent repeat must succeed while paused: %v", err)
		}
		if !second.Idempotent {
			t.Fatal("expected Idempotent == true")
		}
		if !reflect.DeepEqual(second.Result, first.Result) || second.Reply != first.Reply || second.Status != first.Status {
			t.Fatalf("stored result mismatch:\nfirst =%+v\nsecond=%+v", first, second)
		}
		if len(env.recDB.writes) != 0 {
			t.Fatalf("expected zero DB writes on client-held idempotent repeat, got %v", env.recDB.writes)
		}
		if len(env.ports.calendarCalls) != 0 {
			t.Fatalf("expected zero calendar calls on client-held idempotent repeat, got %v", env.ports.calendarCalls)
		}
		after, _ := env.snapshotAction(t, req.ActionID)
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("stored action changed on client-held idempotent repeat")
		}
	})
}

func TestAC6_RefuseWhilePausedThenUnpauseSucceedsExactlyOnce(t *testing.T) {
	env := setupPauseEnv(t)
	sem := actionspec.Semantic{
		Kind: actionspec.KindSchedule,
		Schedule: &actionspec.Schedule{
			Activity: &actionspec.Text{Text: "basketball"},
			Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}},
			Repeats:  actionspec.RepeatWeekly,
			Slots:    []actionspec.Slot{{Weekday: "sa", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
			Exceptions: []actionspec.Exception{
				{Weekday: "sa", Date: "2026-09-12", Time: "12:00"},
				{Weekday: "sa", Date: "2026-09-19", Time: "13:00"},
			},
		},
	}
	req := dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac6rec01"},
		Semantic:      &sem,
	}

	// 1. Paused -> refused with zero side effects.
	paused := env.newFacade(true, nil)
	_, err := paused.CommitAction(env.ctx, req)
	assertRetryablePauseErr(t, err)
	if env.ports.createHappeningCalls != 0 || env.ports.adjustOccurrenceCalls != 0 {
		t.Fatalf("expected 0 calendar calls while paused, got create=%d adjust=%d", env.ports.createHappeningCalls, env.ports.adjustOccurrenceCalls)
	}
	if len(env.recDB.writes) != 0 {
		t.Fatalf("expected 0 DB writes while paused, got %v", env.recDB.writes)
	}

	// 2. Unpause -> same request succeeds with exactly 1 create and 1 AdjustOccurrence per exception (2).
	unpaused := env.newFacade(false, nil)
	first, err := unpaused.CommitAction(env.ctx, req)
	if err != nil {
		t.Fatalf("expected success after unpause, got %v", err)
	}
	if first.Idempotent || first.Status != dbo4sneatai.StatusCommitted {
		t.Fatalf("unexpected first commit response: %+v", first)
	}
	if env.ports.createHappeningCalls != 1 || env.ports.adjustOccurrenceCalls != 2 {
		t.Fatalf("expected 1 create and 2 adjustments, got create=%d adjust=%d", env.ports.createHappeningCalls, env.ports.adjustOccurrenceCalls)
	}

	// 3. Repeat again -> idempotent, zero further calls.
	env.recDB.reset()
	second, err := unpaused.CommitAction(env.ctx, req)
	if err != nil {
		t.Fatalf("repeat after unpause failed: %v", err)
	}
	if !second.Idempotent || !reflect.DeepEqual(second.Result, first.Result) {
		t.Fatalf("expected idempotent stored result, got %+v", second)
	}
	if env.ports.createHappeningCalls != 1 || env.ports.adjustOccurrenceCalls != 2 {
		t.Fatalf("repeat must not make further calendar calls: create=%d adjust=%d", env.ports.createHappeningCalls, env.ports.adjustOccurrenceCalls)
	}
	if len(env.recDB.writes) != 0 {
		t.Fatalf("repeat must not write to DB, got %v", env.recDB.writes)
	}
}

func TestAC7_InProcessChatPausedThroughSharedFacade(t *testing.T) {
	for _, tc := range []struct {
		lang      string
		utterance string
	}{
		{lang: i18n4sneatai.EN, utterance: "Vasilisa has basketball every Saturday at 10am, this Saturday at 12"},
		{lang: i18n4sneatai.RU, utterance: "У Василисы баскетбол каждую субботу в 10, в эту субботу в 12"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			env := setupPauseEnv(t)
			client := &scriptedClient{texts: []string{
				fmt.Sprintf(`{"semantic":{"kind":"schedule","schedule":{"activity":{"text":"basketball","language":%q},"contacts":[{"mention":"Vasilisa"}],"repeats":"weekly","slots":[{"weekday":"sa","time":"10:00","repeats":"weekly"}],"exceptions":[{"weekday":"sa","time":"12:00"}]}},"language":%q}`, tc.lang, tc.lang),
			}}
			runner := gateway.New(client, gateway.Options{})
			f := env.newFacade(true, runner)
			runner.BindProtocol(f)

			resp, err := f.SendMessage(env.ctx, dto4sneatai.ChatSendRequest{
				SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID),
				Text:         tc.utterance,
				Language:     tc.lang,
			})
			if err != nil {
				t.Fatalf("SendMessage must reply gracefully when paused, got error: %v", err)
			}
			wantReply := i18n4sneatai.T(tc.lang, i18n4sneatai.KeyOccurrenceEditsPaused)
			if resp.Reply != wantReply {
				t.Fatalf("reply = %q, want %q", resp.Reply, wantReply)
			}
			if len(resp.Links) != 0 {
				t.Fatalf("expected no links when nothing was saved, got %v", resp.Links)
			}
			if len(env.ports.calendarCalls) != 0 {
				t.Fatalf("expected zero calendar calls when paused in chat, got %v", env.ports.calendarCalls)
			}
		})
	}
}

func TestAC8_PausedRefusalIssuesNoExtraQueries(t *testing.T) {
	// Measure queries of a normal (unpaused) commit.
	normalEnv := setupPauseEnv(t)
	normalFacade := normalEnv.newFacade(false, nil)
	semNormal := scheduleWithExceptionSemantic()
	normalEnv.recDB.reset()
	if _, err := normalFacade.CommitAction(normalEnv.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac8norm1"},
		Semantic:      &semNormal,
	}); err != nil {
		t.Fatal(err)
	}
	normalQueryCount := len(normalEnv.recDB.queries)

	// Paused create refusal must issue no queries beyond a normal commit.
	pausedEnv := setupPauseEnv(t)
	pausedFacade := pausedEnv.newFacade(true, nil)
	semPaused := scheduleWithExceptionSemantic()
	pausedEnv.recDB.reset()
	_, err := pausedFacade.CommitAction(pausedEnv.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac8pau01"},
		Semantic:      &semPaused,
	})
	assertRetryablePauseErr(t, err)
	if len(pausedEnv.recDB.queries) > normalQueryCount {
		t.Fatalf("paused create issued %d queries (> normal %d): %v", len(pausedEnv.recDB.queries), normalQueryCount, pausedEnv.recDB.queries)
	}

	// Paused amend refusal must also issue no queries beyond a normal commit.
	unpaused := pausedEnv.newFacade(false, nil)
	baseSem := actionspec.Semantic{
		Kind: actionspec.KindSchedule,
		Schedule: &actionspec.Schedule{
			Activity: &actionspec.Text{Text: "basketball"},
			Contacts: []actionspec.ContactRef{{Mention: "Vasilisa"}},
			Repeats:  actionspec.RepeatWeekly,
			Slots:    []actionspec.Slot{{Weekday: "sa", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
		},
	}
	if _, err := unpaused.CommitAction(pausedEnv.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac8amd01"},
		Semantic:      &baseSem,
	}); err != nil {
		t.Fatal(err)
	}
	amendSem := actionspec.Merge(baseSem, actionspec.Semantic{
		Schedule: &actionspec.Schedule{
			Exceptions: []actionspec.Exception{{Weekday: "sa", Time: "12:00"}},
		},
	})
	pausedEnv.recDB.reset()
	_, err = pausedFacade.CommitAction(pausedEnv.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac8amd01"},
		Semantic:      &amendSem,
	})
	assertRetryablePauseErr(t, err)
	if len(pausedEnv.recDB.queries) > normalQueryCount {
		t.Fatalf("paused amend issued %d queries (> normal %d): %v", len(pausedEnv.recDB.queries), normalQueryCount, pausedEnv.recDB.queries)
	}
}

func TestPausedCommit_InvalidCandidateStillFailsValidation(t *testing.T) {
	// A schedule with an exception that is missing required fields (!v.CanCommit)
	// would never call AdjustOccurrence, so it still returns ErrNotCommittable.
	env := setupPauseEnv(t)
	paused := env.newFacade(true, nil)
	incomplete := actionspec.Semantic{
		Kind: actionspec.KindSchedule,
		Schedule: &actionspec.Schedule{
			// Missing activity and contact -> !v.CanCommit
			Slots:      []actionspec.Slot{{Weekday: "sa", Time: "10:00", Repeats: actionspec.RepeatWeekly}},
			Exceptions: []actionspec.Exception{{Weekday: "sa", Time: "12:00"}},
		},
	}
	_, err := paused.CommitAction(env.ctx, dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_incomp01"},
		Semantic:      &incomplete,
	})
	if err == nil || errors.Is(err, ErrOccurrenceEditsPaused) || !strings.Contains(err.Error(), ErrNotCommittable.Error()) {
		t.Fatalf("expected ErrNotCommittable for invalid candidate even while paused, got %v", err)
	}
}

// A completed request stays answerable while paused even when a later candidate
// that could not be committed is stored under the same action ID.
func TestAC5_PausedRepeatAfterUncommittableCandidateReturnsStoredResult(t *testing.T) {
	env := setupPauseEnv(t)
	unpaused := env.newFacade(false, nil)
	completed := scheduleWithExceptionSemantic()
	incomplete := scheduleWithExceptionSemantic()
	incomplete.Schedule.Slots = []actionspec.Slot{{Time: "10:00"}}
	req := dto4sneatai.CommitActionRequest{
		ActionRequest: dto4sneatai.ActionRequest{SpaceRequest: dto4spaceus.NewSpaceRequest(spaceID), ActionID: "act_ac5cli02"},
		Semantic:      &completed,
	}
	first, err := unpaused.CommitAction(env.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	other := req
	other.Semantic = &incomplete
	if _, err = unpaused.CommitAction(env.ctx, other); err == nil || !strings.Contains(err.Error(), ErrNotCommittable.Error()) {
		t.Fatalf("expected the second candidate to need input, got %v", err)
	}
	env.ports.resetCalls()

	repeat, err := env.newFacade(true, nil).CommitAction(env.ctx, req)
	if err != nil {
		t.Fatalf("repeat of a completed request must succeed while paused: %v", err)
	}
	if !repeat.Idempotent || !reflect.DeepEqual(repeat.Result, first.Result) {
		t.Fatalf("stored result mismatch:\nfirst =%+v\nrepeat=%+v", first, repeat)
	}
	if len(env.ports.calendarCalls) != 0 {
		t.Fatalf("expected zero calendar calls, got %v", env.ports.calendarCalls)
	}
}
