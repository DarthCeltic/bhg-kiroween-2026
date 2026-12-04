package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSourceFrontierClassificationIsAppendOnlyAndKeepsExtractionUnresolved(t *testing.T) {
	ledger, _, _ := prepareApprovedSyntheticDraft(t)
	insertSyntheticFrontierSource(t, ledger, "src_frontier_classification", "pending", "", "")

	snapshot, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil {
		t.Fatalf("ListUnresolvedSourceFrontier(initial): %v", err)
	}
	if len(snapshot.Sources) != 1 {
		t.Fatalf("unresolved frontier count = %d, want 1", len(snapshot.Sources))
	}
	initial := snapshot.Sources[0]
	if initial.SourceID != "src_frontier_classification" || initial.ExtractionState != "pending" || initial.ProjectID != "" || initial.AgreementID != "" {
		t.Fatalf("initial frontier entry = %#v", initial)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal frontier snapshot: %v", err)
	}
	if strings.Contains(string(encoded), "Synthetic source frontier fixture.") {
		t.Fatal("source frontier metadata exposed source text")
	}

	first, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), initial.SourceID, "project-other", "")
	if err != nil {
		t.Fatalf("ClassifyUnresolvedSourceScope(first): %v", err)
	}
	if first.ProjectID != "" || first.AgreementID != "" || first.ScopeProofStatus != "missing" || first.ExtractionState != "pending" || first.ClassificationVersion != 1 || first.ClassificationEventID == "" {
		t.Fatalf("proofless first classification = %#v; want an unscoped pending source", first)
	}
	second, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), initial.SourceID, "project-other", "agreement-corrected")
	if err != nil {
		t.Fatalf("ClassifyUnresolvedSourceScope(proofless metadata update): %v", err)
	}
	if second.ProjectID != "" || second.AgreementID != "" || second.ScopeProofStatus != "missing" || second.ExtractionState != "pending" || second.ClassificationVersion != 2 || second.SupersedesEventID != first.ClassificationEventID {
		t.Fatalf("proofless classification update = %#v; want unscoped pending source and append-only history", second)
	}
	third, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), initial.SourceID, "project-other", "")
	if err != nil || third.ProjectID != "" || third.ScopeProofStatus != "missing" || third.ClassificationVersion != 3 {
		t.Fatalf("ClassifyUnresolvedSourceScope(proofless broadening) = %+v, %v; want accepted metadata-only history and no effective scope", third, err)
	}
	fourth, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), initial.SourceID, "project-corrected", "agreement-corrected")
	if err != nil || fourth.ProjectID != "" || fourth.AgreementID != "" || fourth.ScopeProofStatus != "missing" || fourth.ClassificationVersion != 4 {
		t.Fatalf("ClassifyUnresolvedSourceScope(proofless move) = %+v, %v; want metadata-only history and no effective scope", fourth, err)
	}

	var originalProjectID, originalAgreementID, extractionState string
	if err := ledger.db.QueryRow(`SELECT project_id, agreement_id, extraction_state FROM sources WHERE source_id=?`, initial.SourceID).
		Scan(&originalProjectID, &originalAgreementID, &extractionState); err != nil {
		t.Fatalf("read immutable original source scope: %v", err)
	}
	if originalProjectID != "" || originalAgreementID != "" || extractionState != "pending" {
		t.Fatalf("original source row changed to %q/%q/%q", originalProjectID, originalAgreementID, extractionState)
	}
	var eventCount int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM source_scope_events WHERE source_id=?`, initial.SourceID).Scan(&eventCount); err != nil || eventCount != 4 {
		t.Fatalf("scope event count = %d, err=%v; want 4", eventCount, err)
	}
	if _, err := ledger.db.Exec(`UPDATE source_scope_events SET project_id='project-tampered' WHERE source_id=?`, initial.SourceID); err == nil {
		t.Fatal("scope event update unexpectedly succeeded")
	}
	if _, err := ledger.db.Exec(`DELETE FROM source_scope_events WHERE source_id=?`, initial.SourceID); err == nil {
		t.Fatal("scope event deletion unexpectedly succeeded")
	}
	verifyHistoryChain(t, ledger.db)
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SourceScopeClassificationsChecked != 4 || verification.SourceScopeProofReceiptsChecked != 0 {
		t.Fatalf("VerifyExecutionReceiptChain(proofless metadata classifications) = %#v, %v; want four verified events and no proof receipts", verification, err)
	}
	var linkedEvents int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM source_scope_events AS scope
		JOIN history_events AS event ON event.sequence=scope.history_sequence
		WHERE scope.source_id=? AND event.event_kind='source.scope.classified'
		AND event.entity_id=scope.scope_event_id AND event.detail_sha256=scope.event_sha256`, initial.SourceID).Scan(&linkedEvents); err != nil || linkedEvents != 4 {
		t.Fatalf("classification history links = %d, error %v; want 4", linkedEvents, err)
	}
}

