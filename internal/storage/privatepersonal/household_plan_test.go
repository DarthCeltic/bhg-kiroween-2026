package privatepersonal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticHouseholdPlanReadbackSurvivesCloseReopenAndScopesOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-household-plan.db")
	firstDB := openTestDatabase(t, databasePath)
	firstStore := openSyntheticStore(t, firstDB)
	status, err := firstStore.Status(ctx)
	if err != nil || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		t.Fatalf("synthetic store status = %+v, error %v; want explicit unqualified fixture status", status, err)
	}
	ownerA := householdPlanTestOwnerID("fixture-owner-a")
	ownerB := householdPlanTestOwnerID("fixture-owner-b")
	repositoryA, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(firstStore, ownerA)
	if err != nil {
		t.Fatalf("new owner A household plan repository: %v", err)
	}
	repositoryB, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(firstStore, ownerB)
	if err != nil {
		t.Fatalf("new owner B household plan repository: %v", err)
	}
	initialA, err := repositoryA.Snapshot(ctx)
	if err != nil || initialA.StoreID == "" || initialA.StoreRevision != 0 || initialA.PlanRevision != 0 || initialA.Plan != nil {
		t.Fatalf("initial owner A snapshot = %+v, error %v; want identified empty plan", initialA, err)
	}
	initialB, err := repositoryB.Snapshot(ctx)
	if err != nil || initialB.StoreID != initialA.StoreID || initialB.OwnerBinding == initialA.OwnerBinding || initialB.Plan != nil {
		t.Fatalf("initial owner B snapshot = %+v, error %v; want same store with an independent empty owner scope", initialB, err)
	}

	plan := syntheticHouseholdPlanFixture()
	firstWrite, err := repositoryA.Save(ctx, initialA.StoreID, initialA.StoreRevision, initialA.PlanRevision, plan)
	if err != nil {
		t.Fatalf("Save(owner A plan): %v", err)
	}
	if firstWrite.Snapshot.StoreRevision != 1 || firstWrite.Snapshot.PlanRevision != 1 || firstWrite.Snapshot.Plan == nil ||
		firstWrite.Snapshot.OwnerBinding != initialA.OwnerBinding || firstWrite.Receipt.OwnerBinding != initialA.OwnerBinding ||
		firstWrite.Receipt.StoreID != firstWrite.Snapshot.StoreID || firstWrite.Receipt.CommittedStoreRevision != firstWrite.Snapshot.PlanStoreRevision ||
		firstWrite.Receipt.PlanRevision != firstWrite.Snapshot.PlanRevision || firstWrite.Receipt.Digest == "" || firstWrite.Receipt.Digest != firstWrite.Snapshot.Digest {
		t.Fatalf("Save(owner A) readback = %+v; want exact owner/store/plan revision and digest receipt", firstWrite)
	}
	if _, err := repositoryA.Save(ctx, "pp-"+strings.Repeat("d", 32), firstWrite.Snapshot.StoreRevision, firstWrite.Snapshot.PlanRevision, plan); !errors.Is(err, agentcontext.ErrHouseholdPlanStoreMismatch) {
		t.Fatalf("Save(wrong store identity) error = %v, want ErrHouseholdPlanStoreMismatch", err)
	}

	ownerBReadback, err := repositoryB.Snapshot(ctx)
	if err != nil || ownerBReadback.StoreRevision != 1 || ownerBReadback.PlanRevision != 0 || ownerBReadback.Plan != nil || ownerBReadback.Digest != "" {
		t.Fatalf("owner B read after owner A save = %+v, error %v; want no disclosure of owner A plan", ownerBReadback, err)
	}
	if _, err := repositoryB.Save(ctx, ownerBReadback.StoreID, ownerBReadback.StoreRevision, firstWrite.Snapshot.PlanRevision, plan); !errors.Is(err, agentcontext.ErrHouseholdPlanStale) {
		t.Fatalf("Save(owner B with owner A plan revision) error = %v, want stale refusal", err)
	}
	if _, err := repositoryA.Save(ctx, initialA.StoreID, initialA.StoreRevision, initialA.PlanRevision, plan); !errors.Is(err, agentcontext.ErrHouseholdPlanStale) {
		t.Fatalf("Save(owner A from stale store snapshot) error = %v, want stale refusal", err)
	}
	if _, err := repositoryA.Save(ctx, firstWrite.Snapshot.StoreID, firstWrite.Snapshot.StoreRevision, 0, plan); !errors.Is(err, agentcontext.ErrHouseholdPlanStale) {
		t.Fatalf("Save(owner A from stale plan revision) error = %v, want stale refusal", err)
	}

	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}
	if err := firstDB.Close(); err != nil {
		t.Fatalf("close first database: %v", err)
	}

	// The test-only SQLite backend proves typed persistence/readback behavior
	// across an actual close/reopen. It does not qualify the SQLCipher product
	// engine, broker key custody, or installed-host owner isolation.
	reopenedDB := openTestDatabase(t, databasePath)
	reopenedStore := openSyntheticStore(t, reopenedDB)
	reopenedA, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(reopenedStore, ownerA)
	if err != nil {
		t.Fatalf("new owner A repository after reopen: %v", err)
	}
	reopenedB, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(reopenedStore, ownerB)
	if err != nil {
		t.Fatalf("new owner B repository after reopen: %v", err)
	}
	readback, err := reopenedA.Snapshot(ctx)
	if err != nil || readback.OwnerBinding != firstWrite.Receipt.OwnerBinding || readback.StoreID != firstWrite.Receipt.StoreID ||
		readback.PlanStoreRevision != firstWrite.Receipt.CommittedStoreRevision || readback.PlanRevision != firstWrite.Receipt.PlanRevision ||
		readback.Digest != firstWrite.Receipt.Digest || readback.Plan == nil || !reflect.DeepEqual(*readback.Plan, plan) {
		t.Fatalf("Snapshot(owner A after reopen) = %+v, error %v; want exact saved plan and receipt bindings", readback, err)
	}
	readbackB, err := reopenedB.Snapshot(ctx)
	if err != nil || readbackB.OwnerBinding != initialB.OwnerBinding || readbackB.Plan != nil || readbackB.PlanRevision != 0 {
		t.Fatalf("Snapshot(owner B after reopen) = %+v, error %v; want empty isolated scope", readbackB, err)
	}
	if _, err := reopenedA.Save(ctx, readback.StoreID, readback.StoreRevision, 0, plan); !errors.Is(err, agentcontext.ErrHouseholdPlanStale) {
		t.Fatalf("Save(stale plan revision after reopen) error = %v, want stale refusal", err)
	}
}

