package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSourceScopeProofBindingRejectsNonOwnerAcceptedAssertionWithMatchingDigest(t *testing.T) {
	for _, ownerValidation := range []string{"pending", "rejected"} {
		t.Run(ownerValidation, func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatalf("sql.Open: %v", err)
			}
			db.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = db.Close() })
			for _, statement := range []string{
				`CREATE TABLE source_scope_events (scope_event_id TEXT, source_id TEXT, project_id TEXT, agreement_id TEXT)`,
				`CREATE TABLE sources (source_id TEXT, sha256 TEXT)`,
				`CREATE TABLE synthetic_session_assertion_links (
					assertion_id TEXT, assertion_version INTEGER, source_id TEXT, source_sha256 TEXT,
					assertion_sha256 TEXT, span_id TEXT, span_sha256 TEXT
				)`,
				`CREATE TABLE assertions (
					assertion_id TEXT, version INTEGER, project_id TEXT, agreement_id TEXT, predicate TEXT,
					value_text TEXT, valid_from TEXT, valid_until TEXT, supersedes_assertion_id TEXT,
					owner_validation TEXT, evidence_span_id TEXT, source_id TEXT, source_sha256 TEXT, recorded_at TEXT
				)`,
				`CREATE TABLE source_spans (span_id TEXT, start_byte INTEGER, end_byte INTEGER)`,
			} {
				if _, err := db.Exec(statement); err != nil {
					t.Fatalf("create proof-binding fixture schema: %v", err)
				}
			}

			ctx := context.Background()
			targetID := "src_scope_proof_binding_target"
			evidenceID := "src_scope_proof_binding_evidence"
			targetBytes := []byte("Synthetic unresolved target.")
			evidenceBytes := []byte("Synthetic assertion evidence states the project scope.")
			targetDigest := sha256.Sum256(targetBytes)
			evidenceDigest := sha256.Sum256(evidenceBytes)
			targetSHA := hex.EncodeToString(targetDigest[:])
			evidenceSHA := hex.EncodeToString(evidenceDigest[:])
			spanID := "spn_scope_proof_binding"
			assertionID := "ast_scope_proof_binding"
			recordedAt := time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC)
			spanDigest := sha256.Sum256(evidenceBytes)
			spanSHA := hex.EncodeToString(spanDigest[:])
			assertionMaterial := sourceScopeAssertionDigestMaterial{
				ID: assertionID, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
				Predicate: "Synthetic scope", Value: "Synthetic project and agreement", Version: 1,
				ValidFrom: "2026-01-01", OwnerValidation: ownerValidation, EvidenceSpanID: spanID,
				SourceID: evidenceID, SourceSHA256: evidenceSHA, RecordedAt: recordedAt,
			}
			encodedAssertion, err := json.Marshal(assertionMaterial)
			if err != nil {
				t.Fatalf("marshal matching assertion digest: %v", err)
			}
			assertionDigest := sha256.Sum256(encodedAssertion)
			assertionSHA := hex.EncodeToString(assertionDigest[:])
			recordedAtText := recordedAt.Format(time.RFC3339Nano)
			if _, err := db.Exec(`INSERT INTO sources(source_id, sha256) VALUES (?, ?), (?, ?)`,
				targetID, targetSHA, evidenceID, evidenceSHA); err != nil {
				t.Fatalf("insert exact target/evidence sources: %v", err)
			}
			if _, err := db.Exec(`INSERT INTO source_scope_events(scope_event_id, source_id, project_id, agreement_id)
				VALUES ('scope-event-proof-binding', ?, 'project-synthetic', 'agreement-synthetic')`, targetID); err != nil {
				t.Fatalf("insert target scope event: %v", err)
			}
			if _, err := db.Exec(`INSERT INTO assertions(assertion_id, version, project_id, agreement_id, predicate, value_text,
				valid_from, valid_until, supersedes_assertion_id, owner_validation, evidence_span_id, source_id, source_sha256, recorded_at)
				VALUES (?, 1, 'project-synthetic', 'agreement-synthetic', 'Synthetic scope', 'Synthetic project and agreement',
				'2026-01-01', '', '', ?, ?, ?, ?, ?)`, assertionID, ownerValidation, spanID, evidenceID, evidenceSHA, recordedAtText); err != nil {
				t.Fatalf("insert nonaccepted assertion: %v", err)
			}
			if _, err := db.Exec(`INSERT INTO source_spans(span_id, start_byte, end_byte) VALUES (?, 0, ?)`, spanID, len(evidenceBytes)); err != nil {
				t.Fatalf("insert exact assertion span: %v", err)
			}
			if _, err := db.Exec(`INSERT INTO synthetic_session_assertion_links(assertion_id, assertion_version, source_id,
				source_sha256, assertion_sha256, span_id, span_sha256) VALUES (?, 1, ?, ?, ?, ?, ?)`,
				assertionID, evidenceID, evidenceSHA, assertionSHA, spanID, spanSHA); err != nil {
				t.Fatalf("insert matching assertion-link digest: %v", err)
			}

			proof := SourceScopeProof{
				ClassifiedSourceID: targetID, ClassifiedSourceSHA256: targetSHA,
				AssertionID: assertionID, AssertionVersion: 1, AssertionSHA256: assertionSHA,
				ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
				SourceID: evidenceID, SourceSHA256: evidenceSHA, SpanID: spanID,
				SpanStartByte: 0, SpanEndByte: len(evidenceBytes), SpanSHA256: spanSHA,
				ValidFrom: "2026-01-01", CheckedAt: recordedAt,
			}
			tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				t.Fatalf("BeginTx: %v", err)
			}
			err = verifySourceScopeProofBinding(ctx, tx, "scope-event-proof-binding", proof)
			_ = tx.Rollback()
			if !errors.Is(err, ErrInvalidSourceScopeProof) {
				t.Fatalf("verifySourceScopeProofBinding(%s, matching assertion digest) = %v; want explicit nonaccepted-proof denial", ownerValidation, err)
			}
		})
	}
}

