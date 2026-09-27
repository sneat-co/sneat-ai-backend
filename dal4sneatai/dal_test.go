package dal4sneatai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/adapters/dalgo2memory"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
)

type fakeTx struct {
	dal.ReadwriteTransaction
	existsFn func(ctx context.Context, key *dalrecord.Key) (bool, error)
	getFn    func(ctx context.Context, record dalrecord.Record) error
}

func (f fakeTx) Exists(ctx context.Context, key *dalrecord.Key) (bool, error) {
	if f.existsFn != nil {
		return f.existsFn(ctx, key)
	}
	return f.ReadwriteTransaction.Exists(ctx, key)
}

func (f fakeTx) Get(ctx context.Context, record dalrecord.Record) error {
	if f.getFn != nil {
		return f.getFn(ctx, record)
	}
	return f.ReadwriteTransaction.Get(ctx, record)
}

func TestQueryCommittedActions(t *testing.T) {
	db := dalgo2memory.New(dalgo2memory.FirestoreProfile())
	ctx := context.Background()
	now := time.Now()
	// Firestore forbids reads after writes in one transaction, so IDs are
	// generated (a read) in their own transaction before the inserts.
	for _, st := range []dbo4sneatai.Status{dbo4sneatai.StatusCommitted, dbo4sneatai.StatusDraft} {
		err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			id, err := NewActionID(ctx, tx, "sp1")
			if err != nil {
				return err
			}
			e := NewActionEntry("sp1", id)
			e.Data.Status, e.Data.CreatedAt, e.Data.CreatedBy = st, now, "u1"
			return tx.Insert(ctx, e.Record)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := error(nil)
	err = db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
		records, err := QueryCommittedActions(ctx, tx, "sp1", 10)
		if err != nil {
			return err
		}
		if len(records) != 1 {
			t.Fatalf("expected 1 committed record, got %d", len(records))
		}
		if _, ok := records[0].Data().(*dbo4sneatai.ActionDbo); !ok || records[0].Key().ID.(string) == "" {
			t.Fatalf("bad record %v", records[0])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestActionsAndConversations(t *testing.T) {
	db := dalgo2memory.New(dalgo2memory.FirestoreProfile())
	ctx := context.Background()
	now := time.Now()
	spaceID := coretypes.SpaceID("sp1")

	var actID, convID string

	// Phase 1: Read/Generate IDs and then insert records
	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		// Test GetAction (not found)
		if _, err := GetAction(ctx, tx, spaceID, "act_nonexistent"); !dalrecord.IsNotFound(err) {
			t.Fatalf("expected not found error, got %v", err)
		}

		var err error
		actID, err = NewActionID(ctx, tx, spaceID)
		if err != nil {
			return err
		}

		convID, err = NewConversationID(ctx, tx, spaceID)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(convID, "conv_") {
			t.Fatalf("expected conv_ prefix, got %s", convID)
		}

		// Test GetConversation (not found)
		if _, err = GetConversation(ctx, tx, spaceID, convID); !dalrecord.IsNotFound(err) {
			t.Fatalf("expected not found, got %v", err)
		}

		// Test GetAndCreateConversation (creates new)
		convEntry, err := GetAndCreateConversation(ctx, tx, spaceID, convID, now, "u1")
		if err != nil {
			return err
		}
		if convEntry.Data.CreatedBy != "u1" {
			t.Fatalf("expected createdBy u1, got %s", convEntry.Data.CreatedBy)
		}
		if err := tx.Insert(ctx, convEntry.Record); err != nil {
			return err
		}

		actEntry := NewActionEntry(spaceID, actID)
		actEntry.Data.Status = dbo4sneatai.StatusDraft
		actEntry.Data.CreatedAt, actEntry.Data.CreatedBy = now, "u1"
		if err := tx.Insert(ctx, actEntry.Record); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Phase 2: Read existing records in new transaction
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		act, err := GetAction(ctx, tx, spaceID, actID)
		if err != nil {
			t.Fatalf("expected action found, got %v", err)
		}
		if act.ID != actID {
			t.Fatalf("expected actID %s, got %s", actID, act.ID)
		}

		conv, err := GetConversation(ctx, tx, spaceID, convID)
		if err != nil {
			t.Fatalf("expected conversation found, got %v", err)
		}
		if conv.ID != convID {
			t.Fatalf("expected convID %s, got %s", convID, conv.ID)
		}

		// Test GetAndCreateConversation on existing record
		existingConv, err := GetAndCreateConversation(ctx, tx, spaceID, convID, now, "u1")
		if err != nil {
			t.Fatalf("expected found existing conversation, got %v", err)
		}
		if existingConv.ID != convID {
			t.Fatalf("expected existing convID %s, got %s", convID, existingConv.ID)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFakeTxErrors(t *testing.T) {
	db := dalgo2memory.New(dalgo2memory.FirestoreProfile())
	ctx := context.Background()
	spaceID := coretypes.SpaceID("sp1")
	now := time.Now()

	err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		// NewActionID with Exists error
		fTx := fakeTx{
			ReadwriteTransaction: tx,
			existsFn: func(ctx context.Context, key *dalrecord.Key) (bool, error) {
				return false, errors.New("exists failed")
			},
		}
		if _, err := NewActionID(ctx, fTx, spaceID); err == nil {
			t.Fatal("expected error from Exists")
		}

		// NewActionID when ID always exists (exhaust 10 attempts)
		fTxAlwaysExists := fakeTx{
			ReadwriteTransaction: tx,
			existsFn: func(ctx context.Context, key *dalrecord.Key) (bool, error) {
				return true, nil
			},
		}
		if _, err := NewActionID(ctx, fTxAlwaysExists, spaceID); err == nil || !strings.Contains(err.Error(), "unique action ID") {
			t.Fatalf("expected unique action ID error, got %v", err)
		}

		// NewConversationID with Exists error
		if _, err := NewConversationID(ctx, fTx, spaceID); err == nil {
			t.Fatal("expected error from Exists")
		}

		// NewConversationID when ID always exists
		if _, err := NewConversationID(ctx, fTxAlwaysExists, spaceID); err == nil || !strings.Contains(err.Error(), "unique conversation ID") {
			t.Fatalf("expected unique conversation ID error, got %v", err)
		}

		// GetAndCreateConversation with Get error other than not-found
		fTxGetError := fakeTx{
			ReadwriteTransaction: tx,
			getFn: func(ctx context.Context, record dalrecord.Record) error {
				return errors.New("db read failure")
			},
		}
		if _, err := GetAndCreateConversation(ctx, fTxGetError, spaceID, "c1", now, "u1"); err == nil {
			t.Fatal("expected error from Get")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRunSpaceWorker(t *testing.T) {
	db := dalgo2memory.New(dalgo2memory.FirestoreProfile())
	facade.SetDefaultSneatDBProvider(func(context.Context) (dal.DB, error) { return db, nil })
	ctx := context.Background()
	now := time.Now()
	spaceID := coretypes.SpaceID("sp1")
	userID := "u1"

	space := dbo4spaceus.NewSpaceEntry(spaceID)
	space.Data.Type = coretypes.SpaceTypeFamily
	space.Data.Title = "Test family"
	space.Data.Status = dbmodels.StatusActive
	space.Data.CreatedAt, space.Data.CreatedBy = now, userID
	space.Data.IncreaseVersion(now, userID)
	space.Data.UserIDs = []string{userID}
	if err := space.Data.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Insert(ctx, space.Record)
	}); err != nil {
		t.Fatal(err)
	}

	userCtx := facade.NewContextWithUserID(ctx, userID)
	called := false
	err := RunSpaceWorker(userCtx, dto4spaceus.NewSpaceRequest(spaceID), func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *SpaceWorkerParams) error {
		called = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("expected worker to be called")
	}
}
