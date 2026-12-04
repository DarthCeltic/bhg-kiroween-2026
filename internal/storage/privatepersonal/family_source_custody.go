package privatepersonal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// SyntheticFamilySourceCustody is a separate exact-byte source table in the
// already-open service-owned protected store. It is limited to synthetic IDs
// and makes no claim about real source ownership or provider custody.
type SyntheticFamilySourceCustody interface {
	FamilySharingSourceCustodyReader
	SaveSyntheticFamilySource(context.Context, string, string, string, []byte) (FamilySharingSourceRecord, error)
	PreviewSyntheticFamilySourceForget(context.Context, string, string, string) (SyntheticFamilySourceForgetPreview, error)
	ForgetSyntheticFamilySource(context.Context, SyntheticFamilySourceForgetPreview, bool) (SyntheticFamilySourceForgetResult, error)
	ReadSyntheticFamilySourceStatus(context.Context, string, string, string) (SyntheticFamilySourceStatus, error)
	ListSyntheticFamilyCitedSourceStatuses(context.Context, string) ([]SyntheticFamilySourceStatus, error)
}

type durableSyntheticFamilySourceCustody struct {
	store *store
}

var _ SyntheticFamilySourceCustody = (*durableSyntheticFamilySourceCustody)(nil)

// NewSyntheticFamilySourceCustody binds source bytes to this exact store.
// Source bytes are not placed in the family-sharing JSON snapshot.
func NewSyntheticFamilySourceCustody(candidate Store) (SyntheticFamilySourceCustody, error) {
	concrete, ok := candidate.(*store)
	if !ok || concrete == nil || concrete.closed.Load() {
		return nil, ErrUnavailable
	}
	return &durableSyntheticFamilySourceCustody{store: concrete}, nil
}

