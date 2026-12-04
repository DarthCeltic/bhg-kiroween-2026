package privatepersonal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const householdPlanTable = "bhg_private_personal_household_plans"

type householdPlanRecord struct {
	OwnerID           string
	StoreID           string
	StoreRevision     uint64
	PlanStoreRevision uint64
	PlanRevision      uint64
	Digest            string
	Plan              *agentcontext.HouseholdPlan
}

type householdPlanStorePort interface {
	loadHouseholdPlan(context.Context, string) (householdPlanRecord, error)
	saveHouseholdPlan(context.Context, string, string, uint64, uint64, agentcontext.HouseholdPlan) (householdPlanRecord, error)
}

// HouseholdPlanRepositoryAdapter binds a synthetic persistence candidate to
// one service-authenticated owner. It does not qualify SQLCipher or the
// packaged broker's key-custody and same-user isolation boundaries.
type HouseholdPlanRepositoryAdapter struct {
	store   householdPlanStorePort
	ownerID string
}

var _ agentcontext.HouseholdPlanRepository = (*HouseholdPlanRepositoryAdapter)(nil)

// NewSyntheticHouseholdPlanRepositoryAdapter binds the typed household-plan
// port to an already-open, synthetic-only store and a live service owner
// session. The caller retains responsibility for closing the store.
func NewSyntheticHouseholdPlanRepositoryAdapter(
	ctx context.Context,
	store Store,
	session ownerauth.OwnerSession,
) (*HouseholdPlanRepositoryAdapter, error) {
	if ctx == nil || store == nil || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, agentcontext.ErrHouseholdPlanUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read protected store status: %v", agentcontext.ErrHouseholdPlanUnavailable, err)
	}
	if status.Locked || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		return nil, ErrEngineUnqualified
	}
	return newHouseholdPlanRepositoryAdapterForOwner(store, session.OwnerID())
}

// NewQualifiedHouseholdPlanRepositoryAdapter binds real household-plan
// persistence only after the open store reports that real-data use is
// qualified and the service has supplied a current owner session. The caller
// retains responsibility for closing the store.
func NewQualifiedHouseholdPlanRepositoryAdapter(
	ctx context.Context,
	store Store,
	session ownerauth.OwnerSession,
) (*HouseholdPlanRepositoryAdapter, error) {
	if ctx == nil || store == nil || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, agentcontext.ErrHouseholdPlanUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read protected store qualification status: %v", agentcontext.ErrHouseholdPlanUnavailable, err)
	}
	if status.Locked || !status.RealDataImportAllowed {
		return nil, ErrEngineUnqualified
	}
	return newHouseholdPlanRepositoryAdapterForOwner(store, session.OwnerID())
}

func newHouseholdPlanRepositoryAdapterForOwner(store Store, ownerID string) (*HouseholdPlanRepositoryAdapter, error) {
	if store == nil || !validHouseholdPlanOwnerID(ownerID) {
		return nil, agentcontext.ErrHouseholdPlanOwnerMismatch
	}
	port, ok := store.(householdPlanStorePort)
	if !ok || port == nil {
		return nil, agentcontext.ErrHouseholdPlanUnavailable
	}
	return &HouseholdPlanRepositoryAdapter{store: port, ownerID: ownerID}, nil
}

func newSyntheticHouseholdPlanRepositoryAdapterForOwner(store Store, ownerID string) (*HouseholdPlanRepositoryAdapter, error) {
	return newHouseholdPlanRepositoryAdapterForOwner(store, ownerID)
}

func (a *HouseholdPlanRepositoryAdapter) Snapshot(ctx context.Context) (agentcontext.HouseholdPlanSnapshot, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) {
		return agentcontext.HouseholdPlanSnapshot{}, agentcontext.ErrHouseholdPlanUnavailable
	}
	record, err := a.store.loadHouseholdPlan(ctx, a.ownerID)
	if err != nil {
		return agentcontext.HouseholdPlanSnapshot{}, adaptHouseholdPlanRepositoryError(err)
	}
	return householdPlanSnapshot(record, a.ownerID)
}

