package privatepersonal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const maxGmailPassportCreateKeys = 1024

var (
	ErrGmailPassportKeyConflict  = errors.New("Gmail Passport create key is bound to another request")
	ErrGmailPassportReplayStale  = errors.New("Gmail Passport create result is no longer current")
	ErrGmailPassportJournalLimit = errors.New("Gmail Passport create journal is full")
)

// CreateGmailContextOnce atomically records one reviewed Gmail-backed Passport
// item and its operation key. A retry can use the original reviewed revision
// or a fresh revision; key lookup precedes the revision check. The journal
// keeps tombstones after item deletion so a replay cannot create a duplicate.
func (s *store) CreateGmailContextOnce(ctx context.Context, expectedStoreID string, expectedRevision uint64, key, requestSHA256 string, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, bool, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return agentcontext.ContinuityItem{}, 0, false, err
	}
	if !validStoreID(expectedStoreID) || !gmailPassportHexDigest(key) || !gmailPassportHexDigest(requestSHA256) ||
		input.Kind != "note" || input.Provenance == nil || input.Provenance.SourceKind != "gmail" ||
		(input.Provenance.CaptureMode != "owner_selected" && input.Provenance.CaptureMode != "model_reviewed") {
		return agentcontext.ContinuityItem{}, 0, false, agentcontext.ErrContinuityInvalid
	}
	validated, err := validateCreate(input)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, false, err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, false, fmt.Errorf("%w: begin Gmail Passport create: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, revision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, false, err
	}
	if storeID != expectedStoreID {
		return agentcontext.ContinuityItem{}, revision, false, ErrStoreMismatch
	}

	item, createdRevision, found, err := lookupGmailPassportCreate(ctx, tx, revision, key, requestSHA256)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, false, err
	}
	if found {
		return item, createdRevision, true, nil
	}
	if expectedRevision != revision {
		return agentcontext.ContinuityItem{}, revision, false, agentcontext.ErrContinuityStale
	}
	var journalCount, itemCount, bytesUsed int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_gmail_passport_creates`).Scan(&journalCount); err != nil {
		return agentcontext.ContinuityItem{}, revision, false, fmt.Errorf("%w: check Gmail Passport journal capacity: %v", ErrUnavailable, err)
	}
	if journalCount >= maxGmailPassportCreateKeys {
		return agentcontext.ContinuityItem{}, revision, false, ErrGmailPassportJournalLimit
	}
	validated.ID, err = newContinuityID()
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, false, fmt.Errorf("%w: generate Gmail Passport item ID: %v", ErrUnavailable, err)
	}
	payload, err := encodeContinuityItem(validated)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, false, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(length(payload)), 0) FROM bhg_private_personal_continuity`).Scan(&itemCount, &bytesUsed); err != nil {
		return agentcontext.ContinuityItem{}, revision, false, fmt.Errorf("%w: check Gmail Passport item capacity: %v", ErrUnavailable, err)
	}
	if itemCount >= agentcontext.MaxContinuityItems || bytesUsed+int64(len(payload)) > agentcontext.MaxContinuityStoreBytes {
		return agentcontext.ContinuityItem{}, revision, false, agentcontext.ErrContinuityLimit
	}
	nextRevision, err := incrementRevision(revision)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_continuity(item_id, kind, payload, updated_revision) VALUES (?, ?, ?, ?)`, validated.ID, validated.Kind, payload, nextRevision); err != nil {
		return agentcontext.ContinuityItem{}, revision, false, fmt.Errorf("%w: save Gmail Passport item: %v", ErrUnavailable, err)
	}
	itemDigest := sha256.Sum256(payload)
	if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_gmail_passport_creates(operation_key, request_sha256, item_id, created_revision, item_sha256) VALUES (?, ?, ?, ?, ?)`,
		key, requestSHA256, validated.ID, nextRevision, hex.EncodeToString(itemDigest[:])); err != nil {
		return agentcontext.ContinuityItem{}, revision, false, fmt.Errorf("%w: save Gmail Passport create key: %v", ErrUnavailable, err)
	}
	if err := updateRevision(ctx, tx, revision, nextRevision); err != nil {
		return agentcontext.ContinuityItem{}, revision, false, err
	}
	if err := tx.Commit(); err != nil {
		return agentcontext.ContinuityItem{}, revision, false, fmt.Errorf("%w: commit Gmail Passport create: %v", ErrUnavailable, err)
	}
	return cloneItem(validated), nextRevision, false, nil
}