func TestSyntheticHouseholdPlanRejectsInvalidAndCorruptRecords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-household-plan-corrupt.db"))
	store := openSyntheticStore(t, db)
	repository, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(store, householdPlanTestOwnerID("corrupt-owner"))
	if err != nil {
		t.Fatalf("new household plan repository: %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("initial snapshot: %v", err)
	}
	invalid := syntheticHouseholdPlanFixture()
	invalid.SchemaVersion++
	if _, err := repository.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, invalid); !errors.Is(err, agentcontext.ErrHouseholdPlanInvalid) {
		t.Fatalf("Save(unsupported schema) error = %v, want ErrHouseholdPlanInvalid", err)
	}
	unchanged, err := repository.Snapshot(ctx)
	if err != nil || unchanged.StoreRevision != 0 || unchanged.PlanRevision != 0 || unchanged.Plan != nil {
		t.Fatalf("Snapshot(after invalid plan) = %+v, error %v; want no mutation", unchanged, err)
	}
	if _, err := repository.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, syntheticHouseholdPlanFixture()); err != nil {
		t.Fatalf("Save(valid synthetic plan): %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, `UPDATE bhg_private_personal_household_plans SET payload = ?`, []byte(`{"schema_version":1,"unexpected":true}`)); err != nil {
		t.Fatalf("corrupt synthetic plan payload: %v", err)
	}
	if _, err := repository.Snapshot(ctx); !errors.Is(err, agentcontext.ErrHouseholdPlanCorrupt) {
		t.Fatalf("Snapshot(corrupt plan payload) error = %v, want ErrHouseholdPlanCorrupt", err)
	}
}

