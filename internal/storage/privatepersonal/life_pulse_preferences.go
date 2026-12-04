package privatepersonal

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const lifePulsePreferencesPayloadLimit = 8192

type lifePulsePreferencesRecord struct {
	OwnerID                 string
	StoreID                 string
	StoreRevision           uint64
	PreferenceStoreRevision uint64
	PreferenceRevision      uint64
	Digest                  string
	RecordedAt              string
	Preferences             *agentcontext.LifePulsePreferences
}

type lifePulsePreferencesStorePort interface {
	loadLifePulsePreferences(context.Context, string) (lifePulsePreferencesRecord, error)
	saveLifePulsePreferences(context.Context, string, string, uint64, uint64, agentcontext.LifePulsePreferences) (lifePulsePreferencesRecord, error)
	forgetLifePulsePreferences(context.Context, string, string, uint64, uint64) (string, uint64, error)
}

// LifePulsePreferencesRepositoryAdapter binds explicitly saved interest
// phrases to one authenticated service owner. It stores no source context.
type LifePulsePreferencesRepositoryAdapter struct {
	store   lifePulsePreferencesStorePort
	ownerID string
}

var _ agentcontext.LifePulsePreferencesRepository = (*LifePulsePreferencesRepositoryAdapter)(nil)

func NewSyntheticLifePulsePreferencesRepositoryAdapter(ctx context.Context, store Store, session ownerauth.OwnerSession) (*LifePulsePreferencesRepositoryAdapter, error) {
	if ctx == nil || store == nil || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, agentcontext.ErrLifePulsePreferencesUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read protected store status: %v", agentcontext.ErrLifePulsePreferencesUnavailable, err)
	}
	if status.Locked || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		return nil, ErrEngineUnqualified
	}
	return newLifePulsePreferencesRepositoryAdapterForOwner(store, session.OwnerID())
}

func NewQualifiedLifePulsePreferencesRepositoryAdapter(ctx context.Context, store Store, session ownerauth.OwnerSession) (*LifePulsePreferencesRepositoryAdapter, error) {
	if ctx == nil || store == nil || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, agentcontext.ErrLifePulsePreferencesUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read protected store qualification status: %v", agentcontext.ErrLifePulsePreferencesUnavailable, err)
	}
	if status.Locked || !status.RealDataImportAllowed {
		return nil, ErrEngineUnqualified
	}
	return newLifePulsePreferencesRepositoryAdapterForOwner(store, session.OwnerID())
}

func newLifePulsePreferencesRepositoryAdapterForOwner(store Store, ownerID string) (*LifePulsePreferencesRepositoryAdapter, error) {
	if store == nil || !validHouseholdPlanOwnerID(ownerID) {
		return nil, agentcontext.ErrLifePulsePreferencesOwnerMismatch
	}
	port, ok := store.(lifePulsePreferencesStorePort)
	if !ok || port == nil {
		return nil, agentcontext.ErrLifePulsePreferencesUnavailable
	}
	return &LifePulsePreferencesRepositoryAdapter{store: port, ownerID: ownerID}, nil
}

func (a *LifePulsePreferencesRepositoryAdapter) Snapshot(ctx context.Context) (agentcontext.LifePulsePreferencesSnapshot, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) {
		return agentcontext.LifePulsePreferencesSnapshot{}, agentcontext.ErrLifePulsePreferencesUnavailable
	}
	record, err := a.store.loadLifePulsePreferences(ctx, a.ownerID)
	if err != nil {
		return agentcontext.LifePulsePreferencesSnapshot{}, adaptLifePulsePreferencesError(err)
	}
	return lifePulsePreferencesSnapshot(record, a.ownerID)
}