func TestExecutionReceiptVerifierRejectsTamperedOrOrphanedScopeClassifications(t *testing.T) {
	t.Run("tampered scope digest", func(t *testing.T) {
		ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
		insertSyntheticFrontierSource(t, ledger, "src_frontier_tamper", "pending", "", "")
		if _, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), "src_frontier_tamper", "project-other", "agreement-other"); err != nil {
			t.Fatalf("ClassifyUnresolvedSourceScope(synthetic): %v", err)
		}
		if _, err := ledger.db.Exec(`DROP TRIGGER source_scope_events_no_update`); err != nil {
			t.Fatalf("disable append-only guard for isolated tamper fixture: %v", err)
		}
		if _, err := ledger.db.Exec(`UPDATE source_scope_events SET project_id='project-synthetic', agreement_id='agreement-synthetic' WHERE source_id='src_frontier_tamper'`); err != nil {
			t.Fatalf("tamper isolated classification fixture: %v", err)
		}
		if _, err := ledger.VerifyExecutionReceiptChain(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
			t.Fatalf("VerifyExecutionReceiptChain(tampered scope): %v, want ErrExecutionReceiptIntegrity", err)
		}
		if _, err := ledger.ListUnresolvedSourceFrontier(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
			t.Fatalf("ListUnresolvedSourceFrontier(tampered scope): %v, want ErrExecutionReceiptIntegrity", err)
		}
		if _, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), "src_frontier_tamper", "project-synthetic", "agreement-synthetic"); !errors.Is(err, ErrExecutionReceiptIntegrity) {
			t.Fatalf("ClassifyUnresolvedSourceScope(tampered prior history): %v, want ErrExecutionReceiptIntegrity", err)
		}
		creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
		if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrApprovalRejected) {
			t.Fatalf("dispatchDraft(after proofless classification): %v, want revoked-approval denial", err)
		}
		if creator.calls != 0 {
			t.Fatalf("provider transport calls after scope-history tampering = %d, want 0", creator.calls)
		}
		var authorization, executionStatus string
		if err := ledger.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).
			Scan(&authorization, &executionStatus); err != nil {
			t.Fatalf("read operation after scope-history tampering: %v", err)
		}
		if authorization != "revoked" || executionStatus != "blocked" {
			t.Fatalf("operation after proofless scope classification = %q/%q, want revoked/blocked", authorization, executionStatus)
		}
	})

	t.Run("orphaned classification history", func(t *testing.T) {
		ledger, _, _ := prepareApprovedSyntheticDraft(t)
		insertSyntheticFrontierSource(t, ledger, "src_frontier_orphan", "failed", "", "")
		if _, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), "src_frontier_orphan", "project-synthetic", ""); err != nil {
			t.Fatalf("ClassifyUnresolvedSourceScope(synthetic): %v", err)
		}
		if _, err := ledger.db.Exec(`DROP TRIGGER source_scope_events_no_delete`); err != nil {
			t.Fatalf("disable append-only guard for isolated orphan fixture: %v", err)
		}
		if _, err := ledger.db.Exec(`DELETE FROM source_scope_events WHERE source_id='src_frontier_orphan'`); err != nil {
			t.Fatalf("remove isolated classification row: %v", err)
		}
		if _, err := ledger.VerifyExecutionReceiptChain(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
			t.Fatalf("VerifyExecutionReceiptChain(orphaned classification): %v, want ErrExecutionReceiptIntegrity", err)
		}
	})
}

