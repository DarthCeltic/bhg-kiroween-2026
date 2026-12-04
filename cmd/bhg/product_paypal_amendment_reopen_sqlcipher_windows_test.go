//go:build windows && cgo && bhg_sqlcipher && bhg_synthetic_integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This exercises fresh product-service composition, including a fresh API
// evidence Store, rather than reopening only the execution ledger behind an
// API handler that retained its process-memory evidence. All data and owner
// proof are synthetic; the dispatch adapter counts local calls only.
func TestProductServiceAmendmentStalesOnlyDependentPayPalApprovalAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot := filepath.Join(root, "service")
	markerRoot := filepath.Join(root, "markers")
	personalRoot := filepath.Join(root, "personal")
	for _, path := range []string{serviceRoot, markerRoot, personalRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create synthetic product root: %v", err)
		}
	}
	ledgerPath := filepath.Join(serviceRoot, "execution.sqlcipher")
	personalPath := filepath.Join(personalRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x6a}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	openProduct := func(existing bool) (*workbenchRuntime, *sqlcipher.Connector) {
		t.Helper()
		personal, personalConnector := openProductServicePassportSQLCipherStore(t, ctx, personalPath, key, existing)
		ledgerOpener := func(_, gotMarkerRoot string) (*execution.Ledger, error) {
			if gotMarkerRoot != markerRoot {
				t.Fatalf("ledger marker root = %q, want %q", gotMarkerRoot, markerRoot)
			}
			var connector *sqlcipher.Connector
			var err error
			if existing {
				connector, err = sqlcipher.OpenExistingConnector(ledgerPath, key)
			} else {
				connector, err = sqlcipher.NewConnector(ledgerPath, key)
			}
			if err != nil {
				return nil, err
			}
			ledger, err := execution.OpenLedgerWithRuntimeMarkerRootConnector(ledgerPath, markerRoot, connector)
			if err != nil {
				_ = connector.Close()
			}
			return ledger, err
		}
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndDependencies(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			syntheticQualifiedOwnerActionAuthorizer{}, ledgerOpener, "http://localhost:8787", "http://127.0.0.1:5173",
		)
		if err != nil {
			t.Fatalf("open product runtime(existing=%t): %v", existing, err)
		}
		service := productService{
			packageFamily: productServicePassportTestPackageFamily,
			protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
				if gotRoot != personalRoot {
					t.Fatalf("personal root = %q, want %q", gotRoot, personalRoot)
				}
				return personal, nil
			}),
		}
		if err := service.configureProtectedWorkflows(ctx, runtime, personalRoot); err != nil {
			_ = runtime.Close()
			t.Fatalf("compose product service(existing=%t): %v", existing, err)
		}
		if runtime.syntheticPassportStore != personal || runtime.protectedWorkflows != nil {
			t.Fatal("unqualified SQLCipher store exposed a non-synthetic protected workflow")
		}
		t.Cleanup(func() {
			_ = runtime.Close()
			_ = personalConnector.Close()
		})
		return runtime, personalConnector
	}

	first, firstConnector := openProduct(false)
	authenticator, userID, sessionID := enrollProductServicePassportOwner(t, ctx, first)
	call := func(runtime *workbenchRuntime, session, method, path string, payload any) *httptest.ResponseRecorder {
		t.Helper()
		return productServicePassportRequest(t, runtime.api, productServicePassportTestPackageFamily,
			method, path, payload, session, nil)
	}

	baseline := productAmendmentSource(t, first, sessionID, "dependent.txt", "project-dependent", "agreement-dependent",
		"Synthetic agreement: rate USD 75.25 per hour.", "USD 75.25 per hour", "")
	unrelated := productAmendmentSource(t, first, sessionID, "unrelated.txt", "project-unrelated", "agreement-unrelated",
		"Synthetic agreement: rate USD 42.00 per hour.", "USD 42.00 per hour", "")
	dependent := productAmendmentApprovedDraft(t, ctx, first, sessionID, baseline, "75.25")
	comparator := productAmendmentApprovedDraft(t, ctx, first, sessionID, unrelated, "42.00")
	for _, operation := range []productAmendmentOperation{dependent, comparator} {
		ready := productAmendmentReadiness(t, first, sessionID, operation.id)
		if ready.Status != "current" || ready.ApprovalID != operation.approvalID || !ready.Current || ready.ProviderWritesEnabled {
			t.Fatalf("initial exact approval readiness for %s = %+v; want current and provider writes closed", operation.id, ready)
		}
	}

	const successorText = "Synthetic amendment: rate USD 80.00 per hour."
	successor := productAmendmentSource(t, first, sessionID, "amendment.txt", baseline.ProjectID, baseline.AgreementID,
		successorText, "USD 80.00 per hour", baseline.ID)
	if successor.Version != baseline.Version+1 || successor.SupersedesAssertion != baseline.ID {
		t.Fatalf("accepted successor = %+v; want exact supersession of %s", successor, baseline.ID)
	}
	staleBefore := productAmendmentReadiness(t, first, sessionID, dependent.id)
	if staleBefore.Status != "stale" || staleBefore.Current ||
		!strings.Contains(strings.ToLower(strings.Join(staleBefore.Blockers, " ")), "supersed") {
		t.Fatalf("amended dependent readiness = %+v; want reviewable stale denial", staleBefore)
	}
	if current := productAmendmentReadiness(t, first, sessionID, comparator.id); current.Status != "current" || !current.Current {
		t.Fatalf("unrelated readiness after amendment = %+v; want current", current)
	}

	corrected := productAmendmentPreviewRequest(successor, "80.00")
	beforeReopen := call(first, sessionID, http.MethodPost, "/api/v1/execution/drafts/preview", corrected)
	if beforeReopen.Code != http.StatusOK {
		t.Fatalf("corrected successor preview before restart = %d %s; want reviewable preview", beforeReopen.Code, beforeReopen.Body.String())
	}
	var beforePreview struct {
		Preview struct {
			CandidateOperationID string `json:"candidate_operation_id"`
			PayloadSHA256        string `json:"payload_sha256"`
		} `json:"preview"`
		EvidenceSHA256 string `json:"evidence_sha256"`
	}
	if err := json.Unmarshal(beforeReopen.Body.Bytes(), &beforePreview); err != nil ||
		beforePreview.Preview.CandidateOperationID == "" || beforePreview.Preview.PayloadSHA256 == "" || beforePreview.EvidenceSHA256 == "" {
		t.Fatalf("corrected preview before restart = %+v, %v", beforePreview, err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first product runtime: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first personal SQLCipher connector: %v", err)
	}

	reopened, reopenedConnector := openProduct(true)
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close reopened product runtime: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened personal SQLCipher connector: %v", err)
		}
	})
	reopenedSession := startProductServicePassportOwnerSession(t, ctx, reopened, authenticator, userID)
	stale := productAmendmentReadiness(t, reopened, reopenedSession, dependent.id)
	if stale.Status != "stale" || stale.Current || stale.ApprovalID != dependent.approvalID ||
		!stale.OwnerProofVerified || !stale.ReadOnly || stale.ProviderWritesEnabled ||
		!strings.Contains(strings.ToLower(strings.Join(stale.Blockers, " ")), "supersed") {
		t.Fatalf("reopened dependent readiness = %+v; want the same stale exact approval and reason", stale)
	}
	if current := productAmendmentReadiness(t, reopened, reopenedSession, comparator.id); current.Status != "current" ||
		!current.Current || current.ApprovalID != comparator.approvalID || current.ProviderWritesEnabled {
		t.Fatalf("reopened unrelated readiness = %+v; want unchanged current approval", current)
	}
	createCalls, readbackCalls, dispatchErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, reopened.ledger, dependent.id, dependent.approvalID, dependent.nonce, true)
	if !errors.Is(dispatchErr, execution.ErrApprovalRejected) || createCalls != 0 || readbackCalls != 0 {
		t.Fatalf("reopened stale approval dispatch = create %d/readback %d/error %v; want denial before fake adapter", createCalls, readbackCalls, dispatchErr)
	}
	activities, err := reopened.ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("read reopened operation activity: %v", err)
	}
	states := make(map[string]execution.OperationActivity, len(activities))
	for _, activity := range activities {
		states[activity.OperationID] = activity
	}
	if old := states[dependent.id]; old.AuthorizationStatus != "revoked" || old.ExecutionStatus != "blocked" || old.ReceiptID != "" {
		t.Fatalf("reopened amended operation = %+v; want revoked/blocked with no provider receipt", old)
	}
	if other := states[comparator.id]; other.AuthorizationStatus != "approved" || other.ExecutionStatus != "pending" || other.ReceiptID != "" {
		t.Fatalf("reopened unrelated operation = %+v; want approved/pending with no provider receipt", other)
	}

	// A fresh product runtime must recover the exact amendment source and
	// accepted citation from the existing synthetic-only SQLCipher links.
	recoveredSource := call(reopened, reopenedSession, http.MethodGet, "/api/v1/sources/"+successor.SourceID, nil)
	var recoveredDetail evidence.SourceDetail
	if recoveredSource.Code != http.StatusOK || json.Unmarshal(recoveredSource.Body.Bytes(), &recoveredDetail) != nil ||
		recoveredDetail.Source.ID != successor.SourceID || recoveredDetail.Source.SHA256 != successor.SourceSHA256 ||
		recoveredDetail.Text != successorText {
		t.Fatalf("GET recovered amendment source = %d %+v %s; want exact source bytes and digest after reopen",
			recoveredSource.Code, recoveredDetail.Source, recoveredSource.Body.String())
	}
	recoveredWorkbench := call(reopened, reopenedSession, http.MethodGet, "/api/v1/workbench", nil)
	var recoveredOverview struct {
		Evidence evidence.Overview `json:"evidence"`
	}
	if recoveredWorkbench.Code != http.StatusOK || json.Unmarshal(recoveredWorkbench.Body.Bytes(), &recoveredOverview) != nil {
		t.Fatalf("GET recovered workbench evidence = %d %s; want owner-visible source and assertion snapshot",
			recoveredWorkbench.Code, recoveredWorkbench.Body.String())
	}
	var recoveredAssertion *evidence.Assertion
	for index := range recoveredOverview.Evidence.Assertions {
		if recoveredOverview.Evidence.Assertions[index].ID == successor.ID {
			recoveredAssertion = &recoveredOverview.Evidence.Assertions[index]
			break
		}
	}
	var recoveredSpan *evidence.Span
	for index := range recoveredOverview.Evidence.Spans {
		if recoveredOverview.Evidence.Spans[index].ID == successor.EvidenceSpanID {
			recoveredSpan = &recoveredOverview.Evidence.Spans[index]
			break
		}
	}
	if recoveredAssertion == nil || recoveredAssertion.SourceID != successor.SourceID ||
		recoveredAssertion.SourceSHA256 != successor.SourceSHA256 || recoveredAssertion.Value != "USD 80.00 per hour" ||
		recoveredSpan == nil || recoveredSpan.SourceID != successor.SourceID || recoveredSpan.Quote != successorText ||
		recoveredSpan.StartByte < 0 || recoveredSpan.EndByte > len(recoveredDetail.Text) ||
		recoveredDetail.Text[recoveredSpan.StartByte:recoveredSpan.EndByte] != recoveredSpan.Quote {
		t.Fatalf("recovered assertion/citation = %+v / %+v; want the exact accepted passage in the amendment source",
			recoveredAssertion, recoveredSpan)
	}
	afterReopen := call(reopened, reopenedSession, http.MethodPost, "/api/v1/execution/drafts/preview", corrected)
	var correctedPreview struct {
		Preview struct {
			CandidateOperationID string `json:"candidate_operation_id"`
			PayloadSHA256        string `json:"payload_sha256"`
		} `json:"preview"`
		EvidenceSHA256 string `json:"evidence_sha256"`
		Evidence       []struct {
			AssertionID string `json:"assertion_id"`
			SourceID    string `json:"source_id"`
			SourceSHA   string `json:"source_sha256"`
			Quote       string `json:"quote"`
		} `json:"evidence"`
	}
	if afterReopen.Code != http.StatusOK || json.Unmarshal(afterReopen.Body.Bytes(), &correctedPreview) != nil ||
		correctedPreview.Preview.CandidateOperationID == "" || correctedPreview.Preview.CandidateOperationID == dependent.id ||
		correctedPreview.Preview.PayloadSHA256 == "" || correctedPreview.EvidenceSHA256 == "" || len(correctedPreview.Evidence) != 1 ||
		correctedPreview.Evidence[0].AssertionID != successor.ID || correctedPreview.Evidence[0].SourceID != successor.SourceID ||
		correctedPreview.Evidence[0].SourceSHA != successor.SourceSHA256 || correctedPreview.Evidence[0].Quote != successorText {
		t.Fatalf("corrected preview after fresh runtime = %d %+v %s; want recovered amendment citation and new operation",
			afterReopen.Code, correctedPreview, afterReopen.Body.String())
	}
	correctedReservation := execution.PayPalDraftReservationRequest{
		Input: execution.PayPalDraftPreviewInput{
			OperationID: correctedPreview.Preview.CandidateOperationID, InvoiceDate: "2026-11-08", CurrencyCode: "USD",
			InvoicerGivenName: "Casey", InvoicerSurname: "Example", InvoicerBusinessName: "Synthetic Services LLC",
			InvoicerEmail: "casey@example.test", RecipientGivenName: "Riley", RecipientSurname: "Example",
			RecipientEmail: "riley@example.test", Memo: "Synthetic sample only",
			Items: []execution.DraftLineItemPreview{{Name: "Synthetic consulting", Description: "One service hour", Quantity: 1, UnitAmount: "80.00"}},
		},
		Evidence:              []execution.PayPalDraftEvidenceVersion{{AssertionID: successor.ID, Version: successor.Version}},
		ExpectedPayloadSHA256: correctedPreview.Preview.PayloadSHA256, ExpectedEvidenceSHA256: correctedPreview.EvidenceSHA256,
		SyntheticOnlyConfirmed: true,
	}
	if reserved, err := execution.ReserveSyntheticDraftForIntegrationTest(ctx, reopened.ledger, correctedReservation); err != nil ||
		reserved.OperationID != correctedReservation.Input.OperationID || reserved.ProviderContacted {
		t.Fatalf("reserve corrected synthetic draft after reopen = %+v, %v; want exact local draft and no provider contact", reserved, err)
	}
	correctedReadiness := productAmendmentReadiness(t, reopened, reopenedSession, correctedReservation.Input.OperationID)
	if correctedReadiness.Status != "missing" || correctedReadiness.Current || correctedReadiness.ProviderWritesEnabled ||
		len(correctedReadiness.Blockers) == 0 {
		t.Fatalf("corrected draft approval after reopen = %+v; want fresh approval required and provider writes closed", correctedReadiness)
	}
	if verification, err := reopened.ledger.VerifyExecutionReceiptChain(ctx); err != nil || !verification.Verified || verification.ApprovalsChecked != 2 {
		t.Fatalf("reopened execution history = %+v, %v; want two retained exact approvals", verification, err)
	}
}

