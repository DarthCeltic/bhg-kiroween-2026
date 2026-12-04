package privatepersonal

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const acceptedPlanPayloadLimit = 2 << 20

var acceptedPlanRepositoryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

type acceptedPlanRecord struct {
	OwnerID           string
	StoreID           string
	StoreRevision     uint64
	PlanStoreRevision uint64
	PlanRevision      uint64
	Digest            string
	Current           *agentcontext.AcceptedPlan
	Proposal          *agentcontext.AcceptedPlanProposalRevision
	History           []agentcontext.AcceptedPlanRevision
}

type acceptedPlanStorePort interface {
	loadAcceptedPlan(context.Context, string) (acceptedPlanRecord, error)
	saveAcceptedPlan(context.Context, string, string, uint64, uint64, agentcontext.AcceptedPlan) (acceptedPlanRecord, error)
	saveAcceptedPlanProposal(context.Context, string, string, uint64, uint64, uint64, agentcontext.AcceptedPlanProposal) (acceptedPlanRecord, error)
	forgetAcceptedPlan(context.Context, string, string, string, uint64, uint64) (int, bool, uint64, error)
}

// AcceptedPlanRepositoryAdapter binds the accepted savings/trips/goals plan
// to one authenticated service owner. A synthetic store remains explicitly
// unqualified for real personal-data use.
type AcceptedPlanRepositoryAdapter struct {
	store   acceptedPlanStorePort
	ownerID string
}

var _ agentcontext.AcceptedPlanRepository = (*AcceptedPlanRepositoryAdapter)(nil)

func NewSyntheticAcceptedPlanRepositoryAdapter(
	ctx context.Context,
	store Store,
	session ownerauth.OwnerSession,
) (*AcceptedPlanRepositoryAdapter, error) {
	if ctx == nil || store == nil || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, agentcontext.ErrAcceptedPlanUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read protected store status: %v", agentcontext.ErrAcceptedPlanUnavailable, err)
	}
	if status.Locked || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		return nil, ErrEngineUnqualified
	}
	return newAcceptedPlanRepositoryAdapterForOwner(store, session.OwnerID())
}

func NewQualifiedAcceptedPlanRepositoryAdapter(
	ctx context.Context,
	store Store,
	session ownerauth.OwnerSession,
) (*AcceptedPlanRepositoryAdapter, error) {
	if ctx == nil || store == nil || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, agentcontext.ErrAcceptedPlanUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read protected store qualification status: %v", agentcontext.ErrAcceptedPlanUnavailable, err)
	}
	if status.Locked || !status.RealDataImportAllowed {
		return nil, ErrEngineUnqualified
	}
	return newAcceptedPlanRepositoryAdapterForOwner(store, session.OwnerID())
}

func newAcceptedPlanRepositoryAdapterForOwner(store Store, ownerID string) (*AcceptedPlanRepositoryAdapter, error) {
	if store == nil || !validHouseholdPlanOwnerID(ownerID) {
		return nil, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	port, ok := store.(acceptedPlanStorePort)
	if !ok || port == nil {
		return nil, agentcontext.ErrAcceptedPlanUnavailable
	}
	return &AcceptedPlanRepositoryAdapter{store: port, ownerID: ownerID}, nil
}

func (a *AcceptedPlanRepositoryAdapter) Snapshot(ctx context.Context) (agentcontext.AcceptedPlanSnapshot, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) {
		return agentcontext.AcceptedPlanSnapshot{}, agentcontext.ErrAcceptedPlanUnavailable
	}
	record, err := a.store.loadAcceptedPlan(ctx, a.ownerID)
	if err != nil {
		return agentcontext.AcceptedPlanSnapshot{}, adaptAcceptedPlanRepositoryError(err)
	}
	return acceptedPlanSnapshot(record, a.ownerID)
}