func (a *HouseholdPlanRepositoryAdapter) Save(
	ctx context.Context,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	plan agentcontext.HouseholdPlan,
) (agentcontext.HouseholdPlanWriteResult, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) || !validStoreID(expectedStoreID) {
		return agentcontext.HouseholdPlanWriteResult{}, agentcontext.ErrHouseholdPlanInvalid
	}
	wantDigest, err := agentcontext.HouseholdPlanDigest(plan)
	if err != nil {
		return agentcontext.HouseholdPlanWriteResult{}, err
	}
	written, err := a.store.saveHouseholdPlan(ctx, a.ownerID, expectedStoreID, expectedStoreRevision, expectedPlanRevision, plan)
	if err != nil {
		return agentcontext.HouseholdPlanWriteResult{}, adaptHouseholdPlanRepositoryError(err)
	}
	if written.OwnerID != a.ownerID {
		return agentcontext.HouseholdPlanWriteResult{}, agentcontext.ErrHouseholdPlanOwnerMismatch
	}
	if written.StoreID != expectedStoreID {
		return agentcontext.HouseholdPlanWriteResult{}, agentcontext.ErrHouseholdPlanStoreMismatch
	}
	if expectedPlanRevision == ^uint64(0) || expectedStoreRevision == ^uint64(0) ||
		written.PlanRevision != expectedPlanRevision+1 || written.StoreRevision != expectedStoreRevision+1 ||
		written.PlanStoreRevision != written.StoreRevision || written.Digest != wantDigest || written.Plan == nil {
		return agentcontext.HouseholdPlanWriteResult{}, errors.Join(agentcontext.ErrHouseholdPlanReadbackMismatch, ErrCorruptStore)
	}
	writtenDigest, err := agentcontext.HouseholdPlanDigest(*written.Plan)
	if err != nil || writtenDigest != wantDigest {
		return agentcontext.HouseholdPlanWriteResult{}, errors.Join(agentcontext.ErrHouseholdPlanReadbackMismatch, ErrCorruptStore)
	}
	readback, err := a.store.loadHouseholdPlan(ctx, a.ownerID)
	if err != nil {
		return agentcontext.HouseholdPlanWriteResult{}, adaptHouseholdPlanRepositoryError(err)
	}
	if readback.OwnerID != a.ownerID {
		return agentcontext.HouseholdPlanWriteResult{}, agentcontext.ErrHouseholdPlanOwnerMismatch
	}
	if readback.StoreID != written.StoreID {
		return agentcontext.HouseholdPlanWriteResult{}, agentcontext.ErrHouseholdPlanStoreMismatch
	}
	if readback.PlanRevision > written.PlanRevision {
		return agentcontext.HouseholdPlanWriteResult{}, errors.Join(agentcontext.ErrHouseholdPlanStale, agentcontext.ErrHouseholdPlanReadbackMismatch)
	}
	if readback.StoreRevision < written.PlanStoreRevision || !sameHouseholdPlanRecord(written, readback) || readback.Plan == nil {
		return agentcontext.HouseholdPlanWriteResult{}, errors.Join(agentcontext.ErrHouseholdPlanReadbackMismatch, ErrCorruptStore)
	}
	snapshot, err := householdPlanSnapshot(readback, a.ownerID)
	if err != nil {
		return agentcontext.HouseholdPlanWriteResult{}, err
	}
	digest, err := agentcontext.HouseholdPlanDigest(*readback.Plan)
	if err != nil || digest != readback.Digest {
		return agentcontext.HouseholdPlanWriteResult{}, errors.Join(agentcontext.ErrHouseholdPlanReadbackMismatch, ErrCorruptStore)
	}
	receipt := agentcontext.HouseholdPlanReadbackReceipt{
		OwnerBinding:           snapshot.OwnerBinding,
		StoreID:                snapshot.StoreID,
		CommittedStoreRevision: snapshot.PlanStoreRevision,
		PlanRevision:           snapshot.PlanRevision,
		Digest:                 snapshot.Digest,
	}
	return agentcontext.HouseholdPlanWriteResult{Snapshot: snapshot, Receipt: receipt}, nil
}

func (s *store) loadHouseholdPlan(ctx context.Context, ownerID string) (householdPlanRecord, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return householdPlanRecord{}, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return householdPlanRecord{}, agentcontext.ErrHouseholdPlanOwnerMismatch
	}
	tx, err := s.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return householdPlanRecord{}, fmt.Errorf("%w: begin household plan snapshot: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return householdPlanRecord{}, err
	}
	return readHouseholdPlanRecord(ctx, tx, ownerID, storeID, storeRevision)
}

