package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticAcceptedPlanReadbackSurvivesCloseReopenAndScopesOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-accepted-plan.db")
	firstDB := openTestDatabase(t, databasePath)
	firstStore := openSyntheticStore(t, firstDB)
	status, err := firstStore.Status(ctx)
	if err != nil || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		t.Fatalf("synthetic store status = %+v, error %v; want explicit unqualified fixture status", status, err)
	}
	ownerA := householdPlanTestOwnerID("accepted-plan-fixture-owner-a")
	ownerB := householdPlanTestOwnerID("accepted-plan-fixture-owner-b")
	repositoryA, err := newAcceptedPlanRepositoryAdapterForOwner(firstStore, ownerA)
	if err != nil {
		t.Fatalf("new owner A repository: %v", err)
	}
	repositoryB, err := newAcceptedPlanRepositoryAdapterForOwner(firstStore, ownerB)
	if err != nil {
		t.Fatalf("new owner B repository: %v", err)
	}
	initialA, err := repositoryA.Snapshot(ctx)
	if err != nil || initialA.StoreID == "" || initialA.StoreRevision != 0 || initialA.PlanRevision != 0 || initialA.Current != nil || len(initialA.History) != 0 {
		t.Fatalf("initial owner A snapshot = %+v, error %v; want identified empty plan", initialA, err)
	}
	initialB, err := repositoryB.Snapshot(ctx)
	if err != nil || initialB.StoreID != initialA.StoreID || initialB.OwnerBinding == initialA.OwnerBinding || initialB.Current != nil {
		t.Fatalf("initial owner B snapshot = %+v, error %v; want independent owner scope", initialB, err)
	}

	plan := syntheticAcceptedPlanFixture()
	firstWrite, err := repositoryA.Save(ctx, initialA.StoreID, initialA.StoreRevision, initialA.PlanRevision, plan)
	if err != nil {
		t.Fatalf("Save(first accepted plan): %v", err)
	}
	if firstWrite.Snapshot.StoreRevision != 1 || firstWrite.Snapshot.PlanRevision != 1 || firstWrite.Snapshot.Current == nil ||
		firstWrite.Snapshot.OwnerBinding != initialA.OwnerBinding || firstWrite.Receipt.OwnerBinding != initialA.OwnerBinding ||
		firstWrite.Receipt.PlanID != plan.PlanID || firstWrite.Receipt.CommittedStoreRevision != firstWrite.Snapshot.PlanStoreRevision ||
		firstWrite.Receipt.Digest == "" || firstWrite.Receipt.Digest != firstWrite.Snapshot.Digest || firstWrite.Receipt.RecordedAt == "" {
		t.Fatalf("first accepted plan readback = %+v; want typed plan and exact commit receipt", firstWrite)
	}

	secondPlan := plan
	secondPlan.Goal.SelectedSchedule = "reserve-first"
	secondPlan.Decisions = append(append([]agentcontext.AcceptedPlanDecision(nil), plan.Decisions...), agentcontext.AcceptedPlanDecision{
		At: "2026-11-15T12:30:00Z", Action: "accepted", Note: "Owner accepted the reserve-first revision.",
	})
	secondWrite, err := repositoryA.Save(ctx, firstWrite.Snapshot.StoreID, firstWrite.Snapshot.StoreRevision, firstWrite.Snapshot.PlanRevision, secondPlan)
	if err != nil {
		t.Fatalf("Save(second accepted plan revision): %v", err)
	}
	if secondWrite.Snapshot.StoreRevision != 2 || secondWrite.Snapshot.PlanRevision != 2 || len(secondWrite.Snapshot.History) != 2 ||
		secondWrite.Snapshot.Current == nil || secondWrite.Snapshot.Current.Goal.SelectedSchedule != "reserve-first" {
		t.Fatalf("second accepted plan snapshot = %+v; want two ordered saved revisions", secondWrite.Snapshot)
	}
	if _, err := repositoryA.Save(ctx, initialA.StoreID, initialA.StoreRevision, initialA.PlanRevision, plan); !errors.Is(err, agentcontext.ErrAcceptedPlanStale) {
		t.Fatalf("Save(stale store and plan revision) error = %v, want ErrAcceptedPlanStale", err)
	}

	ownerBReadback, err := repositoryB.Snapshot(ctx)
	if err != nil || ownerBReadback.StoreRevision != 2 || ownerBReadback.PlanRevision != 0 || ownerBReadback.Current != nil || len(ownerBReadback.History) != 0 {
		t.Fatalf("owner B read after owner A saves = %+v, error %v; want no disclosure of owner A plan", ownerBReadback, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}
	if err := firstDB.Close(); err != nil {
		t.Fatalf("close first database: %v", err)
	}

	// This backend verifies durable close/reopen behavior with synthetic data.
	// It does not qualify the production SQLCipher engine, key custody, backup
	// recovery, or the installed service owner boundary.
	reopenedDB := openTestDatabase(t, databasePath)
	reopenedStore := openSyntheticStore(t, reopenedDB)
	reopenedA, err := newAcceptedPlanRepositoryAdapterForOwner(reopenedStore, ownerA)
	if err != nil {
		t.Fatalf("new owner A repository after reopen: %v", err)
	}
	reopenedB, err := newAcceptedPlanRepositoryAdapterForOwner(reopenedStore, ownerB)
	if err != nil {
		t.Fatalf("new owner B repository after reopen: %v", err)
	}
	readback, err := reopenedA.Snapshot(ctx)
	if err != nil || readback.OwnerBinding != secondWrite.Receipt.OwnerBinding || readback.StoreID != secondWrite.Receipt.StoreID ||
		readback.PlanStoreRevision != secondWrite.Receipt.CommittedStoreRevision || readback.PlanRevision != secondWrite.Receipt.PlanRevision ||
		readback.Digest != secondWrite.Receipt.Digest || readback.Current == nil || readback.Current.Goal.SelectedSchedule != "reserve-first" || len(readback.History) != 2 {
		t.Fatalf("Snapshot(owner A after reopen) = %+v, error %v; want exact typed plan and history", readback, err)
	}
	readbackB, err := reopenedB.Snapshot(ctx)
	if err != nil || readbackB.Current != nil || len(readbackB.History) != 0 || readbackB.OwnerBinding == readback.OwnerBinding {
		t.Fatalf("Snapshot(owner B after reopen) = %+v, error %v; want no owner A data", readbackB, err)
	}

	forgotten, err := reopenedA.Forget(ctx, plan.PlanID, readback.StoreID, readback.StoreRevision, readback.PlanRevision)
	if err != nil || forgotten.RemovedRevisions != 2 || !forgotten.RemovedFromCurrent || forgotten.BackupsInspected || forgotten.Complete {
		t.Fatalf("Forget(accepted plan) = %+v, %v; want active-store removal with backup scope honestly incomplete", forgotten, err)
	}
	afterForget, err := reopenedA.Snapshot(ctx)
	if err != nil || afterForget.Current != nil || len(afterForget.History) != 0 || afterForget.StoreRevision != forgotten.StoreRevision {
		t.Fatalf("Snapshot(after forget) = %+v, %v; want no active accepted-plan revisions", afterForget, err)
	}
}

