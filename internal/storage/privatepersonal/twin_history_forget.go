package privatepersonal

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

var (
	ErrProtectorTwinHistoryNotFound       = errors.New("exact Protector Twin history record was not found")
	ErrProtectorTwinHistoryReviewRequired = errors.New("exact Protector Twin history review confirmation is required")
)

// ForgetReviewed logically removes one exact redacted Twin history record from
// the active candidate snapshot. The caller must obtain owner confirmation
// through its own protected interface and bind it to the supplied record
// digest. This method does not erase database pages, WAL files, backups, or
// other copies, and it is not a vault qualification claim.
func (repository *ProtectorTwinHistoryRepository) ForgetReviewed(
	ctx context.Context,
	expectedStoreID string,
	expectedRevision uint64,
	assertionID string,
	assertionVersion int,
	reviewedRecordSHA256 string,
	confirmed bool,
) (ProtectorTwinHistorySnapshot, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if !confirmed {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryReviewRequired
	}
	if !validStoreID(expectedStoreID) || !validTwinHistoryText(assertionID, 128) || assertionVersion < 1 ||
		expectedRevision >= uint64(1<<63-1) || !canonicalTwinHistoryDigest(reviewedRecordSHA256) {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
	}

	protectorTwinHistoryStoreMu.Lock()
	defer protectorTwinHistoryStoreMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "begin history forget", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryStoreError(err)
	}
	if storeID != expectedStoreID {
		return ProtectorTwinHistorySnapshot{}, ErrStoreMismatch
	}
	exists, err := protectorTwinHistoryTableExists(ctx, tx)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if !exists {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryNotFound
	}
	if err := validateProtectorTwinHistoryTableSchema(ctx, tx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	current, currentDigest, err := readProtectorTwinHistorySnapshot(ctx, tx, storeID)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if current.Revision != expectedRevision {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
	}
	match := -1
	for index := range current.Records {
		if current.Records[index].AssertionID == assertionID && current.Records[index].AssertionVersion == assertionVersion {
			if match != -1 {
				return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryCorrupt
			}
			match = index
		}
	}
	if match < 0 {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryNotFound
	}
	encodedRecord, err := json.Marshal(current.Records[match])
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryCorrupt
	}
	actualDigest := sha256.Sum256(encodedRecord)
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(actualDigest[:])), []byte(reviewedRecordSHA256)) != 1 {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
	}

	current.Records = append(current.Records[:match], current.Records[match+1:]...)
	current.Revision = expectedRevision + 1
	payload, digest, err := encodeProtectorTwinHistorySnapshot(current)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_twin_history
		SET schema_version = ?, store_id = ?, revision = ?, payload = ?, payload_sha256 = ?
		WHERE singleton = 1 AND schema_version = ? AND store_id = ? AND revision = ? AND payload_sha256 = ?`,
		protectorTwinHistorySchemaVersion, storeID, current.Revision, payload, digest,
		protectorTwinHistorySchemaVersion, storeID, expectedRevision, currentDigest)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "update history forget", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "read history forget compare-and-swap result", err)
	}
	if rows == 0 {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
	}
	if rows != 1 {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryCorrupt
	}
	verified, _, err := readProtectorTwinHistorySnapshot(ctx, tx, storeID)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if !equalProtectorTwinHistorySnapshot(verified, current) {
		return ProtectorTwinHistorySnapshot{}, fmt.Errorf("%w: forgotten history record did not read back as absent", ErrProtectorTwinHistoryCorrupt)
	}
	for _, record := range verified.Records {
		if record.AssertionID == assertionID && record.AssertionVersion == assertionVersion {
			return ProtectorTwinHistorySnapshot{}, fmt.Errorf("%w: forgotten history record remains visible", ErrProtectorTwinHistoryCorrupt)
		}
	}
	if err := tx.Commit(); err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "commit history forget", err)
	}
	committed = true
	return verified, nil
}

func equalProtectorTwinHistorySnapshot(left, right ProtectorTwinHistorySnapshot) bool {
	leftBytes, leftErr := json.Marshal(left)
	rightBytes, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftBytes) == string(rightBytes)
}