func readHouseholdPlanRecord(ctx context.Context, tx *sql.Tx, ownerID, storeID string, storeRevision uint64) (householdPlanRecord, error) {
	if !validHouseholdPlanOwnerID(ownerID) || !validStoreID(storeID) {
		return householdPlanRecord{}, agentcontext.ErrHouseholdPlanOwnerMismatch
	}
	record := householdPlanRecord{OwnerID: ownerID, StoreID: storeID, StoreRevision: storeRevision}
	var schemaVersion int
	var planRevision int64
	var rowStoreRevision int64
	var payload []byte
	var digest string
	err := tx.QueryRowContext(ctx, `SELECT schema_version, plan_revision, store_revision, payload, canonical_sha256 FROM `+householdPlanTable+` WHERE owner_id = ?`, ownerID).
		Scan(&schemaVersion, &planRevision, &rowStoreRevision, &payload, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return record, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return householdPlanRecord{}, ctx.Err()
		}
		return householdPlanRecord{}, fmt.Errorf("%w: read household plan row: %v", ErrCorruptStore, err)
	}
	if schemaVersion != agentcontext.HouseholdPlanSchemaVersion || planRevision < 1 || rowStoreRevision < 1 ||
		uint64(rowStoreRevision) > storeRevision || uint64(planRevision) > uint64(rowStoreRevision) || !validSHA256Digest(digest) {
		return householdPlanRecord{}, fmt.Errorf("%w: household plan metadata is invalid", ErrCorruptStore)
	}
	plan, err := decodeHouseholdPlan(payload)
	if err != nil {
		return householdPlanRecord{}, err
	}
	canonicalDigest, err := agentcontext.HouseholdPlanDigest(plan)
	if err != nil || canonicalDigest != digest {
		return householdPlanRecord{}, fmt.Errorf("%w: household plan digest does not match typed payload", ErrCorruptStore)
	}
	record.PlanStoreRevision = uint64(rowStoreRevision)
	record.PlanRevision = uint64(planRevision)
	record.Digest = digest
	record.Plan = &plan
	return record, nil
}

