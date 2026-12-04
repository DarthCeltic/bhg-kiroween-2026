package privatepersonal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

var ErrGmailSourceForgetConflict = errors.New("captured Gmail source is bound to mixed Continuity provenance")

// GmailSourceForgetConflictError identifies a Continuity item that includes
// versions bound both to the forgotten source and to other or absent sources.
// The operation leaves the source and all items unchanged for owner review.
type GmailSourceForgetConflictError struct {
	ContinuityItemID string
}

func (e *GmailSourceForgetConflictError) Error() string {
	return fmt.Sprintf("%v: Continuity item %q has mixed source provenance", ErrGmailSourceForgetConflict, e.ContinuityItemID)
}

func (e *GmailSourceForgetConflictError) Unwrap() error { return ErrGmailSourceForgetConflict }

// GmailSourceForgetResult reports logical removal from this active store only.
// It makes no secure-erasure, backup-management, or provider-write claim.
type GmailSourceForgetResult struct {
	SourceRef                   string `json:"source_ref"`
	SourceRemoved               bool   `json:"source_removed"`
	SourceAbsentFromActiveStore bool   `json:"source_absent_from_active_store"`
	ContinuityVersionsRemoved   int    `json:"continuity_versions_removed"`
	ContinuityItemsRemoved      int    `json:"continuity_items_removed"`
	Revision                    uint64 `json:"revision"`
	Scope                       string `json:"scope"`
	ProviderMessageDeleted      bool   `json:"provider_message_deleted"`
	BackupClaim                 string `json:"backup_claim"`
	ErasureClaim                string `json:"erasure_claim"`
}

type gmailSourceForgetContextRow struct {
	id         string
	kind       string
	payload    []byte
	updatedRev int64
	versionNum int
}