func TestSyntheticAcceptedPlanRejectsCorruptPayload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-accepted-plan-corrupt.db")
	db := openTestDatabase(t, databasePath)
	store := openSyntheticStore(t, db)
	ownerID := householdPlanTestOwnerID("accepted-plan-corrupt-owner")
	repository, err := newAcceptedPlanRepositoryAdapterForOwner(store, ownerID)
	if err != nil {
		t.Fatalf("new accepted plan repository: %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(initial): %v", err)
	}
	plan := syntheticAcceptedPlanFixture()
	if _, err := repository.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, plan); err != nil {
		t.Fatalf("Save(synthetic accepted plan): %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, `UPDATE `+acceptedPlanTable+` SET payload = ? WHERE owner_id = ?`, []byte(`{"unknown":true}`), ownerID); err != nil {
		t.Fatalf("tamper synthetic accepted plan payload: %v", err)
	}
	if _, err := repository.Snapshot(ctx); !errors.Is(err, agentcontext.ErrAcceptedPlanCorrupt) {
		t.Fatalf("Snapshot(corrupt payload) error = %v, want ErrAcceptedPlanCorrupt", err)
	}
}

func TestSyntheticAcceptedPlanProposalHasSeparateRevisionAndStalesAfterAcceptance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-accepted-plan-proposal.db")
	db := openTestDatabase(t, databasePath)
	store := openSyntheticStore(t, db)
	ownerID := householdPlanTestOwnerID("accepted-plan-proposal-owner")
	repository, err := newAcceptedPlanRepositoryAdapterForOwner(store, ownerID)
	if err != nil {
		t.Fatalf("new accepted plan repository: %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.Proposal != nil || initial.PlanRevision != 0 {
		t.Fatalf("initial proposal snapshot = %+v, %v; want no proposal and no accepted revision", initial, err)
	}
	plan := syntheticAcceptedPlanFixture()
	plan.Origin = "owner-entered"
	proposal := agentcontext.AcceptedPlanProposal{
		SchemaVersion: agentcontext.AcceptedPlanProposalSchemaVersion,
		PlanID:        plan.PlanID, BasePlanRevision: 0, Reason: "Review a synthetic savings schedule.", Plan: plan,
	}
	firstWrite, err := repository.SaveProposal(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, 0, proposal)
	if err != nil {
		t.Fatalf("SaveProposal(first draft): %v", err)
	}
	if firstWrite.Snapshot.StoreRevision != 1 || firstWrite.Snapshot.PlanRevision != 0 || firstWrite.Snapshot.Proposal == nil ||
		firstWrite.Snapshot.Proposal.Status != "draft" || firstWrite.Snapshot.Proposal.ProposalRevision != 1 ||
		firstWrite.Snapshot.Proposal.BasePlanRevision != 0 || firstWrite.Receipt.CommittedStoreRevision != 1 ||
		firstWrite.Receipt.ProposalRevision != 1 || firstWrite.Receipt.Digest != firstWrite.Snapshot.Proposal.Digest {
		t.Fatalf("first proposal readback = %+v; want a separately versioned draft receipt", firstWrite)
	}
	if _, err := repository.SaveProposal(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, 0, proposal); !errors.Is(err, agentcontext.ErrAcceptedPlanStale) {
		t.Fatalf("SaveProposal(stale store revision) error = %v, want ErrAcceptedPlanStale", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close first database: %v", err)
	}

	reopenedDB := openTestDatabase(t, databasePath)
	reopenedStore := openSyntheticStore(t, reopenedDB)
	reopenedRepository, err := newAcceptedPlanRepositoryAdapterForOwner(reopenedStore, ownerID)
	if err != nil {
		t.Fatalf("new proposal repository after reopen: %v", err)
	}
	readback, err := reopenedRepository.Snapshot(ctx)
	if err != nil || readback.Proposal == nil || readback.Proposal.Status != "draft" ||
		readback.Proposal.ProposalRevision != 1 || readback.Proposal.Digest != firstWrite.Receipt.Digest ||
		readback.Proposal.Proposal.Reason != proposal.Reason || readback.Current != nil || len(readback.History) != 0 {
		t.Fatalf("proposal Snapshot(after reopen) = %+v, %v; want exact durable draft separate from accepted history", readback, err)
	}
	accepted, err := reopenedRepository.Save(ctx, readback.StoreID, readback.StoreRevision, readback.PlanRevision, plan)
	if err != nil {
		t.Fatalf("Save(accept proposed plan): %v", err)
	}
	if accepted.Snapshot.PlanRevision != 1 || accepted.Snapshot.Proposal == nil || accepted.Snapshot.Proposal.Status != "stale" ||
		accepted.Snapshot.Proposal.ProposalRevision != 1 || len(accepted.Snapshot.History) != 1 {
		t.Fatalf("accepted plan snapshot = %+v; want accepted history and stale separately stored proposal", accepted.Snapshot)
	}
	forgotten, err := reopenedRepository.Forget(ctx, plan.PlanID, accepted.Snapshot.StoreID, accepted.Snapshot.StoreRevision, accepted.Snapshot.PlanRevision)
	if err != nil || !forgotten.RemovedProposal || !forgotten.RemovedFromCurrent || forgotten.Complete {
		t.Fatalf("Forget(accepted plan and proposal) = %+v, %v; want proposal removed with active plan and scope incomplete", forgotten, err)
	}
	afterForget, err := reopenedRepository.Snapshot(ctx)
	if err != nil || afterForget.Proposal != nil || afterForget.Current != nil || len(afterForget.History) != 0 {
		t.Fatalf("Snapshot(after forget) = %+v, %v; want current plan and proposal absent", afterForget, err)
	}
}

func TestSyntheticAcceptedPlanForgetRemovesProposalWithoutAcceptedRevision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "synthetic-proposal-only-forget.db"))
	store := openSyntheticStore(t, db)
	ownerID := householdPlanTestOwnerID("accepted-plan-proposal-only-owner")
	repository, err := newAcceptedPlanRepositoryAdapterForOwner(store, ownerID)
	if err != nil {
		t.Fatalf("new accepted plan repository: %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(initial): %v", err)
	}
	plan := syntheticAcceptedPlanFixture()
	plan.Origin = "owner-entered"
	proposal := agentcontext.AcceptedPlanProposal{SchemaVersion: agentcontext.AcceptedPlanProposalSchemaVersion, PlanID: plan.PlanID, Reason: "Synthetic draft.", Plan: plan}
	written, err := repository.SaveProposal(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, 0, proposal)
	if err != nil {
		t.Fatalf("SaveProposal: %v", err)
	}
	forgotten, err := repository.Forget(ctx, plan.PlanID, written.Snapshot.StoreID, written.Snapshot.StoreRevision, written.Snapshot.PlanRevision)
	if err != nil || forgotten.RemovedRevisions != 0 || !forgotten.RemovedProposal || !forgotten.RemovedFromCurrent || forgotten.Complete {
		t.Fatalf("Forget(proposal only) = %+v, %v; want active proposal removed and full forget incomplete", forgotten, err)
	}
	readback, err := repository.Snapshot(ctx)
	if err != nil || readback.Proposal != nil || readback.Current != nil || readback.StoreRevision != forgotten.StoreRevision {
		t.Fatalf("Snapshot(after proposal-only forget) = %+v, %v; want proposal absent", readback, err)
	}
}