func (s *store) saveHouseholdPlan(
	ctx context.Context,
	ownerID string,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	plan agentcontext.HouseholdPlan,
) (householdPlanRecord, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return householdPlanRecord{}, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return householdPlanRecord{}, agentcontext.ErrHouseholdPlanOwnerMismatch
	}
	if !validStoreID(expectedStoreID) || expectedStoreRevision > uint64(^uint64(0)>>1) || expectedPlanRevision > uint64(^uint64(0)>>1) {
		return householdPlanRecord{}, agentcontext.ErrHouseholdPlanInvalid
	}
	digest, err := agentcontext.HouseholdPlanDigest(plan)
	if err != nil {
		return householdPlanRecord{}, err
	}
	payload, err := json.Marshal(plan)
	if err != nil {
		return householdPlanRecord{}, fmt.Errorf("%w: encode household plan: %v", ErrUnavailable, err)
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return householdPlanRecord{}, fmt.Errorf("%w: begin household plan save: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return householdPlanRecord{}, err
	}
	if storeID != expectedStoreID {
		return householdPlanRecord{}, errors.Join(agentcontext.ErrHouseholdPlanStoreMismatch, ErrStoreMismatch)
	}
	if storeRevision != expectedStoreRevision {
		return householdPlanRecord{}, agentcontext.ErrHouseholdPlanStale
	}
	current, err := readHouseholdPlanRecord(ctx, tx, ownerID, storeID, storeRevision)
	if err != nil {
		return householdPlanRecord{}, err
	}
	if current.PlanRevision != expectedPlanRevision {
		return householdPlanRecord{}, agentcontext.ErrHouseholdPlanStale
	}
	if current.Plan != nil && current.Plan.HouseholdTasks != nil && plan.HouseholdTasks == nil {
		return householdPlanRecord{}, agentcontext.ErrHouseholdPlanUpgradeRequired
	}
	nextPlanRevision, err := incrementRevision(current.PlanRevision)
	if err != nil {
		return householdPlanRecord{}, err
	}
	nextStoreRevision, err := incrementRevision(storeRevision)
	if err != nil {
		return householdPlanRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO `+householdPlanTable+`(owner_id, schema_version, plan_revision, store_revision, payload, canonical_sha256)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(owner_id) DO UPDATE SET schema_version = excluded.schema_version, plan_revision = excluded.plan_revision,
		store_revision = excluded.store_revision, payload = excluded.payload, canonical_sha256 = excluded.canonical_sha256`,
		ownerID, agentcontext.HouseholdPlanSchemaVersion, nextPlanRevision, nextStoreRevision, payload, digest); err != nil {
		return householdPlanRecord{}, fmt.Errorf("%w: write household plan: %v", ErrUnavailable, err)
	}
	if err := updateRevision(ctx, tx, storeRevision, nextStoreRevision); err != nil {
		return householdPlanRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return householdPlanRecord{}, fmt.Errorf("%w: commit household plan: %v", ErrUnavailable, err)
	}
	copyPlan := plan
	return householdPlanRecord{
		OwnerID: ownerID, StoreID: storeID, StoreRevision: nextStoreRevision,
		PlanStoreRevision: nextStoreRevision, PlanRevision: nextPlanRevision, Digest: digest, Plan: &copyPlan,
	}, nil
}

func householdPlanSnapshot(record householdPlanRecord, expectedOwnerID string) (agentcontext.HouseholdPlanSnapshot, error) {
	if record.OwnerID != expectedOwnerID || !validHouseholdPlanOwnerID(record.OwnerID) {
		return agentcontext.HouseholdPlanSnapshot{}, agentcontext.ErrHouseholdPlanOwnerMismatch
	}
	if !validStoreID(record.StoreID) || record.Plan == nil && (record.PlanStoreRevision != 0 || record.PlanRevision != 0 || record.Digest != "") ||
		record.Plan != nil && (record.PlanStoreRevision == 0 || record.PlanStoreRevision > record.StoreRevision || record.PlanRevision == 0 || record.Digest == "") {
		return agentcontext.HouseholdPlanSnapshot{}, errors.Join(agentcontext.ErrHouseholdPlanCorrupt, ErrCorruptStore)
	}
	snapshot := agentcontext.HouseholdPlanSnapshot{
		OwnerBinding:      agentcontext.HouseholdPlanOwnerBinding(record.OwnerID),
		StoreID:           record.StoreID,
		StoreRevision:     record.StoreRevision,
		PlanStoreRevision: record.PlanStoreRevision,
		PlanRevision:      record.PlanRevision,
		Digest:            record.Digest,
	}
	if record.Plan != nil {
		plan := *record.Plan
		snapshot.Plan = &plan
	}
	return snapshot, nil
}

func sameHouseholdPlanRecord(left, right householdPlanRecord) bool {
	if left.OwnerID != right.OwnerID || left.StoreID != right.StoreID || left.PlanStoreRevision != right.PlanStoreRevision ||
		left.PlanRevision != right.PlanRevision || left.Digest != right.Digest || left.Plan == nil || right.Plan == nil {
		return false
	}
	leftJSON, leftErr := json.Marshal(left.Plan)
	rightJSON, rightErr := json.Marshal(right.Plan)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func decodeHouseholdPlan(payload []byte) (agentcontext.HouseholdPlan, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var plan agentcontext.HouseholdPlan
	if err := decoder.Decode(&plan); err != nil {
		return agentcontext.HouseholdPlan{}, fmt.Errorf("%w: decode household plan: %v", ErrCorruptStore, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return agentcontext.HouseholdPlan{}, fmt.Errorf("%w: household plan has trailing JSON", ErrCorruptStore)
	}
	if err := agentcontext.ValidateHouseholdPlan(plan); err != nil {
		return agentcontext.HouseholdPlan{}, fmt.Errorf("%w: stored household plan failed validation", ErrCorruptStore)
	}
	return plan, nil
}

func validHouseholdPlanOwnerID(ownerID string) bool {
	if !strings.HasPrefix(ownerID, "bhg-owner:") || len(ownerID) != len("bhg-owner:")+sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(strings.TrimPrefix(ownerID, "bhg-owner:"))
	return err == nil && len(decoded) == sha256.Size && strings.ToLower(ownerID) == ownerID
}

func validSHA256Digest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && strings.ToLower(value) == value
}

func adaptHouseholdPlanRepositoryError(err error) error {
	switch {
	case errors.Is(err, agentcontext.ErrHouseholdPlanInvalid), errors.Is(err, agentcontext.ErrHouseholdPlanOwnerMismatch), errors.Is(err, agentcontext.ErrHouseholdPlanStale), errors.Is(err, agentcontext.ErrHouseholdPlanStoreMismatch), errors.Is(err, agentcontext.ErrHouseholdPlanReadbackMismatch):
		return err
	case errors.Is(err, agentcontext.ErrContinuityStale):
		return errors.Join(agentcontext.ErrHouseholdPlanStale, err)
	case errors.Is(err, ErrStoreMismatch):
		return errors.Join(agentcontext.ErrHouseholdPlanStoreMismatch, err)
	case errors.Is(err, ErrCorruptStore):
		return errors.Join(agentcontext.ErrHouseholdPlanCorrupt, err)
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrStoreClosed), errors.Is(err, ErrLocked):
		return errors.Join(agentcontext.ErrHouseholdPlanUnavailable, err)
	default:
		return err
	}
}