func (a *AcceptedPlanRepositoryAdapter) Save(
	ctx context.Context,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	plan agentcontext.AcceptedPlan,
) (agentcontext.AcceptedPlanWriteResult, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) || !validStoreID(expectedStoreID) {
		return agentcontext.AcceptedPlanWriteResult{}, agentcontext.ErrAcceptedPlanInvalid
	}
	wantDigest, err := agentcontext.AcceptedPlanDigest(plan)
	if err != nil {
		return agentcontext.AcceptedPlanWriteResult{}, err
	}
	written, err := a.store.saveAcceptedPlan(ctx, a.ownerID, expectedStoreID, expectedStoreRevision, expectedPlanRevision, plan)
	if err != nil {
		return agentcontext.AcceptedPlanWriteResult{}, adaptAcceptedPlanRepositoryError(err)
	}
	if written.OwnerID != a.ownerID || written.StoreID != expectedStoreID || written.Current == nil {
		return agentcontext.AcceptedPlanWriteResult{}, errors.Join(agentcontext.ErrAcceptedPlanReadbackMismatch, ErrCorruptStore)
	}
	if expectedPlanRevision == ^uint64(0) || expectedStoreRevision == ^uint64(0) ||
		written.PlanRevision != expectedPlanRevision+1 || written.StoreRevision != expectedStoreRevision+1 ||
		written.PlanStoreRevision != written.StoreRevision || written.Digest != wantDigest {
		return agentcontext.AcceptedPlanWriteResult{}, errors.Join(agentcontext.ErrAcceptedPlanReadbackMismatch, ErrCorruptStore)
	}
	writtenDigest, err := agentcontext.AcceptedPlanDigest(*written.Current)
	if err != nil || writtenDigest != wantDigest {
		return agentcontext.AcceptedPlanWriteResult{}, errors.Join(agentcontext.ErrAcceptedPlanReadbackMismatch, ErrCorruptStore)
	}
	readback, err := a.store.loadAcceptedPlan(ctx, a.ownerID)
	if err != nil {
		return agentcontext.AcceptedPlanWriteResult{}, adaptAcceptedPlanRepositoryError(err)
	}
	if readback.OwnerID != a.ownerID {
		return agentcontext.AcceptedPlanWriteResult{}, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	if readback.StoreID != written.StoreID {
		return agentcontext.AcceptedPlanWriteResult{}, agentcontext.ErrAcceptedPlanStoreMismatch
	}
	if readback.PlanRevision > written.PlanRevision {
		return agentcontext.AcceptedPlanWriteResult{}, errors.Join(agentcontext.ErrAcceptedPlanStale, agentcontext.ErrAcceptedPlanReadbackMismatch)
	}
	if readback.StoreRevision < written.PlanStoreRevision || !sameAcceptedPlanRecord(written, readback) {
		return agentcontext.AcceptedPlanWriteResult{}, errors.Join(agentcontext.ErrAcceptedPlanReadbackMismatch, ErrCorruptStore)
	}
	snapshot, err := acceptedPlanSnapshot(readback, a.ownerID)
	if err != nil {
		return agentcontext.AcceptedPlanWriteResult{}, err
	}
	receipt := agentcontext.AcceptedPlanReadbackReceipt{
		OwnerBinding:           snapshot.OwnerBinding,
		StoreID:                snapshot.StoreID,
		PlanID:                 written.Current.PlanID,
		CommittedStoreRevision: snapshot.PlanStoreRevision,
		PlanRevision:           snapshot.PlanRevision,
		Digest:                 snapshot.Digest,
		RecordedAt:             snapshot.History[0].RecordedAt,
	}
	return agentcontext.AcceptedPlanWriteResult{Snapshot: snapshot, Receipt: receipt}, nil
}