// ForgetCapturedGmailSource removes one exact owner/account-bound retained
// source and whole Continuity items whose every version is derived from that
// source. It never contacts Gmail or deletes provider data. Mixed-provenance
// items fail closed for owner review. All changes and readback checks share
// one transaction and the operation is bound to the observed store revision.
func (s *store) ForgetCapturedGmailSource(ctx context.Context, expectedStoreID string, expectedRevision uint64, ownerID, accountFingerprint, sourceRef string) (GmailSourceForgetResult, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return GmailSourceForgetResult{}, err
	}
	if !validStoreID(expectedStoreID) {
		return GmailSourceForgetResult{}, ErrStoreMismatch
	}
	if validateMailboxBinding(ownerID, accountFingerprint) != nil || !validHandle(sourceRef) {
		return GmailSourceForgetResult{}, gmail.ErrSourceNotFound
	}
	if err := s.ensureGmailSchema(ctx); err != nil {
		return GmailSourceForgetResult{}, err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return GmailSourceForgetResult{}, fmt.Errorf("%w: begin Gmail source forget: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()

	storeID, revision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return GmailSourceForgetResult{}, err
	}
	if storeID != expectedStoreID {
		return GmailSourceForgetResult{}, ErrStoreMismatch
	}
	if revision != expectedRevision {
		return GmailSourceForgetResult{}, agentcontext.ErrContinuityStale
	}

	source, err := loadCapturedSource(ctx, tx, ownerID, accountFingerprint, sourceRef)
	if err != nil {
		if errors.Is(err, gmail.ErrSourceNotFound) {
			return GmailSourceForgetResult{}, gmail.ErrSourceNotFound
		}
		return GmailSourceForgetResult{}, err
	}
	defer wipe(source.RawResponse)

	rows, err := loadGmailSourceForgetContextRows(ctx, tx, revision, sourceRef, source)
	if err != nil {
		return GmailSourceForgetResult{}, err
	}
	defer wipeGmailSourceForgetRows(rows)

	deleteSource, err := tx.ExecContext(ctx, `DELETE FROM bhg_private_personal_gmail_sources
		WHERE owner_id = ? AND account_fingerprint = ? AND source_ref = ? AND sha256 = ? AND provider_thread_id = ?`,
		ownerID, accountFingerprint, sourceRef, source.SHA256, source.ProviderThreadID)
	if err != nil {
		return GmailSourceForgetResult{}, fmt.Errorf("%w: delete captured Gmail source: %v", ErrUnavailable, err)
	}
	deletedSourceRows, err := deleteSource.RowsAffected()
	if err != nil || deletedSourceRows != 1 {
		return GmailSourceForgetResult{}, fmt.Errorf("%w: captured Gmail source changed during forget", ErrCorruptStore)
	}

	removedVersions := 0
	removedItems := 0
	for _, row := range rows {
		result, err := tx.ExecContext(ctx, `DELETE FROM bhg_private_personal_continuity
			WHERE item_id = ? AND kind = ? AND payload = ? AND updated_revision = ?`,
			row.id, row.kind, row.payload, row.updatedRev)
		if err != nil {
			return GmailSourceForgetResult{}, fmt.Errorf("%w: delete derived Continuity item: %v", ErrUnavailable, err)
		}
		changed, err := result.RowsAffected()
		if err != nil || changed != 1 {
			return GmailSourceForgetResult{}, agentcontext.ErrContinuityStale
		}
		var remaining int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_continuity WHERE item_id = ?`, row.id).Scan(&remaining); err != nil {
			return GmailSourceForgetResult{}, fmt.Errorf("%w: verify derived Continuity item removal: %v", ErrUnavailable, err)
		}
		if remaining != 0 {
			return GmailSourceForgetResult{}, fmt.Errorf("%w: deleted Continuity item remains visible", ErrCorruptStore)
		}
		removedVersions += row.versionNum
		removedItems++
	}

	newRevision, err := incrementRevision(revision)
	if err != nil {
		return GmailSourceForgetResult{}, err
	}
	if err := updateRevision(ctx, tx, revision, newRevision); err != nil {
		return GmailSourceForgetResult{}, err
	}
	var remainingSourceRows int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_gmail_sources
		WHERE owner_id = ? AND account_fingerprint = ? AND source_ref = ?`, ownerID, accountFingerprint, sourceRef).Scan(&remainingSourceRows); err != nil {
		return GmailSourceForgetResult{}, fmt.Errorf("%w: verify captured Gmail source absence: %v", ErrUnavailable, err)
	}
	if remainingSourceRows != 0 {
		return GmailSourceForgetResult{}, fmt.Errorf("%w: captured Gmail source remains visible after forget", ErrCorruptStore)
	}
	remainingRows, err := loadGmailSourceForgetContextRows(ctx, tx, newRevision, sourceRef, source)
	if err != nil {
		return GmailSourceForgetResult{}, err
	}
	defer wipeGmailSourceForgetRows(remainingRows)
	if len(remainingRows) != 0 {
		return GmailSourceForgetResult{}, fmt.Errorf("%w: derived Continuity remains visible after forget", ErrCorruptStore)
	}
	verifiedStoreID, verifiedRevision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return GmailSourceForgetResult{}, err
	}
	if verifiedStoreID != expectedStoreID || verifiedRevision != newRevision {
		return GmailSourceForgetResult{}, agentcontext.ErrContinuityStale
	}
	if err := tx.Commit(); err != nil {
		return GmailSourceForgetResult{}, fmt.Errorf("%w: commit Gmail source forget: %v", ErrUnavailable, err)
	}
	return GmailSourceForgetResult{
		SourceRef: sourceRef, SourceRemoved: true, SourceAbsentFromActiveStore: true,
		ContinuityVersionsRemoved: removedVersions, ContinuityItemsRemoved: removedItems,
		Revision: newRevision, Scope: "active_store_only", ProviderMessageDeleted: false,
		BackupClaim: "not_managed_or_verified", ErasureClaim: "not_securely_erased",
	}, nil
}