func TestAcceptedPlanProposalSchemaUpgradePreservesExistingAcceptedRevision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "accepted-plan-proposal-upgrade.db")
	db := openTestDatabase(t, databasePath)
	store := openSyntheticStore(t, db)
	ownerID := householdPlanTestOwnerID("accepted-plan-proposal-upgrade-owner")
	repository, err := newAcceptedPlanRepositoryAdapterForOwner(store, ownerID)
	if err != nil {
		t.Fatalf("new accepted plan repository: %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(initial): %v", err)
	}
	plan := syntheticAcceptedPlanFixture()
	written, err := repository.Save(ctx, initial.StoreID, initial.StoreRevision, initial.PlanRevision, plan)
	if err != nil {
		t.Fatalf("Save(existing accepted plan): %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close initial store: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close initial database: %v", err)
	}

	legacyDB := openTestDatabase(t, databasePath)
	if _, err := legacyDB.ExecContext(ctx, `DROP TABLE `+acceptedPlanProposalTable); err != nil {
		t.Fatalf("remove new proposal table to emulate an accepted-plan v1 store: %v", err)
	}
	if _, err := legacyDB.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta DROP COLUMN `+acceptedPlanProposalSchemaMarkerColumn); err != nil {
		t.Fatalf("remove proposal marker to emulate an accepted-plan v1 store: %v", err)
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("close legacy-shaped database: %v", err)
	}

	reopenedDB := openTestDatabase(t, databasePath)
	reopenedStore := openSyntheticStore(t, reopenedDB)
	reopenedRepository, err := newAcceptedPlanRepositoryAdapterForOwner(reopenedStore, ownerID)
	if err != nil {
		t.Fatalf("new repository after proposal-schema upgrade: %v", err)
	}
	readback, err := reopenedRepository.Snapshot(ctx)
	if err != nil || readback.Current == nil || readback.Proposal != nil || readback.StoreID != written.Snapshot.StoreID ||
		readback.PlanRevision != written.Snapshot.PlanRevision || readback.Digest != written.Snapshot.Digest || len(readback.History) != 1 {
		t.Fatalf("Snapshot(after proposal-schema upgrade) = %+v, %v; want unchanged accepted revision and empty proposal state", readback, err)
	}
}

func syntheticAcceptedPlanFixture() agentcontext.AcceptedPlan {
	return agentcontext.AcceptedPlan{
		SchemaVersion: agentcontext.AcceptedPlanSchemaVersion,
		PlanID:        "today-plan-synthetic",
		WorkDate:      "2026-11-16",
		Origin:        "synthetic-example",
		Goal: agentcontext.AcceptedPlanGoal{
			Name: "Synthetic reserve", TargetCents: 120000, SavedCents: 10000, DueDate: "2027-05-01", CadenceDays: 14,
			PayPeriods:       []agentcontext.AcceptedPlanPayPeriod{{ID: "synthetic-pay-001", Date: "2026-11-20", NetPayCents: 240000, ProtectedBillsCents: 110000, ProtectedEssentialsCents: 50000, CushionCents: 10000}},
			SelectedSchedule: "earlier",
		},
		Trips: []agentcontext.AcceptedPlanTrip{{
			ID: "synthetic-trip-001", Mode: "personal", Title: "Synthetic visit", Origin: "Sample City", OriginTimeZone: "America/New_York",
			OriginTimeZoneConfirmed: true, Destination: "Example City", DestinationTimeZone: "America/Los_Angeles", DestinationTimeZoneConfirmed: true,
			Flight:  agentcontext.AcceptedPlanTripFlight{ReservationStatus: "not-booked", PlannedDepartureDate: "2026-12-05", DurationMinutes: 90},
			Hotel:   agentcontext.AcceptedPlanTripHotel{ReservationStatus: "not-booked"},
			Meeting: agentcontext.AcceptedPlanTripMeeting{Status: "tentative", ScheduledFormat: "in-person", ProposedFormat: "remote"},
		}},
		LongTermGoals: []agentcontext.AcceptedPlanLongTermGoal{{ID: "synthetic-goal-001", Kind: "training", Title: "Complete a synthetic course", TargetDate: "2027-01-15"}},
		Decisions:     []agentcontext.AcceptedPlanDecision{{At: "2026-11-15T12:00:00Z", Action: "accepted", Note: "Owner accepted the synthetic plan."}},
	}
}
