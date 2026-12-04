package privatepersonal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const (
	continuityDemoStoreScope = "fixed_synthetic_continuity_demo"
	continuityDemoSlot       = "community_room_booking"
	continuityDemoTitle      = "Community room planning note"
	continuityDemoV1Body     = "The community room is booked for Thursday at 4:00 for the planning session."
	continuityDemoV2Body     = "The planning session remains Thursday at 4:00. Recheck room access with the organizer on Wednesday."
	continuityDemoSource     = "Synthetic workshop note: The community room is booked for Thursday at 4:00 for the planning session."
	continuityDemoQuote      = "The community room is booked for Thursday at 4:00 for the planning session."
	continuityDemoSourceID   = "synth-continuity-room-booking-001"
	continuityDemoSourceRef  = "synth-continuity-room-booking-source-001"
	continuityDemoMessageID  = "synth-continuity-room-booking-record-001"
)

var _ agentcontext.ContinuityRepository = (*SyntheticContinuityDemoRepository)(nil)
var _ agentcontext.ContinuityRepository = unavailableSyntheticContinuityDemoRepository{}

// SyntheticContinuityDemoRepository exposes one fixed cited fixture through
// the installed service. It is deliberately separate from the general
// Continuity table and cannot retain arbitrary owner or imported content.
type SyntheticContinuityDemoRepository struct {
	store *store
}

// SyntheticContinuityDemoRepositoryProvider exposes only the fixed demo
// repository from a service-owned wrapper around this package's private store.
// Implementations must bind the repository to that same store and must not
// expose the general personal-data repository through this interface.
type SyntheticContinuityDemoRepositoryProvider interface {
	FixedSyntheticContinuityDemoRepository() (agentcontext.ContinuityRepository, error)
}

type unavailableSyntheticContinuityDemoRepository struct{}

func NewUnavailableSyntheticContinuityDemoRepository() agentcontext.ContinuityRepository {
	return unavailableSyntheticContinuityDemoRepository{}
}

func (unavailableSyntheticContinuityDemoRepository) Snapshot(context.Context) (agentcontext.ContinuityRepositorySnapshot, error) {
	return agentcontext.ContinuityRepositorySnapshot{}, agentcontext.ErrContinuityRepositoryUnavailable
}

func (unavailableSyntheticContinuityDemoRepository) Create(context.Context, string, uint64, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityRepositoryUnavailable
}

func (unavailableSyntheticContinuityDemoRepository) Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityRepositoryUnavailable
}

func (unavailableSyntheticContinuityDemoRepository) Correct(context.Context, string, uint64, string, int, bool, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityRepositoryUnavailable
}

func (unavailableSyntheticContinuityDemoRepository) Forget(context.Context, string, uint64, string, int, bool) (agentcontext.ContinuityForgetOutcome, error) {
	return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityRepositoryUnavailable
}

func NewSyntheticContinuityDemoRepository(candidate Store) (*SyntheticContinuityDemoRepository, error) {
	backing, ok := candidate.(*store)
	if !ok || backing == nil {
		return nil, agentcontext.ErrContinuityRepositoryUnavailable
	}
	return &SyntheticContinuityDemoRepository{store: backing}, nil
}

func syntheticContinuityDemoInput() agentcontext.ContinuityInput {
	return agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: continuityDemoTitle, Body: continuityDemoV1Body,
			Provenance: continuityDemoProvenance("owner_reviewed"),
		},
	}
}

