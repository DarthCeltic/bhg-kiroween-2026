package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestImportSyntheticSessionSourceWithAssertionsIsAtomicAndIdempotent(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	defer ledger.Close()

	source, assertion := syntheticEvidenceSyncFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(context.Background(), source, []SyntheticSessionAssertion{assertion}, "extracted", false); !errors.Is(err, ErrInvalidSyntheticSource) {
		t.Fatalf("unconfirmed source and assertion import error = %v, want ErrInvalidSyntheticSource", err)
	}
	assertSyntheticEvidenceRows(t, ledger.db, 0, 0, 0, 0)

	first, err := ledger.ImportSyntheticSessionSourceWithAssertions(context.Background(), source, []SyntheticSessionAssertion{assertion}, "extracted", true)
	if err != nil {
		t.Fatalf("confirmed synthetic source and assertion import: %v", err)
	}
	if !first.Source.SessionImported || first.AssertionVersionsLinked != 1 || !isSHA256Hex(first.AssertionEvidenceSHA256) {
		t.Fatalf("first import receipt = %#v, want source link and one hash-bound assertion version", first)
	}
	assertSyntheticEvidenceRows(t, ledger.db, 1, 1, 1, 1)

	var historyBefore int
	if err := ledger.db.QueryRow("SELECT count(*) FROM history_events").Scan(&historyBefore); err != nil {
		t.Fatalf("count history before idempotent replay: %v", err)
	}
	second, err := ledger.ImportSyntheticSessionSourceWithAssertions(context.Background(), source, []SyntheticSessionAssertion{assertion}, "extracted", true)
	if err != nil {
		t.Fatalf("idempotent synthetic source and assertion import: %v", err)
	}
	if second.AssertionVersionsLinked != 1 || second.AssertionEvidenceSHA256 != first.AssertionEvidenceSHA256 {
		t.Fatalf("idempotent import receipt = %#v, want same assertion count and digest", second)
	}
	var historyAfter int
	if err := ledger.db.QueryRow("SELECT count(*) FROM history_events").Scan(&historyAfter); err != nil {
		t.Fatalf("count history after idempotent replay: %v", err)
	}
	if historyAfter != historyBefore {
		t.Fatalf("idempotent replay appended %d history events", historyAfter-historyBefore)
	}

	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SyntheticSessionSourcesChecked != 1 || verification.SyntheticSessionAssertionsChecked != 1 {
		t.Fatalf("verify synthetic source/assertion receipt = %#v, err %v", verification, err)
	}
	verifyHistoryChain(t, ledger.db)
}

func TestLoadSyntheticSessionEvidenceRecoversExactAcceptedCitation(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("open synthetic ledger for evidence recovery: %v", err)
	}
	defer ledger.Close()

	source, assertion := syntheticEvidenceSyncFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(context.Background(), source,
		[]SyntheticSessionAssertion{assertion}, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSourceWithAssertions(%q) = %v, want exact synthetic link", source.SourceID, err)
	}

	snapshots, err := ledger.LoadSyntheticSessionEvidence(context.Background())
	if err != nil {
		t.Fatalf("LoadSyntheticSessionEvidence() = %v, want verified source and assertion", err)
	}
	if len(snapshots) != 1 || snapshots[0].Source.SourceID != source.SourceID ||
		snapshots[0].Source.SHA256 != source.SHA256 || string(snapshots[0].Source.Content) != string(source.Content) ||
		snapshots[0].ExtractionState != "extracted" || len(snapshots[0].Assertions) != 1 {
		t.Fatalf("LoadSyntheticSessionEvidence() = %+v, want exact one-source snapshot", snapshots)
	}
	recovered := snapshots[0].Assertions[0]
	if recovered.AssertionID != assertion.AssertionID || recovered.Version != assertion.Version ||
		recovered.SourceID != source.SourceID || recovered.SourceSHA256 != source.SHA256 ||
		recovered.EvidenceSpanID != assertion.EvidenceSpanID || recovered.SpanStartByte != assertion.SpanStartByte ||
		recovered.SpanEndByte != assertion.SpanEndByte || recovered.SpanQuote != assertion.SpanQuote {
		t.Fatalf("recovered assertion = %+v, want exact accepted assertion and citation", recovered)
	}
}

