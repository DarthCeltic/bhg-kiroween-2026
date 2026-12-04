package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

func TestWatchApprovalPreflightExactReferencesReplayWithoutMutationOrProviderCall(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	block := syntheticWatchApprovalBlock(t, ledger, reserved.OperationID)
	preflight, err := NewWatchApprovalPreflight(ledger)
	if err != nil {
		t.Fatal(err)
	}
	beforeHistory := watchPreflightCount(t, ledger, `SELECT count(*) FROM history_events`)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	for replay := 0; replay < 2; replay++ {
		if err := preflight.BlockPendingApprovalForReview(context.Background(), block); !errors.Is(err, ErrWatchApprovalReviewHoldUnavailable) {
			t.Fatalf("BlockPendingApprovalForReview(exact replay %d) error = %v, want typed missing reversible hold", replay, err)
		}
	}
	if afterHistory := watchPreflightCount(t, ledger, `SELECT count(*) FROM history_events`); afterHistory != beforeHistory {
		t.Fatalf("history events after read-only replay = %d, want %d", afterHistory, beforeHistory)
	}
	readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
	if err != nil || readiness.Status != "current" || !readiness.Current || readiness.ApprovalID != approval.ApprovalID {
		t.Fatalf("approval after unavailable hold = (%+v, %v), want unchanged current approval", readiness, err)
	}
	if creator.calls != 0 || watchPreflightCount(t, ledger, `SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, reserved.OperationID) != 0 ||
		watchPreflightCount(t, ledger, `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID) != 0 {
		t.Fatalf("preflight entered provider path: creator calls %d", creator.calls)
	}
}

func TestWatchApprovalPreflightDeniesMismatchedDigestAndUnrelatedEvidence(t *testing.T) {
	ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
	block := syntheticWatchApprovalBlock(t, ledger, reserved.OperationID)
	unrelated, unrelatedApproval := approvedUnrelatedWatchDraft(t, ledger)
	preflight, err := NewWatchApprovalPreflight(ledger)
	if err != nil {
		t.Fatal(err)
	}
	beforeHistory := watchPreflightCount(t, ledger, `SELECT count(*) FROM history_events`)
	for _, mutation := range []struct {
		name   string
		change func(*watch.ApprovalReviewBlock)
	}{
		{name: "baseline digest", change: func(b *watch.ApprovalReviewBlock) {
			b.BaselineSHA256 = strings.Repeat("f", 64)
		}},
		{name: "comparison digest", change: func(b *watch.ApprovalReviewBlock) {
			b.ComparisonSHA256 = strings.Repeat("f", 64)
		}},
		{name: "frozen evidence digest", change: func(b *watch.ApprovalReviewBlock) {
			b.Evidence[0].SourceSHA256 = strings.Repeat("f", 64)
		}},
		{name: "unrelated operation", change: func(b *watch.ApprovalReviewBlock) {
			b.OperationID = unrelated.OperationID
		}},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			changed := cloneWatchApprovalBlock(block)
			mutation.change(&changed)
			if err := preflight.BlockPendingApprovalForReview(context.Background(), changed); !errors.Is(err, ErrWatchApprovalReferenceMismatch) {
				t.Fatalf("BlockPendingApprovalForReview(%s) error = %v, want exact-reference denial", mutation.name, err)
			}
		})
	}
	missingSource := cloneWatchApprovalBlock(block)
	missingSource.ComparisonSourceID = "src_watch_not_mirrored"
	missingSource.LineagePath[len(missingSource.LineagePath)-1] = missingSource.ComparisonSourceID
	if err := preflight.BlockPendingApprovalForReview(context.Background(), missingSource); !errors.Is(err, ErrWatchApprovalSourceUnavailable) {
		t.Fatalf("BlockPendingApprovalForReview(unmirrored comparison) error = %v, want typed missing source", err)
	}
	if afterHistory := watchPreflightCount(t, ledger, `SELECT count(*) FROM history_events`); afterHistory != beforeHistory {
		t.Fatalf("history after mismatched Watch requests = %d, want %d", afterHistory, beforeHistory)
	}
	readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
	if err != nil || readiness.Status != "current" || !readiness.Current {
		t.Fatalf("unrelated/mismatched requests changed current approval: %+v, %v", readiness, err)
	}
	unrelatedReadiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), unrelated.OperationID)
	if err != nil || unrelatedReadiness.Status != "current" || !unrelatedReadiness.Current ||
		unrelatedReadiness.ApprovalID != unrelatedApproval.ApprovalID {
		t.Fatalf("unrelated approved operation changed: %+v, %v", unrelatedReadiness, err)
	}
}