func (a *LifePulsePreferencesRepositoryAdapter) Save(ctx context.Context, expectedStoreID string, expectedStoreRevision, expectedPreferenceRevision uint64, preferences agentcontext.LifePulsePreferences) (agentcontext.LifePulsePreferencesWriteResult, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) || !validStoreID(expectedStoreID) ||
		expectedStoreRevision >= uint64(^uint64(0)>>1) || expectedPreferenceRevision >= uint64(^uint64(0)>>1) {
		return agentcontext.LifePulsePreferencesWriteResult{}, agentcontext.ErrLifePulsePreferencesInvalid
	}
	wantDigest, err := agentcontext.LifePulsePreferencesDigest(preferences)
	if err != nil {
		return agentcontext.LifePulsePreferencesWriteResult{}, err
	}
	written, err := a.store.saveLifePulsePreferences(ctx, a.ownerID, expectedStoreID, expectedStoreRevision, expectedPreferenceRevision, preferences)
	if err != nil {
		return agentcontext.LifePulsePreferencesWriteResult{}, adaptLifePulsePreferencesError(err)
	}
	if written.OwnerID != a.ownerID || written.StoreID != expectedStoreID || written.Preferences == nil ||
		written.StoreRevision != expectedStoreRevision+1 || written.PreferenceRevision != expectedPreferenceRevision+1 || written.Digest != wantDigest {
		return agentcontext.LifePulsePreferencesWriteResult{}, errors.Join(agentcontext.ErrLifePulsePreferencesReadbackMismatch, ErrCorruptStore)
	}
	readback, err := a.store.loadLifePulsePreferences(ctx, a.ownerID)
	if err != nil {
		return agentcontext.LifePulsePreferencesWriteResult{}, adaptLifePulsePreferencesError(err)
	}
	if !sameLifePulsePreferencesRecord(written, readback) || readback.StoreRevision < written.StoreRevision {
		return agentcontext.LifePulsePreferencesWriteResult{}, errors.Join(agentcontext.ErrLifePulsePreferencesReadbackMismatch, ErrCorruptStore)
	}
	snapshot, err := lifePulsePreferencesSnapshot(readback, a.ownerID)
	if err != nil {
		return agentcontext.LifePulsePreferencesWriteResult{}, err
	}
	receipt := agentcontext.LifePulsePreferencesReadbackReceipt{
		OwnerBinding: snapshot.OwnerBinding, StoreID: snapshot.StoreID, CommittedStoreRevision: written.StoreRevision,
		PreferenceRevision: written.PreferenceRevision, Digest: written.Digest,
	}
	return agentcontext.LifePulsePreferencesWriteResult{Snapshot: snapshot, Receipt: receipt}, nil
}

func (a *LifePulsePreferencesRepositoryAdapter) Forget(ctx context.Context, expectedStoreID string, expectedStoreRevision, expectedPreferenceRevision uint64) (agentcontext.LifePulsePreferencesForgetResult, error) {
	if a == nil || a.store == nil || ctx == nil || !validHouseholdPlanOwnerID(a.ownerID) || !validStoreID(expectedStoreID) {
		return agentcontext.LifePulsePreferencesForgetResult{}, agentcontext.ErrLifePulsePreferencesInvalid
	}
	storeID, nextStoreRevision, err := a.store.forgetLifePulsePreferences(ctx, a.ownerID, expectedStoreID, expectedStoreRevision, expectedPreferenceRevision)
	if err != nil {
		return agentcontext.LifePulsePreferencesForgetResult{}, adaptLifePulsePreferencesError(err)
	}
	readback, err := a.store.loadLifePulsePreferences(ctx, a.ownerID)
	if err != nil {
		return agentcontext.LifePulsePreferencesForgetResult{}, adaptLifePulsePreferencesError(err)
	}
	if readback.OwnerID != a.ownerID || readback.StoreID != storeID || readback.StoreRevision < nextStoreRevision || readback.Preferences != nil {
		return agentcontext.LifePulsePreferencesForgetResult{}, errors.Join(agentcontext.ErrLifePulsePreferencesReadbackMismatch, ErrCorruptStore)
	}
	return agentcontext.LifePulsePreferencesForgetResult{
		OwnerBinding: agentcontext.LifePulsePreferencesOwnerBinding(a.ownerID), StoreID: storeID, StoreRevision: nextStoreRevision,
		Removed: true, AbsentFromStore: true, BackupsInspected: false, Complete: false,
	}, nil
}

func (s *store) loadLifePulsePreferences(ctx context.Context, ownerID string) (lifePulsePreferencesRecord, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return lifePulsePreferencesRecord{}, agentcontext.ErrLifePulsePreferencesOwnerMismatch
	}
	tx, err := s.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return lifePulsePreferencesRecord{}, fmt.Errorf("%w: begin Life Pulse preference snapshot: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	return readLifePulsePreferencesRecord(ctx, tx, ownerID, storeID, storeRevision)
}

