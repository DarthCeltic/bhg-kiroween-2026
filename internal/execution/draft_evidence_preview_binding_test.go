package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSelectedEvidenceChangeWithSameDraftPayloadDeniesReservationBeforeProvider(t *testing.T) {
	ctx := context.Background()
	ledger := seedSyntheticExecutionLedger(t, "", "")
	request, payloadPreview := makeSyntheticDraftReservationRequest(t)
	content := []byte("Synthetic agreement evidence supports the draft.")
	sourceDigest := sha256.Sum256(content)
	sourceSHA := hex.EncodeToString(sourceDigest[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	alternativeSource := makeSyntheticSessionSource("src_alternative_preview_rate")
	alternativeSource.Content = []byte("Synthetic alternative rate: USD 150.00 per hour.")
	alternativeSource.ByteLength = len(alternativeSource.Content)
	alternativeSourceDigest := sha256.Sum256(alternativeSource.Content)
	alternativeSource.SHA256 = hex.EncodeToString(alternativeSourceDigest[:])
	alternative := SyntheticSessionAssertion{
		AssertionID: "ast_alternative_preview_rate", Version: 1,
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Alternate rate", Value: "150 USD per hour", ValidFrom: "2026-01-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_alternative_preview_rate",
		SpanStartByte: 0, SpanEndByte: len(alternativeSource.Content), SpanQuote: string(alternativeSource.Content), SpanCreatedAt: now,
		SourceID: alternativeSource.SourceID, SourceSHA256: alternativeSource.SHA256, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, alternativeSource, []SyntheticSessionAssertion{alternative}, "extracted", true); err != nil {
		t.Fatalf("import second current synthetic assertion: %v", err)
	}
	selectedBinding := PayPalDraftEvidenceBinding{
		AssertionID: "ast_synthetic", Version: 1, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01",
		SourceID: "src_synthetic", SourceSHA: sourceSHA,
	}
	expectedStoredBinding := selectedBinding
	expectedStoredBinding.Predicate = syntheticPredicateKey(selectedBinding.Predicate)
	var storedBinding PayPalDraftEvidenceBinding
	if err := ledger.db.QueryRow(`SELECT assertion_id, version, project_id, agreement_id, predicate_key, value_text,
		valid_from, valid_until, source_id, source_sha256 FROM assertions WHERE assertion_id=? AND version=1`,
		selectedBinding.AssertionID).Scan(&storedBinding.AssertionID, &storedBinding.Version, &storedBinding.ProjectID,
		&storedBinding.AgreementID, &storedBinding.Predicate, &storedBinding.Value, &storedBinding.ValidFrom,
		&storedBinding.ValidUntil, &storedBinding.SourceID, &storedBinding.SourceSHA); err != nil || storedBinding != expectedStoredBinding {
		t.Fatalf("preview binding does not match imported assertion: selected %+v, stored %+v, error %v", selectedBinding, storedBinding, err)
	}
	selectedDigest, err := HashPayPalDraftEvidenceBindings([]PayPalDraftEvidenceBinding{selectedBinding})
	if err != nil {
		t.Fatalf("hash selected preview evidence: %v", err)
	}
	alternativeDigest, err := HashPayPalDraftEvidenceBindings([]PayPalDraftEvidenceBinding{{
		AssertionID: alternative.AssertionID, Version: alternative.Version,
		ProjectID: alternative.ProjectID, AgreementID: alternative.AgreementID,
		Predicate: alternative.Predicate, Value: alternative.Value, ValidFrom: alternative.ValidFrom,
		SourceID: alternative.SourceID, SourceSHA: alternative.SourceSHA256,
	}})
	if err != nil || alternativeDigest == selectedDigest {
		t.Fatalf("alternative evidence digest = %q, %v; want distinct valid binding", alternativeDigest, err)
	}
	const clientID = "synthetic-evidence-preview-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-evidence-preview-account", credentialFingerprint)
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)
	identity, err := ledger.latestPayPalSandboxAccountIdentity(ctx, credentialFingerprint)
	if err != nil {
		t.Fatalf("load synthetic account identity: %v", err)
	}
	if _, err := ledger.grantPayPalDraftCapability(ctx, credentialFingerprint, identity, true); err != nil {
		t.Fatalf("grant local synthetic draft capability: %v", err)
	}
	providerCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls++
		http.Error(w, "unexpected fake provider entry", http.StatusInternalServerError)
	}))
	defer server.Close()
	linker := NewPayPalSandboxIdentityLinker(ledger)
	linker.newClient = func() (*paypalClient, string, error) {
		return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL,
			httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}, "", nil
	}
	accountPreview, err := linker.PreviewSyntheticPayPalDraft(ctx, request.Input)
	if err != nil || accountPreview.PayloadSHA256 != payloadPreview.PayloadSHA256 || accountPreview.AccountReference == "" {
		t.Fatalf("current selected-account preview = %+v, %v; want same invoice payload", accountPreview, err)
	}
	request.ExpectedAccountReference = accountPreview.AccountReference
	request.ExpectedEvidenceSHA256 = selectedDigest
	request.Evidence = []PayPalDraftEvidenceVersion{{AssertionID: alternative.AssertionID, Version: alternative.Version}}
	var historyBefore int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events`).Scan(&historyBefore); err != nil {
		t.Fatalf("count history before evidence-switch refusal: %v", err)
	}
	if _, err := linker.ReserveSyntheticPayPalDraft(ctx, request); !errors.Is(err, ErrPayPalDraftReviewEvidenceChanged) {
		t.Fatalf("reserve same payload against different current assertion = %v; want exact-preview evidence denial", err)
	}
	var operations, historyAfter int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM operations WHERE operation_id=?`, request.Input.OperationID).Scan(&operations); err != nil {
		t.Fatalf("count denied draft operations: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events`).Scan(&historyAfter); err != nil {
		t.Fatalf("count history after evidence-switch refusal: %v", err)
	}
	if operations != 0 || historyAfter != historyBefore || providerCalls != 0 {
		t.Fatalf("switched evidence effects = operations %d, history %d/%d, fake calls %d; want none", operations, historyAfter, historyBefore, providerCalls)
	}
	request.Evidence = []PayPalDraftEvidenceVersion{{AssertionID: "ast_synthetic", Version: 1}}
	receipt, err := linker.ReserveSyntheticPayPalDraft(ctx, request)
	if err != nil || receipt.EvidenceSHA256 != selectedDigest || receipt.PayloadSHA256 != payloadPreview.PayloadSHA256 ||
		receipt.AccountReference != accountPreview.AccountReference || receipt.ApprovalCreated || receipt.ProviderContacted || providerCalls != 0 {
		t.Fatalf("matching evidence reservation = %+v, %v, fake calls %d; want exact local-only control", receipt, err, providerCalls)
	}
}