func TestHouseholdPlanAdapterReturnsNoReceiptAfterReadbackMismatch(t *testing.T) {
	plan := syntheticHouseholdPlanFixture()
	digest, err := agentcontext.HouseholdPlanDigest(plan)
	if err != nil {
		t.Fatalf("HouseholdPlanDigest(fixture): %v", err)
	}
	ownerID := householdPlanTestOwnerID("readback-owner")
	written := householdPlanRecord{
		OwnerID: ownerID, StoreID: "pp-" + strings.Repeat("a", 32), StoreRevision: 1, PlanStoreRevision: 1,
		PlanRevision: 1, Digest: digest, Plan: &plan,
	}
	changed := plan
	tasks := append([]agentcontext.HouseholdPlanTask(nil), (*plan.HouseholdTasks)...)
	changed.HouseholdTasks = &tasks
	changed.HouseholdTask.Title = "Different synthetic readback"
	(*changed.HouseholdTasks)[0].Title = "Different synthetic readback"
	mismatchStore := &householdPlanReadbackMismatchStore{
		written: written,
		readback: householdPlanRecord{
			OwnerID: ownerID, StoreID: written.StoreID, StoreRevision: 1, PlanRevision: 1, Digest: digest, Plan: &changed,
		},
	}
	adapter := &HouseholdPlanRepositoryAdapter{store: mismatchStore, ownerID: ownerID}
	if _, err := adapter.Save(context.Background(), written.StoreID, 0, 0, plan); !errors.Is(err, agentcontext.ErrHouseholdPlanReadbackMismatch) {
		t.Fatalf("Save(readback mismatch) error = %v, want ErrHouseholdPlanReadbackMismatch", err)
	}
}

func TestLegacyHouseholdPlanUpgradesAndMultiTaskRecordsRejectDowngrade(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-household-plan-upgrade.db"))
	store := openSyntheticStore(t, db)
	repository, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(store, householdPlanTestOwnerID("upgrade-owner"))
	if err != nil {
		t.Fatalf("new household plan repository: %v", err)
	}

	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(empty plan): %v", err)
	}
	legacy := syntheticHouseholdPlanFixture()
	legacy.HouseholdTasks = nil
	legacyWrite, err := repository.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, legacy)
	if err != nil {
		t.Fatalf("Save(legacy singleton plan): %v", err)
	}
	legacyRead, err := repository.Snapshot(ctx)
	if err != nil || legacyRead.Plan == nil || legacyRead.Plan.HouseholdTasks != nil || legacyRead.Plan.HouseholdTask.Title != legacy.HouseholdTask.Title {
		t.Fatalf("Snapshot(legacy singleton plan) = %+v, error %v; want the readable one-task legacy shape", legacyRead, err)
	}

	upgraded := *legacyRead.Plan
	upgradedTasks := []agentcontext.HouseholdPlanTask{{ID: "household-recycling", Title: upgraded.HouseholdTask.Title, Date: upgraded.HouseholdTask.Date, Done: upgraded.HouseholdTask.Done}}
	upgraded.HouseholdTasks = &upgradedTasks
	upgradeWrite, err := repository.Save(ctx, legacyRead.StoreID, legacyRead.StoreRevision, legacyRead.PlanRevision, upgraded)
	if err != nil {
		t.Fatalf("Save(upgraded stable task array): %v", err)
	}
	if upgradeWrite.Snapshot.StoreRevision != legacyWrite.Snapshot.StoreRevision+1 || upgradeWrite.Snapshot.PlanRevision != legacyWrite.Snapshot.PlanRevision+1 {
		t.Fatalf("Save(upgraded stable task array) revisions = store %d plan %d, want one revision after the legacy singleton", upgradeWrite.Snapshot.StoreRevision, upgradeWrite.Snapshot.PlanRevision)
	}

	current := *upgradeWrite.Snapshot.Plan
	twoTasks := append([]agentcontext.HouseholdPlanTask(nil), (*current.HouseholdTasks)...)
	twoTasks = append(twoTasks, agentcontext.HouseholdPlanTask{ID: "household-school-form", Title: "Return school form", Date: "2026-11-17"})
	current.HouseholdTasks = &twoTasks
	twoTaskWrite, err := repository.Save(ctx, upgradeWrite.Snapshot.StoreID, upgradeWrite.Snapshot.StoreRevision, upgradeWrite.Snapshot.PlanRevision, current)
	if err != nil {
		t.Fatalf("Save(two dated household tasks): %v", err)
	}

	legacyClientPlan := *twoTaskWrite.Snapshot.Plan
	legacyClientPlan.HouseholdTasks = nil
	_, err = repository.Save(ctx, twoTaskWrite.Snapshot.StoreID, twoTaskWrite.Snapshot.StoreRevision, twoTaskWrite.Snapshot.PlanRevision, legacyClientPlan)
	if !errors.Is(err, agentcontext.ErrHouseholdPlanUpgradeRequired) {
		t.Fatalf("Save(legacy singleton over two-task record) error = %v, want ErrHouseholdPlanUpgradeRequired", err)
	}
	afterDowngradeAttempt, err := repository.Snapshot(ctx)
	if err != nil || afterDowngradeAttempt.StoreRevision != twoTaskWrite.Snapshot.StoreRevision ||
		afterDowngradeAttempt.PlanRevision != twoTaskWrite.Snapshot.PlanRevision || afterDowngradeAttempt.Digest != twoTaskWrite.Snapshot.Digest ||
		afterDowngradeAttempt.Plan == nil || !reflect.DeepEqual(*afterDowngradeAttempt.Plan, *twoTaskWrite.Snapshot.Plan) {
		t.Fatalf("Snapshot(after rejected legacy downgrade) = %+v, error %v; want unchanged two-task record and revisions", afterDowngradeAttempt, err)
	}
}