func (a *AcceptedPlanRepositoryAdapter) SaveProposal(
	ctx context.Context,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	expectedProposalRevision uint64,
	proposal agentcontext.AcceptedPlanProposal,
) (agentcontext.AcceptedPlanProposalWriteResult, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) || !validStoreID(expectedStoreID) ||
		expectedStoreRevision >= uint64(^uint64(0)>>1) || expectedPlanRevision > uint64(^uint64(0)>>1) || expectedProposalRevision >= uint64(^uint64(0)>>1) {
		return agentcontext.AcceptedPlanProposalWriteResult{}, agentcontext.ErrAcceptedPlanProposalInvalid
	}
	wantDigest, err := agentcontext.AcceptedPlanProposalDigest(proposal)
	if err != nil {
		return agentcontext.AcceptedPlanProposalWriteResult{}, err
	}
	written, err := a.store.saveAcceptedPlanProposal(ctx, a.ownerID, expectedStoreID, expectedStoreRevision, expectedPlanRevision, expectedProposalRevision, proposal)
	if err != nil {
		return agentcontext.AcceptedPlanProposalWriteResult{}, adaptAcceptedPlanRepositoryError(err)
	}
	if written.OwnerID != a.ownerID || written.StoreID != expectedStoreID || written.Proposal == nil ||
		written.Proposal.ProposalRevision != expectedProposalRevision+1 || written.Proposal.StoreRevision != expectedStoreRevision+1 ||
		written.Proposal.BasePlanRevision != expectedPlanRevision || written.Proposal.Digest != wantDigest ||
		written.PlanRevision != expectedPlanRevision {
		return agentcontext.AcceptedPlanProposalWriteResult{}, errors.Join(agentcontext.ErrAcceptedPlanReadbackMismatch, ErrCorruptStore)
	}
	readback, err := a.store.loadAcceptedPlan(ctx, a.ownerID)
	if err != nil {
		return agentcontext.AcceptedPlanProposalWriteResult{}, adaptAcceptedPlanRepositoryError(err)
	}
	if readback.OwnerID != a.ownerID || readback.StoreID != expectedStoreID {
		return agentcontext.AcceptedPlanProposalWriteResult{}, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	if readback.PlanRevision != written.PlanRevision {
		return agentcontext.AcceptedPlanProposalWriteResult{}, agentcontext.ErrAcceptedPlanStale
	}
	if readback.StoreRevision < written.StoreRevision || !sameAcceptedPlanProposalRecord(written, readback) || !sameAcceptedPlanPlanState(written, readback) {
		return agentcontext.AcceptedPlanProposalWriteResult{}, errors.Join(agentcontext.ErrAcceptedPlanReadbackMismatch, ErrCorruptStore)
	}
	snapshot, err := acceptedPlanSnapshot(readback, a.ownerID)
	if err != nil {
		return agentcontext.AcceptedPlanProposalWriteResult{}, err
	}
	proposalRevision := readback.Proposal
	receipt := agentcontext.AcceptedPlanProposalReadbackReceipt{
		OwnerBinding:           snapshot.OwnerBinding,
		StoreID:                snapshot.StoreID,
		PlanID:                 proposalRevision.Proposal.PlanID,
		CommittedStoreRevision: proposalRevision.StoreRevision,
		PlanRevision:           snapshot.PlanRevision,
		ProposalRevision:       proposalRevision.ProposalRevision,
		BasePlanRevision:       proposalRevision.BasePlanRevision,
		Digest:                 proposalRevision.Digest,
		RecordedAt:             proposalRevision.RecordedAt,
	}
	return agentcontext.AcceptedPlanProposalWriteResult{Snapshot: snapshot, Receipt: receipt}, nil
}

func (a *AcceptedPlanRepositoryAdapter) Forget(
	ctx context.Context,
	planID string,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
) (agentcontext.AcceptedPlanForgetResult, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) || !validAcceptedPlanRepositoryID(planID) || !validStoreID(expectedStoreID) {
		return agentcontext.AcceptedPlanForgetResult{}, agentcontext.ErrAcceptedPlanInvalid
	}
	removed, removedProposal, nextStoreRevision, err := a.store.forgetAcceptedPlan(ctx, a.ownerID, expectedStoreID, planID, expectedStoreRevision, expectedPlanRevision)
	if err != nil {
		return agentcontext.AcceptedPlanForgetResult{}, adaptAcceptedPlanRepositoryError(err)
	}
	readback, err := a.store.loadAcceptedPlan(ctx, a.ownerID)
	if err != nil {
		return agentcontext.AcceptedPlanForgetResult{}, adaptAcceptedPlanRepositoryError(err)
	}
	if readback.OwnerID != a.ownerID || readback.StoreID != expectedStoreID || readback.Current != nil || readback.Proposal != nil || readback.StoreRevision != nextStoreRevision {
		return agentcontext.AcceptedPlanForgetResult{}, errors.Join(agentcontext.ErrAcceptedPlanReadbackMismatch, ErrCorruptStore)
	}
	return agentcontext.AcceptedPlanForgetResult{
		OwnerBinding:       agentcontext.AcceptedPlanOwnerBinding(a.ownerID),
		StoreID:            expectedStoreID,
		PlanID:             planID,
		StoreRevision:      nextStoreRevision,
		RemovedRevisions:   removed,
		RemovedProposal:    removedProposal,
		RemovedFromCurrent: true,
		BackupsInspected:   false,
		Complete:           false,
	}, nil
}