func TestSourceFrontierClassificationNeverNarrowsWithoutProof(t *testing.T) {
	tests := []struct {
		name        string
		projectID   string
		agreementID string
	}{
		{name: "unrelated exact scope supplied without proof", projectID: "project-other", agreementID: "agreement-other"},
		{name: "matching project scope supplied without proof", projectID: "project-synthetic"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
			insertSyntheticFrontierSource(t, ledger, "src_frontier_dispatch", "failed", "", "")
			classified, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), "src_frontier_dispatch", test.projectID, test.agreementID)
			if err != nil {
				t.Fatalf("ClassifyUnresolvedSourceScope: %v", err)
			}
			if classified.ExtractionState != "failed" || classified.ProjectID != "" || classified.AgreementID != "" || classified.ScopeProofStatus != "missing" {
				t.Fatalf("proofless classification output = %+v; want failed source to remain unscoped", classified)
			}

			creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
			_, dispatchErr := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant")
			if !errors.Is(dispatchErr, ErrApprovalRejected) {
				t.Fatalf("dispatch with proofless %s = %v, want revoked-approval rejection", test.name, dispatchErr)
			}
			if creator.calls != 0 {
				t.Fatalf("provider transport calls for proofless classification = %d, want 0", creator.calls)
			}
			var authorization, executionStatus string
			if err := ledger.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).
				Scan(&authorization, &executionStatus); err != nil {
				t.Fatalf("read operation after blocked classification: %v", err)
			}
			if authorization != "revoked" || executionStatus != "blocked" {
				t.Fatalf("operation after blocked source = %q/%q, want revoked/blocked", authorization, executionStatus)
			}
			assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "matching_unresolved_source")
			var attempts int
			if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil || attempts != 0 {
				t.Fatalf("attempt count after blocked source = %d, err=%v; want 0", attempts, err)
			}
		})
	}
}

func TestSourceFrontierListingRejectsQuarantinedLedgerAndExtractedClassification(t *testing.T) {
	ledger, _, _ := prepareApprovedSyntheticDraft(t)
	insertSyntheticFrontierSource(t, ledger, "src_frontier_extracted", "extracted", "", "")
	if _, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), "src_frontier_extracted", "project-synthetic", "agreement-synthetic"); !errors.Is(err, ErrSourceFrontierNotClassifiable) {
		t.Fatalf("classify extracted source error = %v, want ErrSourceFrontierNotClassifiable", err)
	}
	if _, err := ledger.db.Exec(`UPDATE runtime_state SET restore_quarantined=1 WHERE id=1`); err != nil {
		t.Fatalf("quarantine synthetic ledger: %v", err)
	}
	if _, err := ledger.ListUnresolvedSourceFrontier(context.Background()); !errors.Is(err, ErrLedgerQuarantined) {
		t.Fatalf("ListUnresolvedSourceFrontier(quarantined) error = %v, want ErrLedgerQuarantined", err)
	}
}

func TestSyntheticSessionSourceSyncKeepsSameIDAndHashBindsExtractionCompletion(t *testing.T) {
	ledger, _, _ := prepareApprovedSyntheticDraft(t)
	content := []byte("Synthetic session source for the PayPal readiness rehearsal.")
	digest := sha256.Sum256(content)
	source := SyntheticSessionSource{
		SourceID: "src_session_mirror", Filename: "synthetic-session.txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: hex.EncodeToString(digest[:]),
		Counterparty: "Synthetic Client",
		CreatedAt:    time.Now().UTC().Format(time.RFC3339Nano),
	}
	entry, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true)
	if err != nil {
		t.Fatalf("ImportSyntheticSessionSource(pending): %v", err)
	}
	if entry.SourceID != source.SourceID || !entry.SessionImported || entry.ExtractionState != "pending" || entry.ProjectID != source.ProjectID || entry.AgreementID != source.AgreementID {
		t.Fatalf("synced source entry = %#v; want same ID, synthetic link, initial state, and scope", entry)
	}
	snapshot, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil || len(snapshot.Sources) != 1 || snapshot.Sources[0].SourceID != source.SourceID || !snapshot.Sources[0].SessionImported {
		t.Fatalf("ListUnresolvedSourceFrontier after sync = %#v, %v; want same source ID", snapshot, err)
	}

	classified, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), source.SourceID, "project-synthetic", "")
	if err != nil || classified.SourceID != source.SourceID || classified.ExtractionState != "pending" || classified.ClassificationVersion != 1 {
		t.Fatalf("ClassifyUnresolvedSourceScope(synced session source) = %#v, %v", classified, err)
	}
	if _, err := ledger.MarkSyntheticSessionSourceExtracted(context.Background(), source.SourceID, false); !errors.Is(err, ErrInvalidSyntheticSource) {
		t.Fatalf("MarkSyntheticSessionSourceExtracted without confirmation = %v, want ErrInvalidSyntheticSource", err)
	}
	completed, err := ledger.MarkSyntheticSessionSourceExtracted(context.Background(), source.SourceID, true)
	if err != nil || completed.SourceID != source.SourceID || completed.ExtractionState != "extracted" || !completed.SessionImported {
		t.Fatalf("MarkSyntheticSessionSourceExtracted(confirmed) = %#v, %v", completed, err)
	}
	snapshot, err = ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil || len(snapshot.Sources) != 0 {
		t.Fatalf("frontier after extraction completion = %#v, %v; want no unresolved rows", snapshot, err)
	}

	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SyntheticSessionSourcesChecked != 2 || verification.SyntheticSessionAssertionsChecked != 1 || verification.SourceExtractionEventsChecked != 1 || verification.SourceScopeClassificationsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain after synthetic source lifecycle = %#v, %v", verification, err)
	}
	var sourceText string
	if err := ledger.db.QueryRow(`SELECT CAST(raw_bytes AS TEXT) FROM sources WHERE source_id=?`, source.SourceID).Scan(&sourceText); err != nil || sourceText != string(content) {
		t.Fatalf("durable mirrored source content = %q, %v; want exact synthetic text", sourceText, err)
	}

	// Repeating the sync cannot reset extraction state or duplicate history.
	replayed, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "failed", true)
	if err != nil || replayed.ExtractionState != "extracted" {
		t.Fatalf("idempotent synthetic sync = %#v, %v; want current extracted state", replayed, err)
	}
	if _, err := ledger.ImportSyntheticSessionSource(context.Background(), SyntheticSessionSource{
		SourceID: source.SourceID, Filename: source.Filename, ContentType: source.ContentType,
		Content: []byte("different synthetic bytes"), ByteLength: len("different synthetic bytes"),
		SHA256: strings.Repeat("0", 64), ProjectID: source.ProjectID, AgreementID: source.AgreementID, CreatedAt: source.CreatedAt,
	}, "pending", true); !errors.Is(err, ErrInvalidSyntheticSource) {
		t.Fatalf("sync tampered content with mismatched digest = %v, want ErrInvalidSyntheticSource", err)
	}
}

