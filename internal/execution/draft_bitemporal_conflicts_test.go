package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestBitemporalConflictBlocksTheExactSyntheticDraftOperation(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	cutoff := time.Now().UTC()
	importDraftConflictClaim(t, ledger, "src_rate_alternative", "ast_rate_alternative", "175 USD per hour", "2026-01-01", "", "", cutoff.Add(-time.Minute))

	input := testDraftInput()
	_, err := ledger.reserveDraft(context.Background(), draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if !errors.Is(err, ErrDraftNotReady) || !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("reserveDraft(conflicting bitemporal evidence) = %v, want fail-closed stale-evidence refusal", err)
	}
	conflict, ok := DraftEvidenceConflictFromError(err)
	if !ok {
		t.Fatalf("DraftEvidenceConflictFromError(%v) found no source-specific blocker", err)
	}
	if conflict.OperationID != input.OperationID || conflict.ValidDate != input.InvoiceDate || conflict.ProjectID != "project-synthetic" ||
		conflict.AgreementID != "agreement-synthetic" || !strings.EqualFold(conflict.Predicate, "Hourly rate") || conflict.AsKnownAt.IsZero() {
		t.Fatalf("conflict blocker = %+v, want exact operation, scope, predicate, valid date, and recorded-time cutoff", conflict)
	}
	claims := make(map[string]DraftEvidenceConflictReference, len(conflict.Claims))
	for _, claim := range conflict.Claims {
		claims[claim.AssertionID] = claim
	}
	if len(claims) != 2 || claims["ast_synthetic"].SourceID != "src_synthetic" || claims["ast_rate_alternative"].SourceID != "src_rate_alternative" {
		t.Fatalf("source-specific conflicting claims = %+v, want exact accepted assertion/source references", conflict.Claims)
	}
	if strings.Contains(err.Error(), "150 USD") || strings.Contains(err.Error(), "175 USD") || strings.Contains(err.Error(), "Synthetic agreement evidence") {
		t.Fatalf("conflict error disclosed assertion value or source quote: %v", err)
	}
	var operationCount int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM operations WHERE operation_id=?`, input.OperationID).Scan(&operationCount); err != nil {
		t.Fatalf("count operation after conflict refusal: %v", err)
	}
	if operationCount != 0 {
		t.Fatalf("operation rows after conflict refusal = %d, want none", operationCount)
	}
}

func TestBitemporalAssessmentBlocksPersistedDraftAndRetainsSourceReferences(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	input := testDraftInput()
	reserved, err := ledger.reserveDraft(context.Background(), draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve initial synthetic operation: %v", err)
	}
	importDraftConflictClaim(t, ledger, "src_rate_alternative", "ast_rate_alternative", "175 USD per hour", "2026-01-01", "", "", time.Now().UTC())

	assessedAt := time.Now().UTC()
	err = ledger.AssessPayPalDraftEvidenceAt(context.Background(), reserved.OperationID, input.InvoiceDate, assessedAt)
	if !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("AssessPayPalDraftEvidenceAt(exact operation) = %v, want bitemporal conflict", err)
	}
	conflict, ok := DraftEvidenceConflictFromError(err)
	if !ok || conflict.OperationID != reserved.OperationID || conflict.ValidDate != input.InvoiceDate || !conflict.AsKnownAt.Equal(assessedAt) {
		t.Fatalf("assessment blocker = %+v, %t; want exact persisted operation and cutoffs", conflict, ok)
	}

	if _, err := ledger.LoadSyntheticPayPalDraftReview(context.Background(), reserved.OperationID); !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("LoadSyntheticPayPalDraftReview(conflicted operation) = %v, want fail-closed stale evidence", err)
	} else if reviewConflict, ok := DraftEvidenceConflictFromError(err); !ok || reviewConflict.OperationID != reserved.OperationID {
		t.Fatalf("review blocker = %+v, %t; want exact conflict details retained", reviewConflict, ok)
	}
}

func TestBitemporalConflictRevokesTheBoundApprovalBeforeProviderEntry(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	importDraftConflictClaim(t, ledger, "src_rate_alternative", "ast_rate_alternative", "175 USD per hour", "2026-01-01", "", "", time.Now().UTC())

	assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "bitemporal_conflict")
	review, err := ledger.LoadSyntheticPayPalDraftReview(context.Background(), reserved.OperationID)
	if !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("LoadSyntheticPayPalDraftReview(revoked conflicting operation) = %+v, %v; want stale conflict", review, err)
	}
	conflict, ok := DraftEvidenceConflictFromError(err)
	if !ok || conflict.OperationID != reserved.OperationID || len(conflict.Claims) != 2 {
		t.Fatalf("revoked-operation conflict = %+v, %t; want exact operation and two source-bound claims", conflict, ok)
	}

	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(after bitemporal conflict revoked approval) = %v, want approval rejection", err)
	}
	if creator.calls != 0 {
		t.Fatalf("provider calls after bitemporal conflict = %d, want zero", creator.calls)
	}
}

func TestBitemporalDraftConsumerUsesRecordedAndValidCutoffs(t *testing.T) {
	tests := []struct {
		name      string
		recorded  time.Duration
		validFrom string
		wantBlock bool
	}{
		{name: "current knowledge and overlapping invoice date", recorded: -time.Minute, validFrom: "2026-01-01", wantBlock: true},
		{name: "claim recorded after as-known cutoff", recorded: time.Hour, validFrom: "2026-01-01"},
		{name: "claim not valid on invoice date", recorded: -time.Minute, validFrom: "2026-11-02"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger := seedSyntheticExecutionLedger(t, "", "")
			cutoff := time.Now().UTC()
			importDraftConflictClaim(t, ledger, "src_rate_alternative", "ast_rate_alternative", "175 USD per hour", test.validFrom, "", "", cutoff.Add(test.recorded))
			input := testDraftInput()
			_, err := ledger.reserveDraft(context.Background(), draftReservation{
				Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
				Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
			})
			if test.wantBlock {
				if !errors.Is(err, ErrDraftEvidenceStale) {
					t.Fatalf("reserveDraft(current overlapping claim) = %v, want stale conflict", err)
				}
				conflict, ok := DraftEvidenceConflictFromError(err)
				if !ok || conflict.AsKnownAt.IsZero() || conflict.ValidDate != input.InvoiceDate {
					t.Fatalf("source conflict details = %+v, %t; want temporal cutoffs", conflict, ok)
				}
				return
			}
			if err != nil {
				t.Fatalf("reserveDraft(noncurrent competing claim) = %v, want no bitemporal blocker", err)
			}
		})
	}
}

func TestBitemporalDraftConsumerAllowsExplicitCurrentSupersession(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	now := time.Now().UTC()
	importDraftConflictClaim(t, ledger, "src_rate_amendment", "ast_rate_amendment", "175 USD per hour", "2026-11-01", "", "ast_synthetic", now)
	input := testDraftInput()
	_, err := ledger.reserveDraft(context.Background(), draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_rate_amendment", Version: 2}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserveDraft(explicit current supersession) = %v, want exact selected successor allowed", err)
	}
}

func importDraftConflictClaim(t *testing.T, ledger *Ledger, sourceID, assertionID, value, validFrom, validUntil, supersedes string, recordedAt time.Time) {
	t.Helper()
	text := []byte("Synthetic source records an alternate payment rate for oracle testing.")
	digest := sha256.Sum256(text)
	sourceSHA := hex.EncodeToString(digest[:])
	createdAt := time.Now().UTC().Format(time.RFC3339Nano)
	source := SyntheticSessionSource{
		SourceID: sourceID, Filename: sourceID + ".txt", ContentType: "text/plain; charset=utf-8",
		Content: text, ByteLength: len(text), SHA256: sourceSHA, ProjectID: "project-synthetic",
		AgreementID: "agreement-synthetic", CreatedAt: createdAt,
	}
	assertion := SyntheticSessionAssertion{
		AssertionID: assertionID, Version: 2, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", Value: value, ValidFrom: validFrom, ValidUntil: validUntil,
		SupersedesAssertionID: supersedes, OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_" + assertionID,
		SpanStartByte: 0, SpanEndByte: len(text), SpanQuote: string(text), SpanCreatedAt: createdAt,
		SourceID: sourceID, SourceSHA256: sourceSHA, RecordedAt: recordedAt.UTC().Format(time.RFC3339Nano),
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(context.Background(), source, []SyntheticSessionAssertion{assertion}, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSourceWithAssertions(%s): %v", assertionID, err)
	}
}