// ReplayGmailContextCreate checks a persisted result without creating an item
// or consuming a one-use model grant. A missing key is not permission to write.
func (s *store) ReplayGmailContextCreate(ctx context.Context, expectedStoreID, key, requestSHA256 string) (agentcontext.ContinuityItem, uint64, bool, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return agentcontext.ContinuityItem{}, 0, false, err
	}
	if !validStoreID(expectedStoreID) || !gmailPassportHexDigest(key) || !gmailPassportHexDigest(requestSHA256) {
		return agentcontext.ContinuityItem{}, 0, false, agentcontext.ErrContinuityInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, false, fmt.Errorf("%w: begin Gmail Passport replay lookup: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, revision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, false, err
	}
	if storeID != expectedStoreID {
		return agentcontext.ContinuityItem{}, revision, false, ErrStoreMismatch
	}
	return lookupGmailPassportCreate(ctx, tx, revision, key, requestSHA256)
}

func lookupGmailPassportCreate(ctx context.Context, tx *sql.Tx, revision uint64, key, requestSHA256 string) (agentcontext.ContinuityItem, uint64, bool, error) {
	var storedRequestSHA, itemID, itemSHA string
	var createdRevision int64
	err := tx.QueryRowContext(ctx, `SELECT request_sha256, item_id, created_revision, item_sha256 FROM bhg_private_personal_gmail_passport_creates WHERE operation_key = ?`, key).
		Scan(&storedRequestSHA, &itemID, &createdRevision, &itemSHA)
	if errors.Is(err, sql.ErrNoRows) {
		return agentcontext.ContinuityItem{}, revision, false, nil
	}
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, false, fmt.Errorf("%w: read Gmail Passport create journal: %v", ErrUnavailable, err)
	}
	if !gmailPassportHexDigest(storedRequestSHA) || !validItemID(itemID) || createdRevision < 1 || uint64(createdRevision) > revision || !gmailPassportHexDigest(itemSHA) {
		return agentcontext.ContinuityItem{}, revision, false, ErrCorruptStore
	}
	if storedRequestSHA != requestSHA256 {
		return agentcontext.ContinuityItem{}, revision, false, ErrGmailPassportKeyConflict
	}
	var kind string
	var payload []byte
	var updatedRevision int64
	err = tx.QueryRowContext(ctx, `SELECT kind, payload, updated_revision FROM bhg_private_personal_continuity WHERE item_id = ?`, itemID).
		Scan(&kind, &payload, &updatedRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return agentcontext.ContinuityItem{}, revision, false, ErrGmailPassportReplayStale
	}
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, false, fmt.Errorf("%w: read Gmail Passport replay item: %v", ErrUnavailable, err)
	}
	actualSHA := sha256.Sum256(payload)
	if updatedRevision != createdRevision || hex.EncodeToString(actualSHA[:]) != itemSHA {
		return agentcontext.ContinuityItem{}, revision, false, ErrGmailPassportReplayStale
	}
	item, err := decodeContinuityItem(payload)
	if err != nil || item.ID != itemID || item.Kind != kind {
		return agentcontext.ContinuityItem{}, revision, false, ErrCorruptStore
	}
	return cloneItem(item), uint64(createdRevision), true, nil
}

func gmailPassportHexDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		decimal := character >= '0' && character <= '9'
		lowerHex := character >= 'a' && character <= 'f'
		if !decimal && !lowerHex {
			return false
		}
	}
	return true
}
