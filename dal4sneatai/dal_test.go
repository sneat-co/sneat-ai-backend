package dal4sneatai

import (
	"context"
	"testing"
	"time"

	"github.com/dal-go/dalgo/adapters/dalgo2memory"
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
)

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