func (s *store) loadAcceptedPlan(ctx context.Context, ownerID string) (acceptedPlanRecord, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return acceptedPlanRecord{}, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	tx, err := s.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return acceptedPlanRecord{}, fmt.Errorf("%w: begin accepted plan snapshot: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	return readAcceptedPlanRecord(ctx, tx, ownerID, storeID, storeRevision)
}

func readAcceptedPlanRecord(ctx context.Context, tx *sql.Tx, ownerID, storeID string, storeRevision uint64) (acceptedPlanRecord, error) {
	if !validHouseholdPlanOwnerID(ownerID) || !validStoreID(storeID) {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	record := acceptedPlanRecord{OwnerID: ownerID, StoreID: storeID, StoreRevision: storeRevision, History: []agentcontext.AcceptedPlanRevision{}}
	var rowCount int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+acceptedPlanTable+` WHERE owner_id = ?`, ownerID).Scan(&rowCount); err != nil {
		return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "count accepted plan revisions", err)
	}
	if rowCount > agentcontext.AcceptedPlanHistoryLimit {
		return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan revision history exceeds its bound", ErrCorruptStore)
	}
	rows, err := tx.QueryContext(ctx, `SELECT plan_id, schema_version, plan_revision, store_revision, payload, canonical_sha256, recorded_at
		FROM `+acceptedPlanTable+` WHERE owner_id = ? ORDER BY plan_revision DESC`, ownerID)
	if err != nil {
		return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "read accepted plan revisions", err)
	}
	defer rows.Close()
	var previousRevision int64
	var stablePlanID string
	for rows.Next() {
		var planID, digest, recordedAt string
		var schemaVersion int
		var planRevision, rowStoreRevision int64
		var payload []byte
		if err := rows.Scan(&planID, &schemaVersion, &planRevision, &rowStoreRevision, &payload, &digest, &recordedAt); err != nil {
			return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "scan accepted plan revision", err)
		}
		if schemaVersion != agentcontext.AcceptedPlanSchemaVersion || planRevision < 1 || rowStoreRevision < 1 ||
			uint64(rowStoreRevision) > storeRevision || uint64(planRevision) > uint64(rowStoreRevision) ||
			!validAcceptedPlanRepositoryID(planID) || !validSHA256Digest(digest) || len(payload) == 0 || len(payload) > acceptedPlanPayloadLimit {
			return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan row metadata is invalid", ErrCorruptStore)
		}
		if previousRevision != 0 && previousRevision != planRevision+1 {
			return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan revision sequence has a gap", ErrCorruptStore)
		}
		previousRevision = planRevision
		if stablePlanID == "" {
			stablePlanID = planID
		} else if stablePlanID != planID {
			return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan history mixes plan identities", ErrCorruptStore)
		}
		plan, err := decodeAcceptedPlan(payload)
		if err != nil {
			return acceptedPlanRecord{}, err
		}
		canonicalDigest, err := agentcontext.AcceptedPlanDigest(plan)
		if err != nil || canonicalDigest != digest || plan.PlanID != planID {
			return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan digest or row identity does not match typed payload", ErrCorruptStore)
		}
		if _, err := time.Parse(time.RFC3339Nano, recordedAt); err != nil {
			return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan timestamp is invalid", ErrCorruptStore)
		}
		revision := agentcontext.AcceptedPlanRevision{
			PlanRevision: uint64(planRevision), StoreRevision: uint64(rowStoreRevision), RecordedAt: recordedAt,
			Digest: digest, Plan: plan,
		}
		record.History = append(record.History, revision)
		if len(record.History) == 1 {
			current := plan
			record.Current = &current
			record.PlanStoreRevision = uint64(rowStoreRevision)
			record.PlanRevision = uint64(planRevision)
			record.Digest = digest
		}
	}
	if err := rows.Err(); err != nil {
		return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "enumerate accepted plan revisions", err)
	}
	if len(record.History) != rowCount {
		return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan history changed while reading", ErrCorruptStore)
	}
	if err := rows.Close(); err != nil {
		return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "close accepted plan revisions", err)
	}
	var planID, digest, recordedAt string
	var schemaVersion int
	var proposalRevision, basePlanRevision, proposalStoreRevision int64
	var payload []byte
	err = tx.QueryRowContext(ctx, `SELECT plan_id, schema_version, proposal_revision, base_plan_revision, store_revision, payload, canonical_sha256, recorded_at
		FROM `+acceptedPlanProposalTable+` WHERE owner_id = ?`, ownerID).Scan(&planID, &schemaVersion, &proposalRevision, &basePlanRevision, &proposalStoreRevision, &payload, &digest, &recordedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "read accepted plan proposal", err)
	}
	if err == nil {
		if schemaVersion != agentcontext.AcceptedPlanProposalSchemaVersion || proposalRevision < 1 || basePlanRevision < 0 || proposalStoreRevision < 1 ||
			uint64(proposalStoreRevision) > storeRevision || uint64(proposalRevision) > uint64(proposalStoreRevision) ||
			!validAcceptedPlanRepositoryID(planID) || !validSHA256Digest(digest) || len(payload) == 0 || len(payload) > acceptedPlanPayloadLimit {
			return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan proposal row metadata is invalid", ErrCorruptStore)
		}
		proposal, err := decodeAcceptedPlanProposal(payload)
		if err != nil {
			return acceptedPlanRecord{}, err
		}
		canonicalDigest, err := agentcontext.AcceptedPlanProposalDigest(proposal)
		if err != nil || canonicalDigest != digest || proposal.PlanID != planID || proposal.BasePlanRevision != uint64(basePlanRevision) {
			return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan proposal digest or row identity does not match typed payload", ErrCorruptStore)
		}
		if _, err := time.Parse(time.RFC3339Nano, recordedAt); err != nil {
			return acceptedPlanRecord{}, fmt.Errorf("%w: accepted plan proposal timestamp is invalid", ErrCorruptStore)
		}
		status := "stale"
		if proposal.BasePlanRevision == record.PlanRevision {
			status = "proposed"
			if record.PlanRevision == 0 {
				status = "draft"
			}
		}
		record.Proposal = &agentcontext.AcceptedPlanProposalRevision{
			Status: status, ProposalRevision: uint64(proposalRevision), StoreRevision: uint64(proposalStoreRevision),
			BasePlanRevision: uint64(basePlanRevision), RecordedAt: recordedAt, Digest: digest, Proposal: proposal,
		}
	}
	return record, nil
}