type productAmendmentOperation struct {
	id         string
	approvalID string
	nonce      string
}

func productAmendmentSource(t *testing.T, runtime *workbenchRuntime, session, filename, project, agreement, text, value, supersedes string) evidence.Assertion {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/sources", strings.NewReader(text))
	request.Header.Set("Content-Type", "text/plain; charset=utf-8")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("X-BHG-Filename", filename)
	request.Header.Set("X-BHG-Counterparty", "Synthetic Client")
	request.Header.Set("X-BHG-Project-ID", url.PathEscape(project))
	request.Header.Set("X-BHG-Agreement-ID", url.PathEscape(agreement))
	request.AddCookie(&http.Cookie{Name: serviceOwnerSessionCookieName, Value: session})
	request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(),
		verifiedtransport.PackagedBrokerPipeClient{PID: 4242, PackageFamily: productServicePassportTestPackageFamily}))
	imported := httptest.NewRecorder()
	runtime.api.ServeHTTP(imported, request)
	var source evidence.Source
	if imported.Code != http.StatusCreated || json.Unmarshal(imported.Body.Bytes(), &source) != nil || source.ID == "" {
		t.Fatalf("source import %q = %d %s", filename, imported.Code, imported.Body.String())
	}
	call := func(path string, payload any, out any, status int) {
		t.Helper()
		response := productServicePassportRequest(t, runtime.api, productServicePassportTestPackageFamily,
			http.MethodPost, path, payload, session, nil)
		if response.Code != status || json.Unmarshal(response.Body.Bytes(), out) != nil {
			t.Fatalf("POST %s = %d %s; want %d", path, response.Code, response.Body.String(), status)
		}
	}
	var span evidence.Span
	call("/api/v1/sources/"+source.ID+"/spans", map[string]any{"start_byte": 0, "end_byte": len(text)}, &span, http.StatusCreated)
	var assertion evidence.Assertion
	call("/api/v1/assertions", evidence.AssertionInput{
		SpanID: span.ID, ProjectID: project, AgreementID: agreement, Predicate: "Hourly rate", Value: value,
		ValidFrom: "2026-01-01", ValidUntil: "2027-01-01", SupersedesAssertionID: supersedes,
	}, &assertion, http.StatusCreated)
	var importedEvidence execution.SyntheticSessionEvidenceImportResult
	call("/api/v1/execution/source-frontier/import", map[string]any{
		"source_id": source.ID, "extraction_state": "extracted", "confirm_synthetic_only": true,
	}, &importedEvidence, http.StatusOK)
	if assertion.SourceID != source.ID || assertion.SourceSHA256 != source.SHA256 ||
		importedEvidence.Source.SourceID != source.ID || importedEvidence.AssertionVersionsLinked != 1 {
		t.Fatalf("source/assertion sync = source %+v assertion %+v imported %+v; want one exact binding", source, assertion, importedEvidence)
	}
	return assertion
}