func readLifePulsePreferencesRecord(ctx context.Context, tx *sql.Tx, ownerID, storeID string, storeRevision uint64) (lifePulsePreferencesRecord, error) {
	if !validHouseholdPlanOwnerID(ownerID) || !validStoreID(storeID) {
		return lifePulsePreferencesRecord{}, agentcontext.ErrLifePulsePreferencesOwnerMismatch
	}
	record := lifePulsePreferencesRecord{OwnerID: ownerID, StoreID: storeID, StoreRevision: storeRevision}
	var schemaVersion int
	var preferenceRevision, rowStoreRevision int64
	var payload []byte
	var digest, recordedAt string
	err := tx.QueryRowContext(ctx, `SELECT schema_version, preference_revision, store_revision, payload, canonical_sha256, recorded_at FROM `+lifePulsePreferencesTable+` WHERE owner_id = ?`, ownerID).
		Scan(&schemaVersion, &preferenceRevision, &rowStoreRevision, &payload, &digest, &recordedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return record, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return lifePulsePreferencesRecord{}, ctx.Err()
		}
		return lifePulsePreferencesRecord{}, fmt.Errorf("%w: read Life Pulse preference row: %v", ErrCorruptStore, err)
	}
	if schemaVersion != agentcontext.LifePulsePreferencesSchemaVersion || preferenceRevision < 1 || rowStoreRevision < 1 ||
		uint64(rowStoreRevision) > storeRevision || uint64(preferenceRevision) > uint64(rowStoreRevision) ||
		len(payload) == 0 || len(payload) > lifePulsePreferencesPayloadLimit || !validSHA256Digest(digest) || strings.TrimSpace(recordedAt) == "" {
		return lifePulsePreferencesRecord{}, fmt.Errorf("%w: Life Pulse preference metadata is invalid", ErrCorruptStore)
	}
	preferences, err := decodeLifePulsePreferences(payload)
	if err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	canonicalDigest, err := agentcontext.LifePulsePreferencesDigest(preferences)
	if err != nil || canonicalDigest != digest {
		return lifePulsePreferencesRecord{}, fmt.Errorf("%w: Life Pulse preference digest does not match typed payload", ErrCorruptStore)
	}
	record.PreferenceRevision = uint64(preferenceRevision)
	record.PreferenceStoreRevision = uint64(rowStoreRevision)
	record.Digest = digest
	record.RecordedAt = recordedAt
	record.Preferences = &preferences
	return record, nil
}