func (s *store) saveAcceptedPlan(
	ctx context.Context,
	ownerID string,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	plan agentcontext.AcceptedPlan,
) (acceptedPlanRecord, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return acceptedPlanRecord{}, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	if !validStoreID(expectedStoreID) || expectedStoreRevision > uint64(^uint64(0)>>1) || expectedPlanRevision > uint64(^uint64(0)>>1) {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanInvalid
	}
	digest, err := agentcontext.AcceptedPlanDigest(plan)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	payload, err := json.Marshal(plan)
	if err != nil || len(payload) == 0 || len(payload) > acceptedPlanPayloadLimit {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return acceptedPlanRecord{}, fmt.Errorf("%w: begin accepted plan save: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	if storeID != expectedStoreID {
		return acceptedPlanRecord{}, errors.Join(agentcontext.ErrAcceptedPlanStoreMismatch, ErrStoreMismatch)
	}
	if storeRevision != expectedStoreRevision {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanStale
	}
	current, err := readAcceptedPlanRecord(ctx, tx, ownerID, storeID, storeRevision)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	if current.PlanRevision != expectedPlanRevision {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanStale
	}
	if current.Current != nil && current.Current.PlanID != plan.PlanID {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanInvalid
	}
	nextPlanRevision, err := incrementRevision(current.PlanRevision)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	nextStoreRevision, err := incrementRevision(storeRevision)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	recordedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO `+acceptedPlanTable+`(owner_id, plan_id, schema_version, plan_revision, store_revision, payload, canonical_sha256, recorded_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, ownerID, plan.PlanID, agentcontext.AcceptedPlanSchemaVersion, nextPlanRevision, nextStoreRevision, payload, digest, recordedAt); err != nil {
		return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "insert accepted plan revision", err)
	}
	if err := updateRevision(ctx, tx, storeRevision, nextStoreRevision); err != nil {
		return acceptedPlanRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+acceptedPlanTable+` WHERE owner_id = ? AND plan_revision NOT IN
		(SELECT plan_revision FROM `+acceptedPlanTable+` WHERE owner_id = ? ORDER BY plan_revision DESC LIMIT ?)`, ownerID, ownerID, agentcontext.AcceptedPlanHistoryLimit); err != nil {
		return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "trim accepted plan history", err)
	}
	if err := tx.Commit(); err != nil {
		return acceptedPlanRecord{}, fmt.Errorf("%w: commit accepted plan: %v", ErrUnavailable, err)
	}
	return s.loadAcceptedPlan(ctx, ownerID)
}