func TestSyntheticSessionSourceSyncFailsClosedOnTamperedBytesOrState(t *testing.T) {
	t.Run("source bytes changed", func(t *testing.T) {
		ledger, _, _ := prepareApprovedSyntheticDraft(t)
		source := makeSyntheticSessionSource("src_session_tampered_bytes")
		if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSource: %v", err)
		}
		if _, err := ledger.db.Exec(`DROP TRIGGER sources_content_immutable`); err != nil {
			t.Fatalf("disable immutable guard in isolated tamper fixture: %v", err)
		}
		if _, err := ledger.db.Exec(`UPDATE sources SET raw_bytes=? WHERE source_id=?`, []byte(strings.Repeat("x", len(source.Content))), source.SourceID); err != nil {
			t.Fatalf("tamper isolated synthetic source: %v", err)
		}
		if _, err := ledger.ListUnresolvedSourceFrontier(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
			t.Fatalf("ListUnresolvedSourceFrontier after byte tamper = %v, want integrity failure", err)
		}
	})

	t.Run("unrecorded extracted state", func(t *testing.T) {
		ledger, _, _ := prepareApprovedSyntheticDraft(t)
		source := makeSyntheticSessionSource("src_session_tampered_state")
		if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "failed", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSource: %v", err)
		}
		if _, err := ledger.db.Exec(`UPDATE sources SET extraction_state='extracted' WHERE source_id=?`, source.SourceID); err != nil {
			t.Fatalf("make isolated direct state change: %v", err)
		}
		if _, err := ledger.ListUnresolvedSourceFrontier(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
			t.Fatalf("ListUnresolvedSourceFrontier after direct state update = %v, want integrity failure", err)
		}
	})
}

func makeSyntheticSessionSource(sourceID string) SyntheticSessionSource {
	content := []byte("Synthetic session source fixture.")
	digest := sha256.Sum256(content)
	return SyntheticSessionSource{
		SourceID: sourceID, Filename: sourceID + ".txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: hex.EncodeToString(digest[:]),
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
}

func insertSyntheticFrontierSource(t *testing.T, ledger *Ledger, sourceID, state, projectID, agreementID string) {
	t.Helper()
	content := []byte("Synthetic source frontier fixture.")
	digest := sha256.Sum256(content)
	_, err := ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
		extraction_state, project_id, agreement_id, created_at)
		VALUES (?, ?, 'text/plain; charset=utf-8', ?, ?, ?, ?, ?, ?, ?)`,
		sourceID, sourceID+".txt", content, len(content), hex.EncodeToString(digest[:]), state, projectID, agreementID, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("insert synthetic source frontier row: %v", err)
	}
}
