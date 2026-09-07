// Package dal4sneatai holds the record keys and transactional worker of the
// Action Protocol. Storage is DALgo; no backend-specific code lives here.
package dal4sneatai

import (
	"context"
	cryptorand "crypto/rand"
	"fmt"
	"reflect"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/sneat-ai-backend/const4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// ActionEntry is an action record with its ID and data.
type ActionEntry = dalrecord.DataWithID[string, *dbo4sneatai.ActionDbo]

// NewActionKey returns the key of an action record.
func NewActionKey(spaceID coretypes.SpaceID, actionID string) *dalrecord.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4sneatai.ExtensionID, const4sneatai.ActionsCollection, actionID)
}

// NewActionEntry returns an empty entry for the given action.
func NewActionEntry(spaceID coretypes.SpaceID, actionID string) ActionEntry {
	key := NewActionKey(spaceID, actionID)
	return dalrecord.NewDataWithID(actionID, key, new(dbo4sneatai.ActionDbo))
}

// SpaceWorkerParams is the module worker params type of this extension.
type SpaceWorkerParams = dal4spaceus.ModuleSpaceWorkerParams[*dbo4sneatai.SneatAISpaceDbo]

// Worker runs inside a transaction with Space membership already verified.
type Worker = func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *SpaceWorkerParams) error

// RunSpaceWorker runs worker in a read-write transaction after verifying the
// caller is a member of the Space.
func RunSpaceWorker(ctx facade.ContextWithUser, request dto4spaceus.SpaceRequest, worker Worker) error {
	return dal4spaceus.RunModuleSpaceWorkerWithUserCtx(ctx, request.SpaceID, const4sneatai.ExtensionID, new(dbo4sneatai.SneatAISpaceDbo), worker)
}

// GetAction loads an action record inside a transaction.
func GetAction(ctx context.Context, tx dal.ReadSession, spaceID coretypes.SpaceID, actionID string) (ActionEntry, error) {
	entry := NewActionEntry(spaceID, actionID)
	if err := tx.Get(ctx, entry.Record); err != nil {
		return entry, err
	}
	return entry, nil
}

const idAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// NewActionID generates a fresh act_xxxxxxxx identifier that does not exist yet.
func NewActionID(ctx context.Context, tx dal.ReadwriteTransaction, spaceID coretypes.SpaceID) (string, error) {
	for attempt := 0; attempt < 10; attempt++ {
		b := make([]byte, 8)
		if _, err := cryptorand.Read(b); err != nil {
			return "", fmt.Errorf("generate action ID: %w", err)
		}
		for i := range b {
			b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
		}
		id := const4sneatai.ActionIDPrefix + string(b)
		exists, err := tx.Exists(ctx, NewActionKey(spaceID, id))
		if err != nil {
			return "", err
		}
		if !exists {
			return id, nil
		}
	}
	return "", fmt.Errorf("could not generate a unique action ID")
}

// QueryCommittedActions returns up to limit committed action records of a Space.
func QueryCommittedActions(ctx context.Context, tx dal.ReadSession, spaceID coretypes.SpaceID, limit int) ([]dalrecord.Record, error) {
	moduleKey := dbo4spaceus.NewSpaceModuleKey(spaceID, const4sneatai.ExtensionID)
	collRef := dal.NewCollectionRef(const4sneatai.ActionsCollection, "", moduleKey)
	q := dal.NewQueryBuilder(dal.From(collRef)).
		WhereField("status", dal.Equal, string(dbo4sneatai.StatusCommitted)).
		Limit(limit).
		SelectIntoRecord(func() dalrecord.Record {
			return dalrecord.NewRecordWithIncompleteKey(const4sneatai.ActionsCollection, reflect.String, new(dbo4sneatai.ActionDbo))
		})
	return dal.ExecuteQueryAndReadAllToRecords(ctx, q, tx)
}