func TestHouseholdPlanReadbackAllowsUnrelatedStoreRevisionAdvance(t *testing.T) {
	plan := syntheticHouseholdPlanFixture()
	digest, err := agentcontext.HouseholdPlanDigest(plan)
	if err != nil {
		t.Fatalf("HouseholdPlanDigest(fixture): %v", err)
	}
	ownerID := householdPlanTestOwnerID("revision-advance-owner")
	storeID := "pp-" + strings.Repeat("c", 32)
	written := householdPlanRecord{
		OwnerID: ownerID, StoreID: storeID, StoreRevision: 1, PlanStoreRevision: 1,
		PlanRevision: 1, Digest: digest, Plan: &plan,
	}
	readback := written
	readback.StoreRevision = 2 // An unrelated table advanced the global store revision.
	store := &householdPlanReadbackMismatchStore{written: written, readback: readback}
	adapter := &HouseholdPlanRepositoryAdapter{store: store, ownerID: ownerID}
	result, err := adapter.Save(context.Background(), storeID, 0, 0, plan)
	if err != nil {
		t.Fatalf("Save(unrelated store revision advance) error = %v, want success", err)
	}
	if result.Snapshot.StoreRevision != 2 || result.Snapshot.PlanStoreRevision != 1 || result.Receipt.CommittedStoreRevision != 1 {
		t.Fatalf("readback snapshot/receipt = %+v/%+v; want latest store revision 2 and exact plan commit revision 1", result.Snapshot, result.Receipt)
	}
}

func TestHouseholdPlanAdapterFailsClosedWhenStoreIsClosed(t *testing.T) {
	t.Parallel()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-household-plan-closed.db")))
	repository, err := newSyntheticHouseholdPlanRepositoryAdapterForOwner(store, householdPlanTestOwnerID("closed-owner"))
	if err != nil {
		t.Fatalf("new household plan repository: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close synthetic store: %v", err)
	}
	if _, err := repository.Snapshot(context.Background()); !errors.Is(err, agentcontext.ErrHouseholdPlanUnavailable) {
		t.Fatalf("Snapshot(closed store) error = %v, want ErrHouseholdPlanUnavailable", err)
	}
}

type householdPlanReadbackMismatchStore struct {
	written  householdPlanRecord
	readback householdPlanRecord
}

func (s *householdPlanReadbackMismatchStore) loadHouseholdPlan(context.Context, string) (householdPlanRecord, error) {
	return s.readback, nil
}

func (s *householdPlanReadbackMismatchStore) saveHouseholdPlan(context.Context, string, string, uint64, uint64, agentcontext.HouseholdPlan) (householdPlanRecord, error) {
	return s.written, nil
}

func syntheticHouseholdPlanFixture() agentcontext.HouseholdPlan {
	tasks := []agentcontext.HouseholdPlanTask{
		{ID: "household-recycling", Title: "Put the recycling out", Date: "2026-11-16"},
		{ID: "household-school-form", Title: "Return school form", Date: "2026-11-17"},
	}
	return agentcontext.HouseholdPlan{
		SchemaVersion:  agentcontext.HouseholdPlanSchemaVersion,
		WorkDate:       "2026-11-16",
		HouseholdTask:  agentcontext.HouseholdPlanTask{Title: "Put the recycling out", Date: "2026-11-16"},
		HouseholdTasks: &tasks,
		WeeklyShift: agentcontext.HouseholdPlanShift{
			Title: "Afternoon shift", StartTime: "15:00", EndTime: "16:00", Source: "owner-entered",
		},
		HouseholdHandoff: agentcontext.HouseholdPlanHandoff{
			Title: "Pickup", Time: "16:00", Place: "Community school", TravelMinutes: 15,
			Source: "owner-entered", Status: "open", Responsibility: "owner",
		},
	}
}

func householdPlanTestOwnerID(label string) string {
	digest := sha256.Sum256([]byte(label))
	return "bhg-owner:" + hex.EncodeToString(digest[:])
}