func TestImportSyntheticSessionSourceWithInvalidAssertionRollsBackEverything(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	defer ledger.Close()

	source, assertion := syntheticEvidenceSyncFixture()
	assertion.SpanQuote = "different synthetic quote"
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(context.Background(), source, []SyntheticSessionAssertion{assertion}, "extracted", true); !errors.Is(err, ErrInvalidSyntheticAssertion) {
		t.Fatalf("invalid assertion import error = %v, want ErrInvalidSyntheticAssertion", err)
	}
	assertSyntheticEvidenceRows(t, ledger.db, 0, 0, 0, 0)
}

func TestImportSyntheticSessionAssertionsRejectsUnlinkedSupersessionAndTampering(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	defer ledger.Close()

	source, assertion := syntheticEvidenceSyncFixture()
	if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "extracted", true); err != nil {
		t.Fatalf("import synthetic source prerequisite: %v", err)
	}
	assertion.SupersedesAssertionID = "ast_unlinked_predecessor"
	if _, err := ledger.ImportSyntheticSessionAssertions(context.Background(), source.SourceID, []SyntheticSessionAssertion{assertion}, true); !errors.Is(err, ErrSyntheticAssertionDependencyRequired) {
		t.Fatalf("unlinked supersession import error = %v, want dependency required", err)
	}
	assertSyntheticEvidenceRows(t, ledger.db, 1, 0, 0, 0)

	assertion.SupersedesAssertionID = ""
	if _, err := ledger.ImportSyntheticSessionAssertions(context.Background(), source.SourceID, []SyntheticSessionAssertion{assertion}, true); err != nil {
		t.Fatalf("import synthetic assertion after removing invalid dependency: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE synthetic_session_assertion_links SET assertion_sha256=? WHERE assertion_id=? AND assertion_version=?`, strings.Repeat("0", 64), assertion.AssertionID, assertion.Version); err == nil {
		t.Fatal("tampering with append-only assertion link unexpectedly succeeded")
	}

	orphanTx, err := ledger.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin orphan assertion event transaction: %v", err)
	}
	if _, err := appendLedgerHistory(context.Background(), orphanTx, "assertion.session_synthetic_linked", "ast_orphan", strings.Repeat("b", 64), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("append synthetic orphan event for verifier check: %v", err)
	}
	if err := orphanTx.Commit(); err != nil {
		t.Fatalf("commit synthetic orphan event: %v", err)
	}
	tx, err := ledger.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("begin assertion link verification: %v", err)
	}
	defer tx.Rollback()
	if _, err := verifySyntheticSessionAssertionLinks(context.Background(), tx); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("orphan assertion event verification error = %v, want integrity failure", err)
	}
}

func syntheticEvidenceSyncFixture() (SyntheticSessionSource, SyntheticSessionAssertion) {
	content := []byte("Synthetic approved hourly rate: USD 75.25 per hour.")
	digest := sha256.Sum256(content)
	sourceSHA := hex.EncodeToString(digest[:])
	now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	source := SyntheticSessionSource{
		SourceID: "src_synthetic_sync", Filename: "synthetic-agreement.txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: sourceSHA,
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic", CreatedAt: now,
	}
	assertion := SyntheticSessionAssertion{
		AssertionID: "ast_synthetic_sync", Version: 1, ProjectID: source.ProjectID, AgreementID: source.AgreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_synthetic_sync", SpanStartByte: 0,
		SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: now,
		SourceID: source.SourceID, SourceSHA256: sourceSHA, RecordedAt: now,
	}
	return source, assertion
}

func assertSyntheticEvidenceRows(t *testing.T, db *sql.DB, sources, assertions, spans, links int) {
	t.Helper()
	checks := []struct {
		query string
		want  int
		label string
	}{
		{query: "SELECT count(*) FROM synthetic_session_source_links", want: sources, label: "source links"},
		{query: "SELECT count(*) FROM assertions", want: assertions, label: "assertions"},
		{query: "SELECT count(*) FROM source_spans", want: spans, label: "source spans"},
		{query: "SELECT count(*) FROM synthetic_session_assertion_links", want: links, label: "assertion links"},
	}
	for _, check := range checks {
		var got int
		if err := db.QueryRow(check.query).Scan(&got); err != nil {
			t.Fatalf("count %s: %v", check.label, err)
		}
		if got != check.want {
			t.Errorf("%s count = %d, want %d", check.label, got, check.want)
		}
	}
}