func (s *store) saveLifePulsePreferences(ctx context.Context, ownerID, expectedStoreID string, expectedStoreRevision, expectedPreferenceRevision uint64, preferences agentcontext.LifePulsePreferences) (lifePulsePreferencesRecord, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return lifePulsePreferencesRecord{}, agentcontext.ErrLifePulsePreferencesOwnerMismatch
	}
	if !validStoreID(expectedStoreID) || expectedStoreRevision > uint64(^uint64(0)>>1) || expectedPreferenceRevision > uint64(^uint64(0)>>1) {
		return lifePulsePreferencesRecord{}, agentcontext.ErrLifePulsePreferencesInvalid
	}
	digest, err := agentcontext.LifePulsePreferencesDigest(preferences)
	if err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	payload, err := json.Marshal(preferences)
	if err != nil || len(payload) > lifePulsePreferencesPayloadLimit {
		return lifePulsePreferencesRecord{}, agentcontext.ErrLifePulsePreferencesInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return lifePulsePreferencesRecord{}, fmt.Errorf("%w: begin Life Pulse preference save: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	if storeID != expectedStoreID {
		return lifePulsePreferencesRecord{}, errors.Join(agentcontext.ErrLifePulsePreferencesStoreMismatch, ErrStoreMismatch)
	}
	if storeRevision != expectedStoreRevision {
		return lifePulsePreferencesRecord{}, agentcontext.ErrLifePulsePreferencesStale
	}
	current, err := readLifePulsePreferencesRecord(ctx, tx, ownerID, storeID, storeRevision)
	if err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	if current.PreferenceRevision != expectedPreferenceRevision {
		return lifePulsePreferencesRecord{}, agentcontext.ErrLifePulsePreferencesStale
	}
	nextPreferenceRevision, err := incrementRevision(current.PreferenceRevision)
	if err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	nextStoreRevision, err := incrementRevision(storeRevision)
	if err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	recordedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO `+lifePulsePreferencesTable+`(owner_id, schema_version, preference_revision, store_revision, payload, canonical_sha256, recorded_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(owner_id) DO UPDATE SET schema_version = excluded.schema_version,
		preference_revision = excluded.preference_revision, store_revision = excluded.store_revision, payload = excluded.payload,
		canonical_sha256 = excluded.canonical_sha256, recorded_at = excluded.recorded_at`,
		ownerID, agentcontext.LifePulsePreferencesSchemaVersion, nextPreferenceRevision, nextStoreRevision, payload, digest, recordedAt); err != nil {
		return lifePulsePreferencesRecord{}, fmt.Errorf("%w: write Life Pulse preferences: %v", ErrUnavailable, err)
	}
	if err := updateRevision(ctx, tx, storeRevision, nextStoreRevision); err != nil {
		return lifePulsePreferencesRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return lifePulsePreferencesRecord{}, fmt.Errorf("%w: commit Life Pulse preferences: %v", ErrUnavailable, err)
	}
	copyPreferences := preferences
	copyPreferences.Topics = append([]agentcontext.LifePulsePreferenceTopic(nil), preferences.Topics...)
	return lifePulsePreferencesRecord{OwnerID: ownerID, StoreID: storeID, StoreRevision: nextStoreRevision,
		PreferenceStoreRevision: nextStoreRevision, PreferenceRevision: nextPreferenceRevision, Digest: digest,
		RecordedAt: recordedAt, Preferences: &copyPreferences}, nil
}

func (s *store) forgetLifePulsePreferences(ctx context.Context, ownerID, expectedStoreID string, expectedStoreRevision, expectedPreferenceRevision uint64) (string, uint64, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return "", 0, err
	}
	if !validHouseholdPlanOwnerID(ownerID) {
		return "", 0, agentcontext.ErrLifePulsePreferencesOwnerMismatch
	}
	if !validStoreID(expectedStoreID) || expectedStoreRevision > uint64(^uint64(0)>>1) || expectedPreferenceRevision > uint64(^uint64(0)>>1) {
		return "", 0, agentcontext.ErrLifePulsePreferencesInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, fmt.Errorf("%w: begin Life Pulse preference forget: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, storeRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return "", 0, err
	}
	if storeID != expectedStoreID {
		return "", 0, errors.Join(agentcontext.ErrLifePulsePreferencesStoreMismatch, ErrStoreMismatch)
	}
	if storeRevision != expectedStoreRevision {
		return "", 0, agentcontext.ErrLifePulsePreferencesStale
	}
	current, err := readLifePulsePreferencesRecord(ctx, tx, ownerID, storeID, storeRevision)
	if err != nil {
		return "", 0, err
	}
	if current.Preferences == nil || current.PreferenceRevision != expectedPreferenceRevision {
		return "", 0, agentcontext.ErrLifePulsePreferencesStale
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM `+lifePulsePreferencesTable+` WHERE owner_id = ? AND preference_revision = ?`, ownerID, expectedPreferenceRevision)
	if err != nil {
		return "", 0, fmt.Errorf("%w: remove Life Pulse preferences: %v", ErrUnavailable, err)
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return "", 0, agentcontext.ErrLifePulsePreferencesStale
	}
	nextStoreRevision, err := incrementRevision(storeRevision)
	if err != nil {
		return "", 0, err
	}
	if err := updateRevision(ctx, tx, storeRevision, nextStoreRevision); err != nil {
		return "", 0, err
	}
	if err := tx.Commit(); err != nil {
		return "", 0, fmt.Errorf("%w: commit Life Pulse preference removal: %v", ErrUnavailable, err)
	}
	return storeID, nextStoreRevision, nil
}