// SaveSyntheticFamilySource creates an immutable compartment-bound source.
// A repeat with exact bytes is idempotent; reusing the reference with changed
// bytes requires a distinct source ID or reference and a new reviewed citation.
func (d *durableSyntheticFamilySourceCustody) SaveSyntheticFamilySource(ctx context.Context, adultID, sourceID, sourceRef string, sourceBytes []byte) (FamilySharingSourceRecord, error) {
	if d == nil || d.store == nil {
		return FamilySharingSourceRecord{}, ErrUnavailable
	}
	if !validSyntheticFamilySourceReference(sourceID) || !validSyntheticFamilySourceReference(sourceRef) ||
		len(sourceBytes) == 0 || len(sourceBytes) > agentcontext.FamilySharingMaxSyntheticSourceBytes || !utf8.Valid(sourceBytes) {
		return FamilySharingSourceRecord{}, agentcontext.ErrFamilySharingInvalid
	}
	input := append([]byte(nil), sourceBytes...)
	repository := &familySharingRepository{store: d.store, now: time.Now}
	return familySharingCallWithTx(repository, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (FamilySharingSourceRecord, error) {
		overview, err := state.Overview(adultID)
		if err != nil {
			return FamilySharingSourceRecord{}, err
		}
		storeID, _, err := d.store.currentStoreID(ctx, tx)
		if err != nil {
			return FamilySharingSourceRecord{}, err
		}
		if err := ensureSyntheticFamilySourceSchema(ctx, tx, storeID, true); err != nil {
			return FamilySharingSourceRecord{}, err
		}
		existing, err := d.loadSyntheticFamilySourceTx(ctx, tx, overview.CompartmentID, sourceID, sourceRef)
		if err == nil {
			if !bytes.Equal(existing.Bytes, input) {
				return FamilySharingSourceRecord{}, agentcontext.ErrFamilySharingConflict
			}
			return existing, nil
		}
		if !errors.Is(err, ErrUnavailable) {
			return FamilySharingSourceRecord{}, err
		}
		digest := sha256.Sum256(input)
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_family_sources
			(compartment_id, source_id, source_ref, store_id, source_sha256, source_bytes)
			VALUES (?, ?, ?, ?, ?, ?)`, overview.CompartmentID, sourceID, sourceRef, storeID, hex.EncodeToString(digest[:]), input); err != nil {
			return FamilySharingSourceRecord{}, fmt.Errorf("%w: persist synthetic family source: %v", ErrUnavailable, err)
		}
		return FamilySharingSourceRecord{CompartmentID: overview.CompartmentID, SourceID: sourceID, SourceRef: sourceRef, Bytes: input}, nil
	})
}

// LoadSyntheticFamilySource supports independent source inspection. Family
// item operations use loadSyntheticFamilySourceTx inside their own transaction.
func (d *durableSyntheticFamilySourceCustody) LoadSyntheticFamilySource(ctx context.Context, compartmentID, sourceID, sourceRef string) (FamilySharingSourceRecord, error) {
	if d == nil || d.store == nil {
		return FamilySharingSourceRecord{}, ErrUnavailable
	}
	if err := d.store.ensureOpen(ctx); err != nil {
		return FamilySharingSourceRecord{}, err
	}
	tx, err := d.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return FamilySharingSourceRecord{}, fmt.Errorf("%w: begin synthetic family source read: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	record, err := d.loadSyntheticFamilySourceTx(ctx, tx, compartmentID, sourceID, sourceRef)
	if err != nil {
		return FamilySharingSourceRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return FamilySharingSourceRecord{}, fmt.Errorf("%w: commit synthetic family source read: %v", ErrUnavailable, err)
	}
	return record, nil
}

func (d *durableSyntheticFamilySourceCustody) loadSyntheticFamilySourceTx(ctx context.Context, tx *sql.Tx, compartmentID, sourceID, sourceRef string) (FamilySharingSourceRecord, error) {
	if d == nil || d.store == nil || tx == nil {
		return FamilySharingSourceRecord{}, ErrUnavailable
	}
	storeID, _, err := d.store.currentStoreID(ctx, tx)
	if err != nil {
		return FamilySharingSourceRecord{}, err
	}
	if err := ensureSyntheticFamilySourceSchema(ctx, tx, storeID, false); err != nil {
		return FamilySharingSourceRecord{}, err
	}
	var byteType string
	var byteLength int
	err = tx.QueryRowContext(ctx, `SELECT typeof(source_bytes), length(CAST(source_bytes AS BLOB))
		FROM bhg_private_personal_family_sources WHERE compartment_id = ? AND source_id = ? AND source_ref = ?`,
		compartmentID, sourceID, sourceRef).Scan(&byteType, &byteLength)
	if errors.Is(err, sql.ErrNoRows) {
		return FamilySharingSourceRecord{}, ErrUnavailable
	}
	if err != nil {
		return FamilySharingSourceRecord{}, fmt.Errorf("%w: inspect synthetic family source length: %v", ErrCorruptStore, err)
	}
	if byteType != "blob" || byteLength < 1 || byteLength > agentcontext.FamilySharingMaxSyntheticSourceBytes {
		return FamilySharingSourceRecord{}, fmt.Errorf("%w: synthetic family source byte shape is invalid", ErrCorruptStore)
	}
	var record FamilySharingSourceRecord
	var persistedStoreID, storedDigest string
	err = tx.QueryRowContext(ctx, `SELECT compartment_id, source_id, source_ref, store_id, source_sha256, source_bytes
		FROM bhg_private_personal_family_sources WHERE compartment_id = ? AND source_id = ? AND source_ref = ?`,
		compartmentID, sourceID, sourceRef).Scan(&record.CompartmentID, &record.SourceID, &record.SourceRef, &persistedStoreID, &storedDigest, &record.Bytes)
	if err != nil {
		return FamilySharingSourceRecord{}, fmt.Errorf("%w: read synthetic family source: %v", ErrCorruptStore, err)
	}
	digest := sha256.Sum256(record.Bytes)
	if record.CompartmentID != compartmentID || record.SourceID != sourceID || record.SourceRef != sourceRef || persistedStoreID != storeID ||
		len(record.Bytes) != byteLength || !utf8.Valid(record.Bytes) || storedDigest != hex.EncodeToString(digest[:]) {
		return FamilySharingSourceRecord{}, fmt.Errorf("%w: synthetic family source custody binding or digest is invalid", ErrCorruptStore)
	}
	record.Bytes = append([]byte(nil), record.Bytes...)
	return record, nil
}

func validSyntheticFamilySourceReference(value string) bool {
	if !strings.HasPrefix(value, "synth-") || len(value) > 128 || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}