func continuityDemoProvenance(reviewState string) *agentcontext.ContinuityProvenance {
	quoteStart := strings.Index(continuityDemoSource, continuityDemoQuote)
	if quoteStart < 0 {
		return nil
	}
	sourceBytes := []byte(continuityDemoSource)
	quoteBytes := []byte(continuityDemoQuote)
	messageBytes := append([]byte(continuityDemoMessageID+"\n"), sourceBytes...)
	sourceDigest := sha256.Sum256(sourceBytes)
	messageDigest := sha256.Sum256(messageBytes)
	quoteDigest := sha256.Sum256(quoteBytes)
	return &agentcontext.ContinuityProvenance{
		SourceID: continuityDemoSourceID, SourceKind: "synthetic",
		SourceRef: continuityDemoSourceRef, MessageRef: continuityDemoMessageID,
		SourceSHA256:  hex.EncodeToString(sourceDigest[:]),
		MessageSHA256: hex.EncodeToString(messageDigest[:]),
		StartByte:     quoteStart, EndByte: quoteStart + len(quoteBytes),
		QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
		CaptureMode: "owner_selected", ReviewState: reviewState,
	}
}

func (r *SyntheticContinuityDemoRepository) Snapshot(ctx context.Context) (agentcontext.ContinuityRepositorySnapshot, error) {
	if r == nil || r.store == nil || ctx == nil {
		return agentcontext.ContinuityRepositorySnapshot{}, agentcontext.ErrContinuityRepositoryUnavailable
	}
	if err := r.store.ensureOpen(ctx); err != nil {
		return agentcontext.ContinuityRepositorySnapshot{}, adaptContinuityRepositoryError(err)
	}
	tx, err := r.store.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return agentcontext.ContinuityRepositorySnapshot{}, unavailableSyntheticContinuityDemo("begin snapshot", err)
	}
	defer tx.Rollback()
	storeID, revision, err := readSyntheticContinuityDemoMeta(ctx, tx)
	if err != nil {
		return agentcontext.ContinuityRepositorySnapshot{}, err
	}
	item, found, err := readSyntheticContinuityDemoItem(ctx, tx, revision)
	if err != nil {
		return agentcontext.ContinuityRepositorySnapshot{}, err
	}
	items := make([]agentcontext.ContinuityItem, 0, 1)
	if found {
		items = append(items, item)
	}
	return agentcontext.ContinuityRepositorySnapshot{StoreID: storeID, Revision: revision, Items: items}, nil
}