func loadGmailSourceForgetContextRows(ctx context.Context, tx *sql.Tx, revision uint64, sourceRef string, source gmail.SourceRecord) ([]gmailSourceForgetContextRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT item_id, kind, payload, updated_revision
		FROM bhg_private_personal_continuity ORDER BY item_id`)
	if err != nil {
		return nil, fmt.Errorf("%w: read Continuity before/after Gmail source forget: %v", ErrUnavailable, err)
	}
	defer rows.Close()

	items := make([]gmailSourceForgetContextRow, 0)
	completed := false
	defer func() {
		if !completed {
			wipeGmailSourceForgetRows(items)
		}
	}()
	for rows.Next() {
		var row gmailSourceForgetContextRow
		if err := rows.Scan(&row.id, &row.kind, &row.payload, &row.updatedRev); err != nil {
			wipe(row.payload)
			return nil, fmt.Errorf("%w: read Continuity row for Gmail source forget: %v", ErrCorruptStore, err)
		}
		encoded := row.payload
		defer wipe(encoded)
		item, err := decodeContinuityItem(encoded)
		if err != nil {
			return nil, err
		}
		if item.ID != row.id || item.Kind != row.kind || row.updatedRev < 1 || uint64(row.updatedRev) > revision {
			return nil, fmt.Errorf("%w: Continuity row metadata does not match its payload", ErrCorruptStore)
		}
		matchedVersions := 0
		for _, version := range item.Versions {
			if !validSourceForgetProvenance(version.Provenance) {
				return nil, fmt.Errorf("%w: Continuity provenance is invalid", ErrCorruptStore)
			}
			if version.Provenance != nil && version.Provenance.SourceKind == "gmail" && version.Provenance.SourceRef == sourceRef {
				if !matchesGmailSourceProvenance(version.Provenance, source) {
					return nil, fmt.Errorf("%w: Continuity provenance does not match the retained Gmail message", ErrCorruptStore)
				}
				matchedVersions++
			}
		}
		if matchedVersions == 0 {
			continue
		}
		if matchedVersions != len(item.Versions) {
			return nil, &GmailSourceForgetConflictError{ContinuityItemID: item.ID}
		}
		row.versionNum = len(item.Versions)
		row.payload = append([]byte(nil), encoded...)
		items = append(items, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: iterate Continuity rows for Gmail source forget: %v", ErrUnavailable, err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("%w: close Continuity rows for Gmail source forget: %v", ErrUnavailable, err)
	}
	completed = true
	return items, nil
}

func wipeGmailSourceForgetRows(rows []gmailSourceForgetContextRow) {
	for index := range rows {
		wipe(rows[index].payload)
	}
}

func matchesGmailSourceProvenance(provenance *agentcontext.ContinuityProvenance, source gmail.SourceRecord) bool {
	if provenance == nil || provenance.SourceSHA256 != source.SHA256 {
		return false
	}
	for _, message := range source.DisplayMessages {
		if message.MessageRef != provenance.MessageRef {
			continue
		}
		body := []byte(message.BodyText)
		messageDigest := sha256.Sum256(body)
		if hex.EncodeToString(messageDigest[:]) != provenance.MessageSHA256 || provenance.EndByte > len(body) ||
			!utf8.RuneStart(body[provenance.StartByte]) || provenance.EndByte < len(body) && !utf8.RuneStart(body[provenance.EndByte]) {
			return false
		}
		quoteDigest := sha256.Sum256(body[provenance.StartByte:provenance.EndByte])
		return hex.EncodeToString(quoteDigest[:]) == provenance.QuoteSHA256
	}
	return false
}

func validSourceForgetProvenance(provenance *agentcontext.ContinuityProvenance) bool {
	if provenance == nil {
		return true
	}
	if strings.TrimSpace(provenance.SourceID) == "" || len(provenance.SourceID) > 128 || !utf8.ValidString(provenance.SourceID) ||
		!validDigest(provenance.SourceSHA256) || !validDigest(provenance.QuoteSHA256) ||
		provenance.StartByte < 0 || provenance.EndByte <= provenance.StartByte ||
		provenance.CaptureMode != "owner_selected" && provenance.CaptureMode != "model_reviewed" ||
		provenance.ReviewState != "" && provenance.ReviewState != "owner_reviewed" && provenance.ReviewState != "owner_corrected" ||
		!validSourceForgetModelProvenance(provenance) {
		return false
	}
	switch provenance.SourceKind {
	case "":
		return provenance.SourceRef == "" && provenance.MessageRef == "" && provenance.MessageSHA256 == ""
	case "gmail":
		return validSourceForgetReference(provenance.SourceRef) && validSourceForgetReference(provenance.MessageRef) && validDigest(provenance.MessageSHA256)
	default:
		return false
	}
}

func validSourceForgetModelProvenance(provenance *agentcontext.ContinuityProvenance) bool {
	if provenance.ModelName == "" && provenance.ModelDigest == "" && provenance.ModelQualificationStatus == "" {
		return true
	}
	if provenance.CaptureMode != "model_reviewed" || !validSourceForgetReference(provenance.ModelName) || !validDigest(provenance.ModelDigest) {
		return false
	}
	return provenance.ModelQualificationStatus == "not_qualified" || provenance.ModelQualificationStatus == "qualified"
}

func validSourceForgetReference(value string) bool {
	if value == "" || len(value) > 128 || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}