func lifePulsePreferencesSnapshot(record lifePulsePreferencesRecord, ownerID string) (agentcontext.LifePulsePreferencesSnapshot, error) {
	if record.OwnerID != ownerID || !validHouseholdPlanOwnerID(record.OwnerID) {
		return agentcontext.LifePulsePreferencesSnapshot{}, agentcontext.ErrLifePulsePreferencesOwnerMismatch
	}
	if !validStoreID(record.StoreID) || record.Preferences == nil && (record.PreferenceStoreRevision != 0 || record.PreferenceRevision != 0 || record.Digest != "" || record.RecordedAt != "") ||
		record.Preferences != nil && (record.PreferenceStoreRevision == 0 || record.PreferenceStoreRevision > record.StoreRevision || record.PreferenceRevision == 0 || record.Digest == "" || record.RecordedAt == "") {
		return agentcontext.LifePulsePreferencesSnapshot{}, errors.Join(agentcontext.ErrLifePulsePreferencesCorrupt, ErrCorruptStore)
	}
	snapshot := agentcontext.LifePulsePreferencesSnapshot{OwnerBinding: agentcontext.LifePulsePreferencesOwnerBinding(ownerID), StoreID: record.StoreID,
		StoreRevision: record.StoreRevision, PreferenceRevision: record.PreferenceRevision, Digest: record.Digest}
	if record.Preferences != nil {
		copyPreferences := *record.Preferences
		copyPreferences.Topics = append([]agentcontext.LifePulsePreferenceTopic(nil), record.Preferences.Topics...)
		snapshot.Preferences = &copyPreferences
	}
	return snapshot, nil
}

func sameLifePulsePreferencesRecord(left, right lifePulsePreferencesRecord) bool {
	if left.OwnerID != right.OwnerID || left.StoreID != right.StoreID || left.PreferenceStoreRevision != right.PreferenceStoreRevision ||
		left.PreferenceRevision != right.PreferenceRevision || left.Digest != right.Digest || left.RecordedAt != right.RecordedAt ||
		left.Preferences == nil || right.Preferences == nil {
		return false
	}
	leftJSON, leftErr := json.Marshal(left.Preferences)
	rightJSON, rightErr := json.Marshal(right.Preferences)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func decodeLifePulsePreferences(payload []byte) (agentcontext.LifePulsePreferences, error) {
	if len(payload) == 0 || len(payload) > lifePulsePreferencesPayloadLimit {
		return agentcontext.LifePulsePreferences{}, fmt.Errorf("%w: stored Life Pulse preference payload is outside its size bound", ErrCorruptStore)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var preferences agentcontext.LifePulsePreferences
	if err := decoder.Decode(&preferences); err != nil {
		return agentcontext.LifePulsePreferences{}, fmt.Errorf("%w: decode Life Pulse preferences: %v", ErrCorruptStore, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return agentcontext.LifePulsePreferences{}, fmt.Errorf("%w: Life Pulse preferences have trailing JSON", ErrCorruptStore)
	}
	if err := agentcontext.ValidateLifePulsePreferences(preferences); err != nil {
		return agentcontext.LifePulsePreferences{}, fmt.Errorf("%w: stored Life Pulse preferences failed validation", ErrCorruptStore)
	}
	return preferences, nil
}

func adaptLifePulsePreferencesError(err error) error {
	switch {
	case errors.Is(err, agentcontext.ErrLifePulsePreferencesInvalid), errors.Is(err, agentcontext.ErrLifePulsePreferencesStale),
		errors.Is(err, agentcontext.ErrLifePulsePreferencesStoreMismatch), errors.Is(err, agentcontext.ErrLifePulsePreferencesOwnerMismatch),
		errors.Is(err, agentcontext.ErrLifePulsePreferencesReadbackMismatch):
		return err
	case errors.Is(err, ErrStoreMismatch):
		return errors.Join(agentcontext.ErrLifePulsePreferencesStoreMismatch, err)
	case errors.Is(err, ErrCorruptStore):
		return errors.Join(agentcontext.ErrLifePulsePreferencesCorrupt, err)
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrStoreClosed), errors.Is(err, ErrLocked):
		return errors.Join(agentcontext.ErrLifePulsePreferencesUnavailable, err)
	default:
		return err
	}
}
