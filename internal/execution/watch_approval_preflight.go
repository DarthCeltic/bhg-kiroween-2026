package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

var (
	// ErrWatchApprovalReferenceMismatch rejects a Watch request that no longer
	// binds the exact approved operation, source bytes, and frozen evidence.
	ErrWatchApprovalReferenceMismatch = errors.New("Watch approval references do not match the execution ledger")
	// ErrWatchApprovalNotPending rejects an operation with no live, unconsumed
	// approved/pending approval to contain.
	ErrWatchApprovalNotPending = errors.New("Watch approval is not approved and pending")
	// ErrWatchApprovalSourceUnavailable reports a Watch source that has no
	// independently readable synthetic source copy in the execution ledger.
	ErrWatchApprovalSourceUnavailable = errors.New("Watch source is not available in the execution ledger")
	// ErrWatchApprovalReviewHoldUnavailable keeps the Watch consumer closed
	// until an authoritative, reversible, proposal-bound hold exists.
	ErrWatchApprovalReviewHoldUnavailable = errors.New("reversible Watch approval review hold is unavailable")
)

// WatchApprovalPreflight implements Watch's containment port as a read-only
// safety seam. It validates the exact synthetic draft and returns a typed
// unavailable result for an eligible approval. It never treats an unverified
// owner-declared source path as accepted evidence or calls a provider.
type WatchApprovalPreflight struct {
	ledger *Ledger
}

var _ watch.ApprovalReviewBlocker = (*WatchApprovalPreflight)(nil)

func NewWatchApprovalPreflight(ledger *Ledger) (*WatchApprovalPreflight, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil {
		return nil, ErrLedgerUnavailable
	}
	return &WatchApprovalPreflight{ledger: ledger}, nil
}