func (r *SyntheticContinuityDemoRepository) Create(ctx context.Context, expectedStoreID string, expectedRevision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	if r == nil || r.store == nil || ctx == nil || !matchesSyntheticContinuityDemoInput(input) {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
	}
	item, err := validateCreate(input)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, err
	}
	item.ID, err = newContinuityID()
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, fmt.Errorf("%w: generate synthetic continuity item ID: %v", ErrUnavailable, err)
	}
	if err := r.store.ensureOpen(ctx); err != nil {
		return agentcontext.ContinuityItem{}, 0, adaptContinuityRepositoryError(err)
	}
	tx, err := r.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, unavailableSyntheticContinuityDemo("begin create", err)
	}
	defer tx.Rollback()
	storeID, revision, err := readSyntheticContinuityDemoMeta(ctx, tx)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if storeID != expectedStoreID {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityStoreMismatch
	}
	if revision != expectedRevision {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityStale
	}
	if _, found, err := readSyntheticContinuityDemoItem(ctx, tx, revision); err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	} else if found {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityLimit
	}
	nextRevision, err := incrementRevision(revision)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	payload, err := encodeContinuityItem(item)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_synthetic_continuity_demo(slot, item_id, kind, payload, updated_revision, synthetic_only) VALUES (?, ?, 'note', ?, ?, 1)`, continuityDemoSlot, item.ID, payload, nextRevision); err != nil {
		return agentcontext.ContinuityItem{}, revision, unavailableSyntheticContinuityDemo("write fixed synthetic item", err)
	}
	if err := updateSyntheticContinuityDemoRevision(ctx, tx, revision, nextRevision); err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if err := tx.Commit(); err != nil {
		return agentcontext.ContinuityItem{}, revision, unavailableSyntheticContinuityDemo("commit create", err)
	}
	return cloneItem(item), nextRevision, nil
}

func (*SyntheticContinuityDemoRepository) Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
}

func (r *SyntheticContinuityDemoRepository) Correct(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, expectedVersion int, confirmed bool, input agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	if r == nil || r.store == nil || ctx == nil || !confirmed || expectedVersion != 1 || !validItemID(itemID) ||
		input.Title != continuityDemoTitle || input.Body != continuityDemoV2Body || input.Topic != "" ||
		input.ValidFrom != "" || input.ValidUntil != "" || input.Provenance != nil {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
	}
	if err := r.store.ensureOpen(ctx); err != nil {
		return agentcontext.ContinuityItem{}, 0, adaptContinuityRepositoryError(err)
	}
	tx, err := r.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, unavailableSyntheticContinuityDemo("begin correction", err)
	}
	defer tx.Rollback()
	storeID, revision, err := readSyntheticContinuityDemoMeta(ctx, tx)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if storeID != expectedStoreID {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityStoreMismatch
	}
	if revision != expectedRevision {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityStale
	}
	item, found, err := readSyntheticContinuityDemoItem(ctx, tx, revision)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if !found || item.ID != itemID {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityNotFound
	}
	if len(item.Versions) != 1 || item.Versions[0].Number != expectedVersion {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityStale
	}
	version, err := validateVersion(input)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	provenance := *item.Versions[0].Provenance
	provenance.ReviewState = "owner_corrected"
	item.Versions = append(item.Versions, agentcontext.ContinuityVersion{
		Number: 2, Title: version.Title, Body: version.Body, SavedAt: time.Now().UTC(),
		Provenance: &provenance,
	})
	if !validSyntheticContinuityDemoItem(item) {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityInvalid
	}
	nextRevision, err := incrementRevision(revision)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	payload, err := encodeContinuityItem(item)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_synthetic_continuity_demo SET payload = ?, updated_revision = ? WHERE slot = ? AND item_id = ? AND synthetic_only = 1`, payload, nextRevision, continuityDemoSlot, itemID)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, unavailableSyntheticContinuityDemo("write fixed correction", err)
	}
	if err := requireOneSyntheticDemoRow(result); err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if err := updateSyntheticContinuityDemoRevision(ctx, tx, revision, nextRevision); err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if err := tx.Commit(); err != nil {
		return agentcontext.ContinuityItem{}, revision, unavailableSyntheticContinuityDemo("commit correction", err)
	}
	return cloneItem(item), nextRevision, nil
}