func (s *store) saveAcceptedPlanProposal(
	ctx context.Context,
	ownerID string,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	expectedProposalRevision uint64,
	proposal agentcontext.AcceptedPlanProposal,
) (acceptedPlanRecord, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return acceptedPlanRecord{}, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	if !validStoreID(expectedStoreID) || expectedStoreRevision >= uint64(^uint64(0)>>1) ||
		expectedPlanRevision > uint64(^uint64(0)>>1) || expectedProposalRevision >= uint64(^uint64(0)>>1) {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanProposalInvalid
	}
	if err := agentcontext.ValidateAcceptedPlanProposal(proposal); err != nil || proposal.BasePlanRevision != expectedPlanRevision {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanProposalInvalid
	}
	digest, err := agentcontext.AcceptedPlanProposalDigest(proposal)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	payload, err := json.Marshal(proposal)
	if err != nil || len(payload) == 0 || len(payload) > acceptedPlanPayloadLimit {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanProposalInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return acceptedPlanRecord{}, fmt.Errorf("%w: begin accepted plan proposal save: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	if storeID != expectedStoreID {
		return acceptedPlanRecord{}, errors.Join(agentcontext.ErrAcceptedPlanStoreMismatch, ErrStoreMismatch)
	}
	if storeRevision != expectedStoreRevision {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanStale
	}
	current, err := readAcceptedPlanRecord(ctx, tx, ownerID, storeID, storeRevision)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	currentProposalRevision := uint64(0)
	if current.Proposal != nil {
		currentProposalRevision = current.Proposal.ProposalRevision
	}
	if current.PlanRevision != expectedPlanRevision || currentProposalRevision != expectedProposalRevision {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanStale
	}
	if current.Current != nil && current.Current.PlanID != proposal.PlanID {
		return acceptedPlanRecord{}, agentcontext.ErrAcceptedPlanProposalInvalid
	}
	nextProposalRevision, err := incrementRevision(currentProposalRevision)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	nextStoreRevision, err := incrementRevision(storeRevision)
	if err != nil {
		return acceptedPlanRecord{}, err
	}
	recordedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO `+acceptedPlanProposalTable+`(owner_id, plan_id, schema_version, proposal_revision, base_plan_revision, store_revision, payload, canonical_sha256, recorded_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(owner_id) DO UPDATE SET plan_id = excluded.plan_id, schema_version = excluded.schema_version,
		proposal_revision = excluded.proposal_revision, base_plan_revision = excluded.base_plan_revision,
		store_revision = excluded.store_revision, payload = excluded.payload, canonical_sha256 = excluded.canonical_sha256, recorded_at = excluded.recorded_at`,
		ownerID, proposal.PlanID, agentcontext.AcceptedPlanProposalSchemaVersion, nextProposalRevision, proposal.BasePlanRevision, nextStoreRevision, payload, digest, recordedAt); err != nil {
		return acceptedPlanRecord{}, acceptedPlanDatabaseError(ctx, "write accepted plan proposal", err)
	}
	if err := updateRevision(ctx, tx, storeRevision, nextStoreRevision); err != nil {
		return acceptedPlanRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return acceptedPlanRecord{}, fmt.Errorf("%w: commit accepted plan proposal: %v", ErrUnavailable, err)
	}
	return s.loadAcceptedPlan(ctx, ownerID)
}

func (s *store) forgetAcceptedPlan(
	ctx context.Context,
	ownerID string,
	expectedStoreID string,
	planID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
) (int, bool, uint64, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return 0, false, 0, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return 0, false, 0, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	if !validStoreID(expectedStoreID) || !validAcceptedPlanRepositoryID(planID) || expectedStoreRevision > uint64(^uint64(0)>>1) || expectedPlanRevision > uint64(^uint64(0)>>1) {
		return 0, false, 0, agentcontext.ErrAcceptedPlanInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, 0, fmt.Errorf("%w: begin accepted plan forget: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return 0, false, 0, err
	}
	if storeID != expectedStoreID {
		return 0, false, 0, errors.Join(agentcontext.ErrAcceptedPlanStoreMismatch, ErrStoreMismatch)
	}
	if storeRevision != expectedStoreRevision {
		return 0, false, 0, agentcontext.ErrAcceptedPlanStale
	}
	current, err := readAcceptedPlanRecord(ctx, tx, ownerID, storeID, storeRevision)
	if err != nil {
		return 0, false, 0, err
	}
	if current.PlanRevision != expectedPlanRevision || current.Current == nil && (current.Proposal == nil || current.Proposal.Proposal.PlanID != planID) ||
		current.Current != nil && current.Current.PlanID != planID {
		return 0, false, 0, agentcontext.ErrAcceptedPlanStale
	}
	var removed int64
	if current.Current != nil {
		result, err := tx.ExecContext(ctx, `DELETE FROM `+acceptedPlanTable+` WHERE owner_id = ? AND plan_id = ?`, ownerID, planID)
		if err != nil {
			return 0, false, 0, acceptedPlanDatabaseError(ctx, "delete accepted plan revisions", err)
		}
		removed, err = result.RowsAffected()
		if err != nil || removed < 1 || removed > agentcontext.AcceptedPlanHistoryLimit {
			return 0, false, 0, fmt.Errorf("%w: accepted plan forget count is invalid", ErrCorruptStore)
		}
	}
	proposalResult, err := tx.ExecContext(ctx, `DELETE FROM `+acceptedPlanProposalTable+` WHERE owner_id = ?`, ownerID)
	if err != nil {
		return 0, false, 0, acceptedPlanDatabaseError(ctx, "delete accepted plan proposal", err)
	}
	removedProposal, err := proposalResult.RowsAffected()
	if err != nil || removedProposal > 1 || removed == 0 && removedProposal == 0 {
		return 0, false, 0, fmt.Errorf("%w: accepted plan proposal forget count is invalid", ErrCorruptStore)
	}
	nextStoreRevision, err := incrementRevision(storeRevision)
	if err != nil {
		return 0, false, 0, err
	}
	if err := updateRevision(ctx, tx, storeRevision, nextStoreRevision); err != nil {
		return 0, false, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, 0, fmt.Errorf("%w: commit accepted plan forget: %v", ErrUnavailable, err)
	}
	return int(removed), removedProposal == 1, nextStoreRevision, nil
}

func acceptedPlanSnapshot(record acceptedPlanRecord, expectedOwnerID string) (agentcontext.AcceptedPlanSnapshot, error) {
	if record.OwnerID != expectedOwnerID || !validHouseholdPlanOwnerID(record.OwnerID) {
		return agentcontext.AcceptedPlanSnapshot{}, agentcontext.ErrAcceptedPlanOwnerMismatch
	}
	if !validStoreID(record.StoreID) || record.Current == nil && (record.PlanStoreRevision != 0 || record.PlanRevision != 0 || record.Digest != "" || len(record.History) != 0) ||
		record.Current != nil && (record.PlanStoreRevision == 0 || record.PlanStoreRevision > record.StoreRevision || record.PlanRevision == 0 || !validSHA256Digest(record.Digest) || len(record.History) == 0) {
		return agentcontext.AcceptedPlanSnapshot{}, errors.Join(agentcontext.ErrAcceptedPlanCorrupt, ErrCorruptStore)
	}
	snapshot := agentcontext.AcceptedPlanSnapshot{
		OwnerBinding:      agentcontext.AcceptedPlanOwnerBinding(record.OwnerID),
		StoreID:           record.StoreID,
		StoreRevision:     record.StoreRevision,
		PlanStoreRevision: record.PlanStoreRevision,
		PlanRevision:      record.PlanRevision,
		Digest:            record.Digest,
		History:           append([]agentcontext.AcceptedPlanRevision(nil), record.History...),
	}
	if record.Proposal != nil {
		proposal := *record.Proposal
		snapshot.Proposal = &proposal
	}
	if record.Current != nil {
		current := *record.Current
		snapshot.Current = &current
	}
	return snapshot, nil
}

func sameAcceptedPlanProposalRecord(left, right acceptedPlanRecord) bool {
	if left.OwnerID != right.OwnerID || left.StoreID != right.StoreID || left.Proposal == nil || right.Proposal == nil ||
		left.Proposal.ProposalRevision != right.Proposal.ProposalRevision || left.Proposal.StoreRevision != right.Proposal.StoreRevision ||
		left.Proposal.BasePlanRevision != right.Proposal.BasePlanRevision || left.Proposal.Digest != right.Proposal.Digest ||
		left.Proposal.RecordedAt != right.Proposal.RecordedAt {
		return false
	}
	leftJSON, leftErr := json.Marshal(left.Proposal.Proposal)
	rightJSON, rightErr := json.Marshal(right.Proposal.Proposal)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func sameAcceptedPlanPlanState(left, right acceptedPlanRecord) bool {
	if left.OwnerID != right.OwnerID || left.StoreID != right.StoreID || left.PlanStoreRevision != right.PlanStoreRevision ||
		left.PlanRevision != right.PlanRevision || left.Digest != right.Digest || (left.Current == nil) != (right.Current == nil) {
		return false
	}
	leftHistoryJSON, leftHistoryErr := json.Marshal(left.History)
	rightHistoryJSON, rightHistoryErr := json.Marshal(right.History)
	if leftHistoryErr != nil || rightHistoryErr != nil || !bytes.Equal(leftHistoryJSON, rightHistoryJSON) {
		return false
	}
	if left.Current == nil {
		return true
	}
	leftCurrentJSON, leftCurrentErr := json.Marshal(left.Current)
	rightCurrentJSON, rightCurrentErr := json.Marshal(right.Current)
	return leftCurrentErr == nil && rightCurrentErr == nil && bytes.Equal(leftCurrentJSON, rightCurrentJSON)
}

func sameAcceptedPlanRecord(left, right acceptedPlanRecord) bool {
	if left.OwnerID != right.OwnerID || left.StoreID != right.StoreID || left.PlanStoreRevision != right.PlanStoreRevision ||
		left.PlanRevision != right.PlanRevision || left.Digest != right.Digest || left.Current == nil || right.Current == nil {
		return false
	}
	leftJSON, leftErr := json.Marshal(left.Current)
	rightJSON, rightErr := json.Marshal(right.Current)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func decodeAcceptedPlan(payload []byte) (agentcontext.AcceptedPlan, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var plan agentcontext.AcceptedPlan
	if err := decoder.Decode(&plan); err != nil {
		return agentcontext.AcceptedPlan{}, fmt.Errorf("%w: decode accepted plan: %v", ErrCorruptStore, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return agentcontext.AcceptedPlan{}, fmt.Errorf("%w: accepted plan has trailing JSON", ErrCorruptStore)
	}
	if err := agentcontext.ValidateAcceptedPlan(plan); err != nil {
		return agentcontext.AcceptedPlan{}, fmt.Errorf("%w: stored accepted plan failed validation", ErrCorruptStore)
	}
	return plan, nil
}

func decodeAcceptedPlanProposal(payload []byte) (agentcontext.AcceptedPlanProposal, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var proposal agentcontext.AcceptedPlanProposal
	if err := decoder.Decode(&proposal); err != nil {
		return agentcontext.AcceptedPlanProposal{}, fmt.Errorf("%w: decode accepted plan proposal: %v", ErrCorruptStore, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return agentcontext.AcceptedPlanProposal{}, fmt.Errorf("%w: accepted plan proposal has trailing JSON", ErrCorruptStore)
	}
	if err := agentcontext.ValidateAcceptedPlanProposal(proposal); err != nil {
		return agentcontext.AcceptedPlanProposal{}, fmt.Errorf("%w: stored accepted plan proposal failed validation", ErrCorruptStore)
	}
	return proposal, nil
}

func acceptedPlanDatabaseError(ctx context.Context, operation string, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, operation, err)
}

func validAcceptedPlanRepositoryID(value string) bool {
	return acceptedPlanRepositoryIDPattern.MatchString(value)
}

func adaptAcceptedPlanRepositoryError(err error) error {
	switch {
	case errors.Is(err, agentcontext.ErrAcceptedPlanInvalid), errors.Is(err, agentcontext.ErrAcceptedPlanOwnerMismatch),
		errors.Is(err, agentcontext.ErrAcceptedPlanStale), errors.Is(err, agentcontext.ErrAcceptedPlanStoreMismatch),
		errors.Is(err, agentcontext.ErrAcceptedPlanReadbackMismatch):
		return err
	case errors.Is(err, ErrStoreMismatch):
		return errors.Join(agentcontext.ErrAcceptedPlanStoreMismatch, err)
	case errors.Is(err, ErrCorruptStore):
		return errors.Join(agentcontext.ErrAcceptedPlanCorrupt, err)
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrStoreClosed), errors.Is(err, ErrLocked):
		return errors.Join(agentcontext.ErrAcceptedPlanUnavailable, err)
	default:
		return err
	}
}
