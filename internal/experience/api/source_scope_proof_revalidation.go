package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

var errSourceScopeProofManagerUnavailable = errors.New("source-scope proof currentness is unavailable")

// withCurrentSourceScopeProofs serializes scope-sensitive API decisions and
// holds the Evidence store read lock until the callback finishes. Evidence
// mutations take its write lock before any execution-ledger callback, so this
// consistently orders Evidence -> ledger and prevents a retraction/hold from
// racing a scope-dependent ledger commit.
func (h *Handler) withCurrentSourceScopeProofs(ctx context.Context, callback func() error) error {
	if callback == nil {
		return errSourceScopeProofManagerUnavailable
	}
	h.sourceScopeProofMu.Lock()
	defer h.sourceScopeProofMu.Unlock()
	return h.withCurrentSourceScopeProofsLocked(ctx, callback)
}

func (h *Handler) withCurrentSourceScopeProofsLocked(ctx context.Context, callback func() error) error {
	manager, ok := h.activity.(ExecutionSourceScopeProofManager)
	if !ok {
		return errSourceScopeProofManagerUnavailable
	}
	proofs, err := manager.ListActiveSourceScopeProofs(ctx)
	if err != nil {
		return err
	}
	if len(proofs) == 0 {
		return callback()
	}
	if h.evidence == nil {
		for _, proof := range proofs {
			if err := manager.InvalidateSourceScopeProof(ctx, proof.ReceiptID, "evidence_unavailable", time.Now().UTC()); err != nil {
				return fmt.Errorf("invalidate source-scope proof without Evidence store: %w", err)
			}
		}
		return callback()
	}
	refs := make([]evidence.CurrentAssertionScopeProof, 0, len(proofs))
	for _, proof := range proofs {
		refs = append(refs, evidence.CurrentAssertionScopeProof{
			AssertionID: proof.AssertionID, AssertionVersion: proof.AssertionVersion, AssertionSHA256: proof.AssertionSHA256,
			ProjectID: proof.ProjectID, AgreementID: proof.AgreementID,
			SourceID: proof.EvidenceSourceID, SourceSHA256: proof.EvidenceSourceSHA256,
			SpanID: proof.SpanID, SpanStartByte: proof.SpanStartByte, SpanEndByte: proof.SpanEndByte,
			SpanSHA256: proof.SpanSHA256, ValidFrom: proof.ValidFrom, ValidUntil: proof.ValidUntil,
		})
	}
	now := time.Now().UTC()
	return h.evidence.WithAssertionScopeProofChecks(refs, now, func(checks []evidence.AssertionScopeProofCheck) error {
		if len(checks) != len(proofs) {
			return errSourceScopeProofManagerUnavailable
		}
		for index, check := range checks {
			if check.Current {
				continue
			}
			if err := manager.InvalidateSourceScopeProof(ctx, proofs[index].ReceiptID, check.Reason, now); err != nil {
				return fmt.Errorf("persist source-scope proof invalidation: %w", err)
			}
		}
		return callback()
	})
}

func writeSourceScopeProofRevalidationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errSourceScopeProofManagerUnavailable):
		writeError(w, http.StatusServiceUnavailable, "source-scope proof verification is not configured; affected sources remain unscoped")
	case errors.Is(err, execution.ErrLedgerQuarantined), errors.Is(err, execution.ErrExecutionReceiptIntegrity):
		writeError(w, http.StatusConflict, "source-scope proof history is quarantined or invalid; affected sources remain unscoped")
	case errors.Is(err, execution.ErrLedgerUnavailable):
		writeError(w, http.StatusServiceUnavailable, "source-scope proof state is unavailable; no scope-dependent action was performed")
	default:
		writeError(w, http.StatusConflict, "source-scope proof currentness could not be established; affected sources remain unscoped")
	}
}