func (r *SyntheticContinuityDemoRepository) Forget(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, expectedVersion int, confirmed bool) (agentcontext.ContinuityForgetOutcome, error) {
	if r == nil || r.store == nil || ctx == nil || !confirmed || expectedVersion < 1 || !validItemID(itemID) {
		return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityInvalid
	}
	if err := r.store.ensureOpen(ctx); err != nil {
		return agentcontext.ContinuityForgetOutcome{}, adaptContinuityRepositoryError(err)
	}
	tx, err := r.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return agentcontext.ContinuityForgetOutcome{}, unavailableSyntheticContinuityDemo("begin forget", err)
	}
	defer tx.Rollback()
	storeID, revision, err := readSyntheticContinuityDemoMeta(ctx, tx)
	if err != nil {
		return agentcontext.ContinuityForgetOutcome{}, err
	}
	if storeID != expectedStoreID {
		return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityStoreMismatch
	}
	if revision != expectedRevision {
		return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityStale
	}
	item, found, err := readSyntheticContinuityDemoItem(ctx, tx, revision)
	if err != nil {
		return agentcontext.ContinuityForgetOutcome{}, err
	}
	if !found || item.ID != itemID {
		return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityNotFound
	}
	if len(item.Versions) == 0 || item.Versions[len(item.Versions)-1].Number != expectedVersion {
		return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityStale
	}
	nextRevision, err := incrementRevision(revision)
	if err != nil {
		return agentcontext.ContinuityForgetOutcome{}, err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM bhg_private_synthetic_continuity_demo WHERE slot = ? AND item_id = ? AND synthetic_only = 1`, continuityDemoSlot, itemID)
	if err != nil {
		return agentcontext.ContinuityForgetOutcome{}, unavailableSyntheticContinuityDemo("forget fixed synthetic item", err)
	}
	if err := requireOneSyntheticDemoRow(result); err != nil {
		return agentcontext.ContinuityForgetOutcome{}, err
	}
	if err := updateSyntheticContinuityDemoRevision(ctx, tx, revision, nextRevision); err != nil {
		return agentcontext.ContinuityForgetOutcome{}, err
	}
	if err := tx.Commit(); err != nil {
		return agentcontext.ContinuityForgetOutcome{}, unavailableSyntheticContinuityDemo("commit forget", err)
	}
	return agentcontext.ContinuityForgetOutcome{
		ItemID: itemID, Removed: true, AbsentFromStore: true, Revision: nextRevision, RemainingItems: 0,
		Retention: agentcontext.ContinuityRetentionPersistentCandidate,
		Recovery:  agentcontext.ContinuityRecoveryPersistentCandidate,
		Vault:     agentcontext.ContinuityVaultUnqualified,
		Erasure:   agentcontext.ContinuityForgetErasure,
	}, nil
}

func matchesSyntheticContinuityDemoInput(input agentcontext.ContinuityInput) bool {
	expected := continuityDemoProvenance("owner_reviewed")
	return input.Kind == "note" && input.Title == continuityDemoTitle && input.Body == continuityDemoV1Body &&
		input.Topic == "" && input.ValidFrom == "" && input.ValidUntil == "" && input.Provenance != nil &&
		expected != nil && *input.Provenance == *expected
}

func validSyntheticContinuityDemoItem(item agentcontext.ContinuityItem) bool {
	if !validItemID(item.ID) || item.Kind != "note" || (len(item.Versions) != 1 && len(item.Versions) != 2) {
		return false
	}
	first := item.Versions[0]
	expectedFirstProvenance := continuityDemoProvenance("owner_reviewed")
	if first.Number != 1 || first.Title != continuityDemoTitle || first.Body != continuityDemoV1Body ||
		first.Topic != "" || first.ValidFrom != "" || first.ValidUntil != "" || first.SavedAt.IsZero() ||
		first.Provenance == nil || expectedFirstProvenance == nil || *first.Provenance != *expectedFirstProvenance {
		return false
	}
	if len(item.Versions) == 1 {
		return true
	}
	second := item.Versions[1]
	expectedSecondProvenance := continuityDemoProvenance("owner_corrected")
	return second.Number == 2 && second.Title == continuityDemoTitle && second.Body == continuityDemoV2Body &&
		second.Topic == "" && second.ValidFrom == "" && second.ValidUntil == "" && !second.SavedAt.IsZero() &&
		second.Provenance != nil && expectedSecondProvenance != nil && *second.Provenance == *expectedSecondProvenance
}

func initializeSyntheticContinuityDemoMeta(ctx context.Context, tx *sql.Tx) error {
	var schemaVersion int
	var storeID, scope string
	var revision int64
	var syntheticOnly int
	err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision, scope, synthetic_only FROM bhg_private_synthetic_continuity_demo_meta WHERE singleton = 1`).Scan(&schemaVersion, &storeID, &revision, &scope, &syntheticOnly)
	if errors.Is(err, sql.ErrNoRows) {
		var rows int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM bhg_private_synthetic_continuity_demo) + (SELECT count(*) FROM bhg_private_synthetic_continuity_demo_meta)`).Scan(&rows); err != nil || rows != 0 {
			return fmt.Errorf("%w: refusing to initialize over orphaned synthetic Continuity rows", ErrCorruptStore)
		}
		storeID, err = newStoreID()
		if err != nil {
			return fmt.Errorf("%w: create fixed synthetic Continuity identity: %v", ErrUnavailable, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_synthetic_continuity_demo_meta(singleton, schema_version, store_id, revision, scope, synthetic_only) VALUES (1, 1, ?, 0, ?, 1)`, storeID, continuityDemoStoreScope); err != nil {
			return fmt.Errorf("%w: initialize fixed synthetic Continuity metadata: %v", ErrUnavailable, err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: read fixed synthetic Continuity metadata: %v", ErrCorruptStore, err)
	}
	if schemaVersion != 1 || !validStoreID(storeID) || revision < 0 || scope != continuityDemoStoreScope || syntheticOnly != 1 {
		return fmt.Errorf("%w: fixed synthetic Continuity metadata is invalid", ErrCorruptStore)
	}
	return nil
}