func TestSourceScopeProofReceiptSeparatesTargetAndEvidenceAndInvalidates(t *testing.T) {
	ctx := context.Background()
	ledger, err := OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	acceptedSource := makeSyntheticSessionSource("src_scope_proof_evidence")
	acceptedSource.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	recordedAt := time.Now().UTC().Truncate(time.Nanosecond)
	spanQuote := string(acceptedSource.Content)
	assertion := SyntheticSessionAssertion{
		AssertionID: "ast_scope_proof_evidence", Version: 1,
		ProjectID: acceptedSource.ProjectID, AgreementID: acceptedSource.AgreementID,
		Predicate: "Synthetic scope", Value: "Synthetic project and agreement",
		ValidFrom: "2026-01-01", OwnerValidation: "accepted_by_owner",
		EvidenceSpanID: "spn_scope_proof_evidence", SpanStartByte: 0, SpanEndByte: len(acceptedSource.Content),
		SpanQuote: spanQuote, SpanCreatedAt: recordedAt.Format(time.RFC3339Nano),
		SourceID: acceptedSource.SourceID, SourceSHA256: acceptedSource.SHA256,
		RecordedAt: recordedAt.Format(time.RFC3339Nano),
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, acceptedSource, []SyntheticSessionAssertion{assertion}, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSourceWithAssertions: %v", err)
	}

	classifiedSource := makeSyntheticSessionSource("src_scope_proof_target")
	classifiedSource.ProjectID = ""
	classifiedSource.AgreementID = ""
	if _, err := ledger.ImportSyntheticSessionSource(ctx, classifiedSource, "pending", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSource(target): %v", err)
	}

	assertionTime, err := time.Parse(time.RFC3339Nano, assertion.RecordedAt)
	if err != nil {
		t.Fatalf("parse assertion RecordedAt: %v", err)
	}
	assertionMaterial := sourceScopeAssertionDigestMaterial{
		ID: assertion.AssertionID, ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
		Predicate: assertion.Predicate, Value: assertion.Value, Version: assertion.Version,
		ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil,
		SupersedesAssertion: assertion.SupersedesAssertionID, OwnerValidation: assertion.OwnerValidation,
		EvidenceSpanID: assertion.EvidenceSpanID, SourceID: assertion.SourceID,
		SourceSHA256: assertion.SourceSHA256, RecordedAt: assertionTime,
	}
	encodedAssertion, err := json.Marshal(assertionMaterial)
	if err != nil {
		t.Fatalf("marshal current assertion digest material: %v", err)
	}
	assertionDigest := sha256.Sum256(encodedAssertion)
	spanDigest := sha256.Sum256([]byte(spanQuote))
	proof := SourceScopeProof{
		ClassifiedSourceID: classifiedSource.SourceID, ClassifiedSourceSHA256: classifiedSource.SHA256,
		AssertionID: assertion.AssertionID, AssertionVersion: assertion.Version, AssertionSHA256: hex.EncodeToString(assertionDigest[:]),
		ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
		SourceID: acceptedSource.SourceID, SourceSHA256: acceptedSource.SHA256,
		SpanID: assertion.EvidenceSpanID, SpanStartByte: assertion.SpanStartByte, SpanEndByte: assertion.SpanEndByte,
		SpanSHA256: hex.EncodeToString(spanDigest[:]), ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil,
		CheckedAt: time.Now().UTC(),
	}
	classified, err := ledger.ClassifyUnresolvedSourceScopeWithProof(ctx, classifiedSource.SourceID, proof)
	if err != nil {
		t.Fatalf("ClassifyUnresolvedSourceScopeWithProof(target=%s evidence=%s): %v", classifiedSource.SourceID, acceptedSource.SourceID, err)
	}
	if classified.SourceID != classifiedSource.SourceID || classified.SourceSHA256 != classifiedSource.SHA256 ||
		classified.ProjectID != assertion.ProjectID || classified.AgreementID != assertion.AgreementID ||
		classified.ScopeProofReceiptID == "" || classified.ScopeProofStatus != "recorded" || classified.ExtractionState != "pending" {
		t.Fatalf("proof-bound classification = %+v; want distinct target/evidence source IDs, exact scope receipt, and pending extraction", classified)
	}
	active, err := ledger.ListActiveSourceScopeProofs(ctx)
	if err != nil || len(active) != 1 || active[0].ClassifiedSourceID != classifiedSource.SourceID ||
		active[0].ClassifiedSourceSHA256 != classifiedSource.SHA256 || active[0].EvidenceSourceID != acceptedSource.SourceID ||
		active[0].EvidenceSourceSHA256 != acceptedSource.SHA256 || active[0].SpanID != assertion.EvidenceSpanID {
		t.Fatalf("ListActiveSourceScopeProofs = %+v, %v; want one exact target/evidence/span receipt", active, err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.SourceScopeProofReceiptsChecked != 1 || verification.SourceScopeProofInvalidationsChecked != 0 {
		t.Fatalf("VerifyExecutionReceiptChain(before invalidation) = %+v, %v; want one verified proof receipt", verification, err)
	}

	if err := ledger.InvalidateSourceScopeProof(ctx, active[0].ReceiptID, "assertion_retracted", time.Now().UTC()); err != nil {
		t.Fatalf("InvalidateSourceScopeProof: %v", err)
	}
	frontier, err := ledger.ListUnresolvedSourceFrontier(ctx)
	if err != nil || len(frontier.Sources) != 1 {
		t.Fatalf("ListUnresolvedSourceFrontier(after invalidation) = %+v, %v", frontier, err)
	}
	entry := frontier.Sources[0]
	if entry.SourceID != classifiedSource.SourceID || entry.ProjectID != "" || entry.AgreementID != "" ||
		entry.ScopeProofReceiptID != "" || entry.ScopeProofStatus != "invalidated" || entry.ExtractionState != "pending" {
		t.Fatalf("frontier after proof invalidation = %+v; want fail-closed unscoped pending source with retained invalidation status", entry)
	}
	if active, err := ledger.ListActiveSourceScopeProofs(ctx); err != nil || len(active) != 0 {
		t.Fatalf("ListActiveSourceScopeProofs(after invalidation) = %+v, %v; want none", active, err)
	}
	verification, err = ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.SourceScopeProofReceiptsChecked != 1 || verification.SourceScopeProofInvalidationsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after invalidation) = %+v, %v; want append-only proof and invalidation verified", verification, err)
	}
	if err := ledger.InvalidateSourceScopeProof(ctx, activeReceiptID(t, ledger), "assertion_retracted", time.Now().UTC()); err != nil {
		t.Fatalf("idempotent InvalidateSourceScopeProof: %v", err)
	}

	for _, trigger := range []string{"source_scope_proof_receipts_no_update", "source_scope_proof_invalidations_no_update"} {
		if _, err := ledger.db.Exec(`DROP TRIGGER ` + trigger); err != nil {
			t.Fatalf("drop %s for tamper regression: %v", trigger, err)
		}
	}
	var receiptID, proofSHA string
	if err := ledger.db.QueryRowContext(ctx, `SELECT proof_receipt_id, proof_sha256 FROM source_scope_proof_receipts LIMIT 1`).Scan(&receiptID, &proofSHA); err != nil {
		t.Fatalf("read proof receipt for tamper regression: %v", err)
	}
	if _, err := ledger.db.ExecContext(ctx, `UPDATE source_scope_proof_receipts SET proof_sha256=? WHERE proof_receipt_id=?`, strings.Repeat("0", 64), receiptID); err != nil {
		t.Fatalf("tamper proof receipt: %v", err)
	}
	if _, err := ledger.ListUnresolvedSourceFrontier(ctx); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("ListUnresolvedSourceFrontier after proof tamper = %v; want integrity failure", err)
	}
	if _, err := ledger.db.ExecContext(ctx, `UPDATE source_scope_proof_receipts SET proof_sha256=? WHERE proof_receipt_id=?`, proofSHA, receiptID); err != nil {
		t.Fatalf("restore proof receipt after tamper check: %v", err)
	}
	var invalidationID, reason string
	if err := ledger.db.QueryRowContext(ctx, `SELECT invalidation_id, reason FROM source_scope_proof_invalidations LIMIT 1`).Scan(&invalidationID, &reason); err != nil {
		t.Fatalf("read proof invalidation for tamper regression: %v", err)
	}
	if _, err := ledger.db.ExecContext(ctx, `UPDATE source_scope_proof_invalidations SET reason='assertion_held' WHERE invalidation_id=?`, invalidationID); err != nil {
		t.Fatalf("tamper proof invalidation: %v", err)
	}
	if _, err := ledger.ListUnresolvedSourceFrontier(ctx); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("ListUnresolvedSourceFrontier after invalidation tamper = %v; want integrity failure", err)
	}
	if _, err := ledger.db.ExecContext(ctx, `UPDATE source_scope_proof_invalidations SET reason=? WHERE invalidation_id=?`, reason, invalidationID); err != nil {
		t.Fatalf("restore proof invalidation after tamper check: %v", err)
	}
}

