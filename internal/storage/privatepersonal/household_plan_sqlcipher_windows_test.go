//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSyntheticHouseholdPlanReadbackSurvivesPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-household-plan.sqlcipher")
	key := bytes.Repeat([]byte{0x5c}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	store, connector := openPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertPassportSQLCipherSyntheticStatus(t, ctx, store)
	ownerA := householdPlanTestOwnerID("sqlcipher-fixture-owner-a")
	ownerB := householdPlanTestOwnerID("sqlcipher-fixture-owner-b")
	repositoryA, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(store, ownerA)
	if err != nil {
		t.Fatalf("new owner A household plan repository: %v", err)
	}
	repositoryB, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(store, ownerB)
	if err != nil {
		t.Fatalf("new owner B household plan repository: %v", err)
	}
	initial, err := repositoryA.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.StoreRevision != 0 || initial.PlanRevision != 0 {
		t.Fatalf("initial snapshot = %+v, error %v; want identified empty synthetic plan", initial, err)
	}
	plan := syntheticHouseholdPlanFixture()
	written, err := repositoryA.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, plan)
	if err != nil {
		t.Fatalf("Save(synthetic household plan): %v", err)
	}
	if written.Receipt.Digest != written.Snapshot.Digest || written.Receipt.CommittedStoreRevision != written.Snapshot.PlanStoreRevision ||
		written.Receipt.PlanRevision != written.Snapshot.PlanRevision || written.Snapshot.StoreRevision != 1 {
		t.Fatalf("write receipt = %+v for snapshot %+v; want exact committed plan receipt", written.Receipt, written.Snapshot)
	}
	ownerBSnapshot, err := repositoryB.Snapshot(ctx)
	if err != nil || ownerBSnapshot.Plan != nil || ownerBSnapshot.PlanRevision != 0 || ownerBSnapshot.OwnerBinding == written.Snapshot.OwnerBinding {
		t.Fatalf("owner B Snapshot(after owner A save) = %+v, error %v; want owner A plan withheld", ownerBSnapshot, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close SQLCipher store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x5c}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertPassportSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopenedA, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(reopenedStore, ownerA)
	if err != nil {
		t.Fatalf("new owner A repository after SQLCipher reopen: %v", err)
	}
	reopenedB, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(reopenedStore, ownerB)
	if err != nil {
		t.Fatalf("new owner B repository after SQLCipher reopen: %v", err)
	}
	readback, err := reopenedA.Snapshot(ctx)
	if err != nil || readback.OwnerBinding != written.Receipt.OwnerBinding || readback.StoreID != written.Receipt.StoreID ||
		readback.PlanStoreRevision != written.Receipt.CommittedStoreRevision || readback.PlanRevision != written.Receipt.PlanRevision ||
		readback.Digest != written.Receipt.Digest || readback.Plan == nil || !reflect.DeepEqual(*readback.Plan, plan) {
		t.Fatalf("Snapshot(after SQLCipher reopen) = %+v, error %v; want exact owner-bound plan and receipt", readback, err)
	}
	ownerBReadback, err := reopenedB.Snapshot(ctx)
	if err != nil || ownerBReadback.Plan != nil || ownerBReadback.PlanRevision != 0 || ownerBReadback.OwnerBinding == readback.OwnerBinding {
		t.Fatalf("owner B Snapshot(after reopen) = %+v, error %v; want no owner A plan disclosure", ownerBReadback, err)
	}
	if _, err := reopenedA.Save(ctx, readback.StoreID, readback.StoreRevision, 0, plan); !errors.Is(err, agentcontext.ErrHouseholdPlanStale) {
		t.Fatalf("Save(stale plan revision after SQLCipher reopen) error = %v, want ErrHouseholdPlanStale", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
}
