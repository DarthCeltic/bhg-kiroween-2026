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

func TestSyntheticAcceptedPlanReadbackSurvivesPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-accepted-plan.sqlcipher")
	key := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertPassportSQLCipherSyntheticStatus(t, ctx, store)
	ownerA := householdPlanTestOwnerID("accepted-plan-sqlcipher-owner-a")
	ownerB := householdPlanTestOwnerID("accepted-plan-sqlcipher-owner-b")
	repositoryA, err := newAcceptedPlanRepositoryAdapterForOwner(store, ownerA)
	if err != nil {
		t.Fatalf("new owner A repository: %v", err)
	}
	repositoryB, err := newAcceptedPlanRepositoryAdapterForOwner(store, ownerB)
	if err != nil {
		t.Fatalf("new owner B repository: %v", err)
	}
	initial, err := repositoryA.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.StoreRevision != 0 || initial.PlanRevision != 0 {
		t.Fatalf("initial snapshot = %+v, error %v; want identified empty synthetic plan", initial, err)
	}
	plan := syntheticAcceptedPlanFixture()
	written, err := repositoryA.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, plan)
	if err != nil {
		t.Fatalf("Save(synthetic accepted plan): %v", err)
	}
	if written.Snapshot.Current == nil || written.Snapshot.Current.PlanID != plan.PlanID || written.Receipt.Digest != written.Snapshot.Digest ||
		written.Receipt.CommittedStoreRevision != written.Snapshot.PlanStoreRevision || written.Receipt.PlanRevision != written.Snapshot.PlanRevision ||
		written.Snapshot.StoreRevision != 1 || len(written.Snapshot.History) != 1 {
		t.Fatalf("write receipt = %+v for snapshot %+v; want exact typed-plan readback", written.Receipt, written.Snapshot)
	}
	ownerBReadback, err := repositoryB.Snapshot(ctx)
	if err != nil || ownerBReadback.Current != nil || ownerBReadback.PlanRevision != 0 || ownerBReadback.OwnerBinding == written.Snapshot.OwnerBinding {
		t.Fatalf("owner B Snapshot(after owner A save) = %+v, error %v; want owner A plan withheld", ownerBReadback, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close SQLCipher store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertPassportSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopenedA, err := newAcceptedPlanRepositoryAdapterForOwner(reopenedStore, ownerA)
	if err != nil {
		t.Fatalf("new owner A repository after reopen: %v", err)
	}
	reopenedB, err := newAcceptedPlanRepositoryAdapterForOwner(reopenedStore, ownerB)
	if err != nil {
		t.Fatalf("new owner B repository after reopen: %v", err)
	}
	readback, err := reopenedA.Snapshot(ctx)
	if err != nil || readback.OwnerBinding != written.Receipt.OwnerBinding || readback.StoreID != written.Receipt.StoreID ||
		readback.PlanStoreRevision != written.Receipt.CommittedStoreRevision || readback.PlanRevision != written.Receipt.PlanRevision ||
		readback.Digest != written.Receipt.Digest || readback.Current == nil || !reflect.DeepEqual(*readback.Current, plan) || len(readback.History) != 1 {
		t.Fatalf("Snapshot(after SQLCipher reopen) = %+v, error %v; want exact owner-bound plan and receipt", readback, err)
	}
	ownerBAfterReopen, err := reopenedB.Snapshot(ctx)
	if err != nil || ownerBAfterReopen.Current != nil || ownerBAfterReopen.PlanRevision != 0 || ownerBAfterReopen.OwnerBinding == readback.OwnerBinding {
		t.Fatalf("owner B Snapshot(after reopen) = %+v, error %v; want no owner A data", ownerBAfterReopen, err)
	}
	if _, err := reopenedA.Save(ctx, readback.StoreID, readback.StoreRevision, 0, plan); !errors.Is(err, agentcontext.ErrAcceptedPlanStale) {
		t.Fatalf("Save(stale plan revision after SQLCipher reopen) error = %v, want ErrAcceptedPlanStale", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
}