func (p *WatchApprovalPreflight) BlockPendingApprovalForReview(ctx context.Context, block watch.ApprovalReviewBlock) error {
	if p == nil || p.ledger == nil || p.ledger.db == nil || p.ledger.lock == nil || ctx == nil {
		return ErrLedgerUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validWatchApprovalBlock(block) {
		return ErrWatchApprovalReferenceMismatch
	}
	if err := requireAvailableLedger(ctx, p.ledger); err != nil {
		return err
	}
	tx, err := p.ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	verification, err := verifyExecutionReceiptChainTx(ctx, tx)
	if err != nil {
		return err
	}
	if !verification.Verified {
		return ErrExecutionReceiptIntegrity
	}
	op, err := loadOperation(ctx, tx, block.OperationID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWatchApprovalReferenceMismatch
	}
	if err != nil {
		return ErrLedgerUnavailable
	}
	var syntheticOnly, tombstoned, decisions, attempts int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed,
		EXISTS(SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=?),
		(SELECT count(*) FROM dispatch_decisions WHERE operation_id=?),
		(SELECT count(*) FROM execution_attempts WHERE operation_id=?)
		FROM operations WHERE operation_id=?`, block.OperationID, block.OperationID, block.OperationID, block.OperationID).
		Scan(&syntheticOnly, &tombstoned, &decisions, &attempts); err != nil {
		return ErrLedgerUnavailable
	}
	if op.operationType != "invoice.draft.create" || op.environment != "sandbox" || syntheticOnly != 1 || tombstoned != 0 {
		return ErrWatchApprovalReferenceMismatch
	}
	if op.authorization != "approved" || op.execution != "pending" || decisions != 0 || attempts != 0 {
		return ErrWatchApprovalNotPending
	}
	approval, found, approvalTombstoned, err := loadLatestApprovalForOperation(ctx, tx, block.OperationID)
	if err != nil {
		return err
	}
	if !found || approvalTombstoned || approval.operationID != op.operationID {
		return ErrWatchApprovalReferenceMismatch
	}
	consumed, err := approvalIsConsumed(ctx, tx, approval.approvalID)
	if err != nil {
		return ErrLedgerUnavailable
	}
	if consumed {
		return ErrWatchApprovalNotPending
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, approval.expiresAt)
	if err != nil || !time.Now().UTC().Before(expiresAt) {
		return ErrWatchApprovalNotPending
	}
	if err := verifyOperationExactApprovalGate(ctx, tx, op.operationID, approval); err != nil {
		return err
	}
	bindings, err := loadCurrentEvidence(ctx, tx, op.operationID)
	if err != nil {
		return err
	}
	evidenceSHA, err := hashEvidenceBindings(bindings)
	if err != nil || evidenceSHA != approval.evidenceSHA256 ||
		!verifyDraftReviewPayload(op.payload, op.payloadSHA256) ||
		validateApprovalOwnerActionProof(approval, op, evidenceSHA) != nil {
		return ErrExecutionReceiptIntegrity
	}
	if !watchBlockMatchesEvidence(block, bindings) {
		return ErrWatchApprovalReferenceMismatch
	}
	baselineScope, err := readWatchSyntheticSource(ctx, tx, block.BaselineSourceID, block.BaselineSHA256)
	if err != nil {
		return err
	}
	comparisonScope, err := readWatchSyntheticSource(ctx, tx, block.ComparisonSourceID, block.ComparisonSHA256)
	if err != nil {
		return err
	}
	if baselineScope != comparisonScope || baselineScope.projectID == "" || baselineScope.agreementID == "" {
		return ErrWatchApprovalReferenceMismatch
	}
	// A digest change and owner-declared path are potential impact, not an
	// accepted amendment or retraction. The ledger's stale-approval transition
	// cannot be used here without falsely recording stale evidence.
	return ErrWatchApprovalReviewHoldUnavailable
}

type watchSourceScope struct {
	projectID   string
	agreementID string
}

func readWatchSyntheticSource(ctx context.Context, tx *sql.Tx, sourceID, expectedSHA string) (watchSourceScope, error) {
	var scope watchSourceScope
	var actualSHA, extractionState, tombstonedAt string
	var bytes []byte
	err := tx.QueryRowContext(ctx, `SELECT source.sha256, source.raw_bytes, source.project_id,
		source.agreement_id, COALESCE(extraction.new_state, source.extraction_state), COALESCE(source.tombstoned_at, '')
		FROM sources AS source JOIN synthetic_session_source_links AS link ON link.source_id=source.source_id
		LEFT JOIN source_extraction_status_events AS extraction ON extraction.source_id=source.source_id AND extraction.version=(
			SELECT MAX(latest.version) FROM source_extraction_status_events AS latest WHERE latest.source_id=source.source_id
		)
		WHERE source.source_id=? AND link.synthetic_only=1`, sourceID).
		Scan(&actualSHA, &bytes, &scope.projectID, &scope.agreementID, &extractionState, &tombstonedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return watchSourceScope{}, ErrWatchApprovalSourceUnavailable
	}
	if err != nil {
		return watchSourceScope{}, ErrLedgerUnavailable
	}
	digest := sha256.Sum256(bytes)
	if actualSHA != expectedSHA || actualSHA != hex.EncodeToString(digest[:]) || extractionState != "extracted" || tombstonedAt != "" {
		return watchSourceScope{}, ErrWatchApprovalReferenceMismatch
	}
	return scope, nil
}

func validWatchApprovalBlock(block watch.ApprovalReviewBlock) bool {
	if !operationIDPattern.MatchString(block.OperationID) || !strings.HasPrefix(block.ProposalID, "watch-review-") ||
		!isSHA256Hex(strings.TrimPrefix(block.ProposalID, "watch-review-")) ||
		!strings.HasPrefix(block.ChangeEventID, "watch-change-") ||
		!isSHA256Hex(strings.TrimPrefix(block.ChangeEventID, "watch-change-")) ||
		block.WatchID == "" || block.WatchRevision == 0 ||
		block.BaselineSourceID == "" || block.ComparisonSourceID == "" ||
		block.BaselineSourceID == block.ComparisonSourceID ||
		!isSHA256Hex(block.BaselineSHA256) || !isSHA256Hex(block.ComparisonSHA256) ||
		block.BaselineSHA256 == block.ComparisonSHA256 ||
		len(block.LineagePath) < 2 || len(block.LineagePath) > watch.RegistryPathLimit ||
		block.LineagePath[0] != block.BaselineSourceID ||
		block.LineagePath[len(block.LineagePath)-1] != block.ComparisonSourceID ||
		len(block.Evidence) == 0 || len(block.Evidence) > 32 || len(block.Citations) == 0 ||
		len(block.Citations) > watch.RegistryAssertionLimit {
		return false
	}
	seen := make(map[string]bool, len(block.LineagePath))
	for _, sourceID := range block.LineagePath {
		if sourceID == "" || len(sourceID) > 128 || strings.TrimSpace(sourceID) != sourceID || seen[sourceID] {
			return false
		}
		seen[sourceID] = true
	}
	return true
}

func watchBlockMatchesEvidence(block watch.ApprovalReviewBlock, bindings []evidenceBinding) bool {
	if len(block.Evidence) != len(bindings) {
		return false
	}
	seen := make(map[struct {
		id      string
		version int
	}]bool, len(bindings))
	baselineBound := false
	for _, evidence := range block.Evidence {
		key := struct {
			id      string
			version int
		}{evidence.AssertionID, evidence.Version}
		if seen[key] {
			return false
		}
		seen[key] = true
		matched := false
		for _, binding := range bindings {
			if evidence.AssertionID == binding.AssertionID && evidence.Version == binding.Version &&
				evidence.SourceID == binding.SourceID && evidence.SourceSHA256 == binding.SourceSHA {
				matched = true
				if binding.SourceID == block.BaselineSourceID && binding.SourceSHA == block.BaselineSHA256 {
					baselineBound = true
				}
				break
			}
		}
		if !matched || !watchBlockHasCitation(block, evidence) {
			return false
		}
	}
	return baselineBound
}

func watchBlockHasCitation(block watch.ApprovalReviewBlock, evidence watch.ImpactOperationEvidenceReference) bool {
	for _, citation := range block.Citations {
		if citation.AssertionID != evidence.AssertionID || citation.Version != evidence.Version ||
			citation.SourceID != evidence.SourceID || citation.SourceSHA256 != evidence.SourceSHA256 ||
			!citation.PotentiallyAffected || len(citation.Path) == 0 ||
			len(citation.Path) > len(block.LineagePath) ||
			!slices.Equal(citation.Path, block.LineagePath[:len(citation.Path)]) ||
			citation.Path[len(citation.Path)-1] != evidence.SourceID {
			continue
		}
		return true
	}
	return false
}