func TestWatchApprovalPreflightLeavesTerminalUnknownForReconciliation(t *testing.T) {
	ledger, reserved, creator, _ := prepareUnknownSyntheticDraft(t)
	block := syntheticWatchApprovalBlock(t, ledger, reserved.OperationID)
	preflight, err := NewWatchApprovalPreflight(ledger)
	if err != nil {
		t.Fatal(err)
	}
	beforeHistory := watchPreflightCount(t, ledger, `SELECT count(*) FROM history_events`)
	if err := preflight.BlockPendingApprovalForReview(context.Background(), block); !errors.Is(err, ErrWatchApprovalNotPending) {
		t.Fatalf("BlockPendingApprovalForReview(terminal unknown) error = %v, want ineligible", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	if creator.calls != 1 || watchPreflightCount(t, ledger, `SELECT count(*) FROM history_events`) != beforeHistory {
		t.Fatalf("terminal preflight changed provider calls/history: calls %d, history %d", creator.calls,
			watchPreflightCount(t, ledger, `SELECT count(*) FROM history_events`))
	}
}

func syntheticWatchApprovalBlock(t *testing.T, ledger *Ledger, operationID string) watch.ApprovalReviewBlock {
	t.Helper()
	baselineText := []byte("Synthetic agreement evidence supports the draft.")
	baselineDigest := sha256.Sum256(baselineText)
	baselineSHA := hex.EncodeToString(baselineDigest[:])
	comparisonText := []byte("Synthetic comparison snapshot for owner review.")
	comparisonDigest := sha256.Sum256(comparisonText)
	comparisonSHA := hex.EncodeToString(comparisonDigest[:])
	comparison := SyntheticSessionSource{
		SourceID: "src_watch_comparison", Filename: "synthetic-comparison.txt", ContentType: "text/plain; charset=utf-8",
		Content: comparisonText, ByteLength: len(comparisonText), SHA256: comparisonSHA,
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if _, err := ledger.ImportSyntheticSessionSource(context.Background(), comparison, "extracted", true); err != nil {
		t.Fatalf("import synthetic comparison for Watch preflight: %v", err)
	}
	return watch.ApprovalReviewBlock{
		ProposalID: "watch-review-" + strings.Repeat("1", 64), WatchID: "watch_synthetic", WatchRevision: 2,
		ChangeEventID: "watch-change-" + strings.Repeat("2", 64), OperationID: operationID,
		BaselineSourceID: "src_synthetic", BaselineSHA256: baselineSHA,
		ComparisonSourceID: comparison.SourceID, ComparisonSHA256: comparisonSHA,
		LineagePath: []string{"src_synthetic", comparison.SourceID},
		Citations: []watch.ImpactAssertionReference{{
			AssertionID: "ast_synthetic", Version: 1, SourceID: "src_synthetic", SourceSHA256: baselineSHA,
			Path: []string{"src_synthetic"}, QuoteStatus: "missing", PotentiallyAffected: true,
		}},
		Evidence: []watch.ImpactOperationEvidenceReference{{
			AssertionID: "ast_synthetic", Version: 1, CurrentVersion: 1, CurrentVersionMatch: true,
			CurrentSourceMatch: true, SourceID: "src_synthetic", SourceSHA256: baselineSHA,
		}},
	}
}

func approvedUnrelatedWatchDraft(t *testing.T, ledger *Ledger) (reservedDraft, draftApproval) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	content := []byte("Synthetic unrelated Watch control supports a different agreement.")
	digest := sha256.Sum256(content)
	sourceSHA := hex.EncodeToString(digest[:])
	source := SyntheticSessionSource{
		SourceID: "src_watch_unrelated", Filename: "synthetic-unrelated.txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: sourceSHA,
		ProjectID: "project-watch-unrelated", AgreementID: "agreement-watch-unrelated", CreatedAt: now,
	}
	assertion := SyntheticSessionAssertion{
		AssertionID: "ast_watch_unrelated", Version: 1, ProjectID: source.ProjectID, AgreementID: source.AgreementID,
		Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01", OwnerValidation: "accepted_by_owner",
		EvidenceSpanID: "spn_watch_unrelated", SpanStartByte: 0, SpanEndByte: len(content), SpanQuote: string(content),
		SpanCreatedAt: now, SourceID: source.SourceID, SourceSHA256: sourceSHA, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, source, []SyntheticSessionAssertion{assertion}, "extracted", true); err != nil {
		t.Fatalf("import unrelated synthetic Watch evidence: %v", err)
	}
	input := testDraftInput()
	input.OperationID = "op_ffffffffffffffffffffffffffffffff"
	reserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: assertion.AssertionID, Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve unrelated Watch control: %v", err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, reserved.OperationID)
	if err != nil {
		t.Fatalf("create unrelated exact owner proof: %v", err)
	}
	approval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, reserved.OperationID, time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve unrelated Watch control: %v", err)
	}
	return reserved, approval
}

func cloneWatchApprovalBlock(block watch.ApprovalReviewBlock) watch.ApprovalReviewBlock {
	block.LineagePath = append([]string(nil), block.LineagePath...)
	block.Evidence = append([]watch.ImpactOperationEvidenceReference(nil), block.Evidence...)
	block.Citations = append([]watch.ImpactAssertionReference(nil), block.Citations...)
	for i := range block.Citations {
		block.Citations[i].Path = append([]string(nil), block.Citations[i].Path...)
	}
	return block
}

func watchPreflightCount(t *testing.T, ledger *Ledger, query string, args ...any) int {
	t.Helper()
	var count int
	if err := ledger.db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatalf("count Watch preflight ledger rows: %v", err)
	}
	return count
}