func readSyntheticContinuityDemoMeta(ctx context.Context, tx *sql.Tx) (string, uint64, error) {
	var schemaVersion int
	var storeID, scope string
	var revision int64
	var syntheticOnly int
	if err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision, scope, synthetic_only FROM bhg_private_synthetic_continuity_demo_meta WHERE singleton = 1`).Scan(&schemaVersion, &storeID, &revision, &scope, &syntheticOnly); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, fmt.Errorf("%w: fixed synthetic Continuity metadata is missing", agentcontext.ErrContinuityRepositoryCorrupt)
		}
		return "", 0, unavailableSyntheticContinuityDemo("read metadata", err)
	}
	if schemaVersion != 1 || !validStoreID(storeID) || revision < 0 || scope != continuityDemoStoreScope || syntheticOnly != 1 {
		return "", 0, agentcontext.ErrContinuityRepositoryCorrupt
	}
	return storeID, uint64(revision), nil
}

func readSyntheticContinuityDemoItem(ctx context.Context, tx *sql.Tx, revision uint64) (agentcontext.ContinuityItem, bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT slot, item_id, kind, payload, updated_revision, synthetic_only FROM bhg_private_synthetic_continuity_demo`)
	if err != nil {
		return agentcontext.ContinuityItem{}, false, unavailableSyntheticContinuityDemo("read fixed item", err)
	}
	defer rows.Close()
	var item agentcontext.ContinuityItem
	found := false
	for rows.Next() {
		var slot, rowID, kind string
		var payload []byte
		var itemRevision int64
		var syntheticOnly int
		if err := rows.Scan(&slot, &rowID, &kind, &payload, &itemRevision, &syntheticOnly); err != nil {
			return agentcontext.ContinuityItem{}, false, fmt.Errorf("%w: decode fixed synthetic Continuity row", agentcontext.ErrContinuityRepositoryCorrupt)
		}
		if found || slot != continuityDemoSlot || kind != "note" || syntheticOnly != 1 || itemRevision < 1 || uint64(itemRevision) != revision {
			return agentcontext.ContinuityItem{}, false, agentcontext.ErrContinuityRepositoryCorrupt
		}
		item, err = decodeContinuityItem(payload)
		if err != nil || item.ID != rowID || !validSyntheticContinuityDemoItem(item) {
			return agentcontext.ContinuityItem{}, false, errors.Join(agentcontext.ErrContinuityRepositoryCorrupt, err)
		}
		found = true
	}
	if err := rows.Err(); err != nil {
		return agentcontext.ContinuityItem{}, false, unavailableSyntheticContinuityDemo("enumerate fixed items", err)
	}
	return cloneItem(item), found, nil
}

func updateSyntheticContinuityDemoRevision(ctx context.Context, tx *sql.Tx, oldRevision, newRevision uint64) error {
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_synthetic_continuity_demo_meta SET revision = ? WHERE singleton = 1 AND revision = ? AND synthetic_only = 1`, newRevision, oldRevision)
	if err != nil {
		return unavailableSyntheticContinuityDemo("advance store revision", err)
	}
	return requireOneSyntheticDemoRow(result)
}

func requireOneSyntheticDemoRow(result sql.Result) error {
	count, err := result.RowsAffected()
	if err != nil {
		return unavailableSyntheticContinuityDemo("verify row mutation", err)
	}
	if count != 1 {
		return agentcontext.ErrContinuityStale
	}
	return nil
}

func unavailableSyntheticContinuityDemo(stage string, err error) error {
	return fmt.Errorf("%w: fixed synthetic Continuity %s: %v", agentcontext.ErrContinuityRepositoryUnavailable, stage, err)
}