func productAmendmentPreviewRequest(assertion evidence.Assertion, amount string) map[string]any {
	ref := map[string]any{"assertion_id": assertion.ID, "version": assertion.Version}
	return map[string]any{
		"invoice_date": "2026-11-08", "currency_code": "USD",
		"invoicer_given_name": "Casey", "invoicer_surname": "Example", "invoicer_business_name": "Synthetic Services LLC",
		"invoicer_email": "casey@example.test", "recipient_given_name": "Riley", "recipient_surname": "Example",
		"recipient_email": "riley@example.test", "memo": "Synthetic sample only",
		"items": []any{map[string]any{"name": "Synthetic consulting", "description": "One service hour",
			"quantity": 1, "unit_amount": amount, "evidence": []any{ref}, "support_reviewed": true}},
		"evidence": []any{ref},
	}
}

func productAmendmentApprovedDraft(t *testing.T, ctx context.Context, runtime *workbenchRuntime, session string,
	assertion evidence.Assertion, amount string) productAmendmentOperation {
	t.Helper()
	request := productAmendmentPreviewRequest(assertion, amount)
	response := productServicePassportRequest(t, runtime.api, productServicePassportTestPackageFamily,
		http.MethodPost, "/api/v1/execution/drafts/preview", request, session, nil)
	var preview struct {
		Preview struct {
			CandidateOperationID string `json:"candidate_operation_id"`
			PayloadSHA256        string `json:"payload_sha256"`
		} `json:"preview"`
		EvidenceSHA256 string `json:"evidence_sha256"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &preview) != nil ||
		preview.Preview.CandidateOperationID == "" || preview.Preview.PayloadSHA256 == "" || preview.EvidenceSHA256 == "" {
		t.Fatalf("dependent preview = %d %s", response.Code, response.Body.String())
	}
	input := execution.PayPalDraftPreviewInput{
		OperationID: preview.Preview.CandidateOperationID, InvoiceDate: "2026-11-08", CurrencyCode: "USD",
		InvoicerGivenName: "Casey", InvoicerSurname: "Example", InvoicerBusinessName: "Synthetic Services LLC",
		InvoicerEmail: "casey@example.test", RecipientGivenName: "Riley", RecipientSurname: "Example",
		RecipientEmail: "riley@example.test", Memo: "Synthetic sample only",
		Items: []execution.DraftLineItemPreview{{Name: "Synthetic consulting", Description: "One service hour", Quantity: 1, UnitAmount: amount}},
	}
	reserved, err := execution.ReserveSyntheticDraftForIntegrationTest(ctx, runtime.ledger, execution.PayPalDraftReservationRequest{
		Input: input, Evidence: []execution.PayPalDraftEvidenceVersion{{AssertionID: assertion.ID, Version: assertion.Version}},
		ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedEvidenceSHA256: preview.EvidenceSHA256,
		SyntheticOnlyConfirmed: true,
	})
	if err != nil || reserved.OperationID != input.OperationID || reserved.EvidenceSHA256 != preview.EvidenceSHA256 || reserved.ProviderContacted {
		t.Fatalf("test-only exact reservation = %+v, %v; want local matching evidence and no provider call", reserved, err)
	}
	review, err := runtime.ledger.LoadSyntheticPayPalDraftReview(ctx, reserved.OperationID)
	if err != nil {
		t.Fatalf("load exact synthetic draft review: %v", err)
	}
	action, err := review.OwnerAction()
	if err != nil {
		t.Fatalf("derive exact synthetic owner action: %v", err)
	}
	challenges := authority.NewOwnerChallengeStore()
	challenge, err := challenges.Issue(action, 2*time.Minute)
	if err != nil {
		t.Fatalf("issue synthetic exact-action challenge: %v", err)
	}
	proof, err := challenges.VerifyAndConsume(ctx, challenge.ID, action, []byte("synthetic-owner-proof"), productAmendmentVerifier{})
	if err != nil {
		t.Fatalf("verify synthetic exact-action proof: %v", err)
	}
	approval, nonce, err := execution.ApproveSyntheticDraftForIntegrationTestWithNonce(ctx, runtime.ledger, reserved.OperationID, proof)
	if err != nil || approval.ApprovalID == "" || approval.ProviderContacted || approval.Authorization != "approved" {
		t.Fatalf("test-only exact approval = %+v, %v; want local one-use approval and no provider call", approval, err)
	}
	return productAmendmentOperation{id: reserved.OperationID, approvalID: approval.ApprovalID, nonce: nonce}
}

type productAmendmentVerifier struct{}

func (productAmendmentVerifier) VerifyOwnerAssertion(_ context.Context, _ string, assertion []byte) ([]byte, error) {
	if string(assertion) != "synthetic-owner-proof" {
		return nil, errors.New("synthetic owner assertion mismatch")
	}
	return append([]byte(nil), assertion...), nil
}

func productAmendmentReadiness(t *testing.T, runtime *workbenchRuntime, session, operationID string) execution.ExactActionApprovalReadiness {
	t.Helper()
	response := productServicePassportRequest(t, runtime.api, productServicePassportTestPackageFamily,
		http.MethodGet, "/api/v1/execution/operations/"+operationID+"/approval-readiness", nil, session, nil)
	var readiness execution.ExactActionApprovalReadiness
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &readiness) != nil || readiness.OperationID != operationID {
		t.Fatalf("GET approval readiness %s = %d %s", operationID, response.Code, response.Body.String())
	}
	return readiness
}