func TestLegacySourceScopeClassificationNeverNarrowsWithoutProof(t *testing.T) {
	ctx := context.Background()
	ledger, err := OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	source := makeSyntheticSessionSource("src_scope_proof_legacy")
	source.ProjectID = ""
	source.AgreementID = ""
	if _, err := ledger.ImportSyntheticSessionSource(ctx, source, "failed", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSource: %v", err)
	}
	entry, err := ledger.ClassifyUnresolvedSourceScope(ctx, source.SourceID, "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("legacy ClassifyUnresolvedSourceScope: %v", err)
	}
	if entry.ProjectID != "" || entry.AgreementID != "" || entry.ScopeProofStatus != "missing" || entry.ExtractionState != "failed" {
		t.Fatalf("legacy proofless classification = %+v; want unscoped failed source", entry)
	}
	frontier, err := ledger.ListUnresolvedSourceFrontier(ctx)
	if err != nil || len(frontier.Sources) != 1 || frontier.Sources[0].ProjectID != "" || frontier.Sources[0].AgreementID != "" {
		t.Fatalf("frontier after proofless classification = %+v, %v; want still unscoped", frontier, err)
	}
}

func activeReceiptID(t *testing.T, ledger *Ledger) string {
	t.Helper()
	var receiptID string
	if err := ledger.db.QueryRow(`SELECT proof_receipt_id FROM source_scope_proof_receipts LIMIT 1`).Scan(&receiptID); err != nil {
		t.Fatalf("read retained proof receipt ID: %v", err)
	}
	return receiptID
}
