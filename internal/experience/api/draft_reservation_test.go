package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type draftReviewActivityStub struct {
	*fakeExecutionActivityReader
	review execution.PayPalDraftReview
	err    error
	ids    []string
}

type verifiedResultReviewActivityStub struct {
	*fakeExecutionActivityReader
	review execution.PayPalVerifiedResultReview
	err    error
	ids    []string
}

func (stub *verifiedResultReviewActivityStub) LoadSyntheticPayPalVerifiedResultReview(_ context.Context, operationID string) (execution.PayPalVerifiedResultReview, error) {
	stub.ids = append(stub.ids, operationID)
	return stub.review, stub.err
}

func TestReviewSyntheticVerifiedResultRequiresConfirmationAndReturnsReadOnlyDetails(t *testing.T) {
	operationID := "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	activity := &verifiedResultReviewActivityStub{
		fakeExecutionActivityReader: &fakeExecutionActivityReader{},
		review: execution.PayPalVerifiedResultReview{
			OperationID: operationID, OperationType: "invoice.draft.create", Environment: "sandbox",
			PayloadSHA256: strings.Repeat("a", 64), Payload: json.RawMessage(`{"detail":{"invoice_number":"INV-SYNTHETIC"}}`),
			EvidenceSHA256: strings.Repeat("b", 64), AuthorizationStatus: "consumed", ExecutionStatus: "verified",
			SyntheticOnlyConfirmed: true, ReceiptID: "rcp_synthetic", ReceiptSHA256: strings.Repeat("c", 64),
			ReceiptCreatedAt: "2026-11-03T00:00:00Z", ReceiptChainVerified: true,
			ProviderWritesEnabled: false, HistoricalSnapshot: true, ReadOnly: true,
		},
	}
	handler := newHandlerWithIdentity(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, activity, nil, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	path := "/api/v1/execution/operations/" + operationID + "/result-review"

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_sensitive_review":false}`))
	if response.Code != http.StatusBadRequest || len(activity.ids) != 0 {
		t.Fatalf("unconfirmed result review = %d calls=%v %s, want 400 without reading payload", response.Code, activity.ids, response.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_sensitive_review":true}`))
	if response.Code != http.StatusOK || len(activity.ids) != 1 || activity.ids[0] != operationID {
		t.Fatalf("confirmed result review = %d calls=%v %s, want exact saved result", response.Code, activity.ids, response.Body.String())
	}
	var review execution.PayPalVerifiedResultReview
	if err := json.Unmarshal(response.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode confirmed saved result: %v", err)
	}
	if !review.ReadOnly || review.ProviderWritesEnabled || !review.ReceiptChainVerified || !review.HistoricalSnapshot ||
		!review.SyntheticOnlyConfirmed || review.ExecutionStatus != "verified" || review.ReceiptID != "rcp_synthetic" ||
		string(review.Payload) != string(activity.review.Payload) {
		t.Fatalf("confirmed saved result exposed incorrect status or capabilities: %#v", review)
	}

	activity.err = execution.ErrExecutionReceiptIntegrity
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_sensitive_review":true}`))
	if response.Code != http.StatusConflict || strings.Contains(response.Body.String(), "INV-SYNTHETIC") {
		t.Fatalf("corrupt result review = %d %s, want bounded 409 without saved details", response.Code, response.Body.String())
	}
}

func (stub *draftReviewActivityStub) LoadSyntheticPayPalDraftReview(_ context.Context, operationID string) (execution.PayPalDraftReview, error) {
	stub.ids = append(stub.ids, operationID)
	return stub.review, stub.err
}

func TestReviewSyntheticPayPalDraftRequiresConfirmationAndReturnsReadOnlyDetails(t *testing.T) {
	activity := &draftReviewActivityStub{
		fakeExecutionActivityReader: &fakeExecutionActivityReader{},
		review: execution.PayPalDraftReview{
			OperationID: "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", PayloadSHA256: "synthetic-payload-digest",
			Payload: json.RawMessage(`{"invoice_number":"INV-SYNTHETIC"}`), ApprovalStatus: "not_created",
			CanApprove: false, ProviderWritesEnabled: false, ReadOnly: true,
		},
	}
	handler := newHandlerWithIdentity(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, activity, nil, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	path := "/api/v1/execution/operations/" + activity.review.OperationID + "/draft-review"

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_sensitive_review":false}`))
	if response.Code != http.StatusBadRequest || len(activity.ids) != 0 {
		t.Fatalf("unconfirmed review = %d calls=%v %s, want 400 without reading payload", response.Code, activity.ids, response.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_sensitive_review":true}`))
	if response.Code != http.StatusOK || len(activity.ids) != 1 || activity.ids[0] != activity.review.OperationID {
		t.Fatalf("confirmed review = %d calls=%v %s, want exact local review", response.Code, activity.ids, response.Body.String())
	}
	var review execution.PayPalDraftReview
	if err := json.Unmarshal(response.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode confirmed local review: %v", err)
	}
	if !review.ReadOnly || review.ProviderWritesEnabled || review.CanApprove || review.ApprovalStatus != "not_created" || string(review.Payload) != string(activity.review.Payload) {
		t.Fatalf("confirmed review exposed incorrect capabilities or payload: %#v", review)
	}

	activity.err = errors.New("synthetic test integrity failure")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_sensitive_review":true}`))
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "INV-SYNTHETIC") {
		t.Fatalf("failed review = %d %s, want hidden payload and 503", response.Code, response.Body.String())
	}
}

func TestReviewSyntheticPayPalDraftExplainsStaleApprovalRevocation(t *testing.T) {
	operationID := "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	activity := &draftReviewActivityStub{
		fakeExecutionActivityReader: &fakeExecutionActivityReader{},
		review: execution.PayPalDraftReview{
			OperationID: operationID, Payload: json.RawMessage(`{"invoice_number":"INV-STALE-SYNTHETIC"}`),
		},
		err: fmt.Errorf("%w: %w", execution.ErrDraftNotReady, execution.ErrDraftEvidenceStale),
	}
	handler := newHandlerWithIdentity(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, activity, nil, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	path := "/api/v1/execution/operations/" + operationID + "/draft-review"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_sensitive_review":true}`))
	if response.Code != http.StatusConflict || len(activity.ids) != 1 || activity.ids[0] != operationID {
		t.Fatalf("POST draft review after stale approval = %d calls=%v %s, want exact-operation 409", response.Code, activity.ids, response.Body.String())
	}
	var payload map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode stale-approval review response: %v", err)
	}
	if payload["error_code"] != "draft_approval_revoked_stale_evidence" ||
		!strings.Contains(payload["error"], "prior exact draft approval was revoked") ||
		!strings.Contains(payload["error"], "source evidence changed") ||
		!strings.Contains(payload["error"], "Approval and provider dispatch are unavailable in this build") ||
		!strings.Contains(payload["error"], "No PayPal request was made") ||
		strings.Contains(response.Body.String(), "INV-STALE-SYNTHETIC") {
		t.Fatalf("stale-approval review response = %#v, want typed safe recovery message without payload details", payload)
	}
}

type draftReservationIdentityStub struct {
	requests         []execution.PayPalDraftReservationRequest
	accountReference string
}

const syntheticDraftAccountReference = "acct-0000000000000000"

func (stub *draftReservationIdentityStub) currentAccountReference() string {
	if stub.accountReference == "" {
		return syntheticDraftAccountReference
	}
	return stub.accountReference
}

func (stub *draftReservationIdentityStub) Snapshot(context.Context) (execution.PayPalSandboxAccountIdentitySnapshot, error) {
	return execution.PayPalSandboxAccountIdentitySnapshot{}, nil
}

func (stub *draftReservationIdentityStub) Begin(context.Context) (execution.PayPalSandboxIdentityLinkStart, error) {
	return execution.PayPalSandboxIdentityLinkStart{}, nil
}

func (stub *draftReservationIdentityStub) Complete(context.Context, string, string) (execution.PayPalSandboxAccountIdentityStatus, error) {
	return execution.PayPalSandboxAccountIdentityStatus{}, nil
}

func (stub *draftReservationIdentityStub) Cancel(string) {}

func (stub *draftReservationIdentityStub) PreviewSyntheticPayPalDraft(_ context.Context, input execution.PayPalDraftPreviewInput) (execution.PayPalDraftPreview, error) {
	preview, err := execution.BuildPayPalDraftPreview(input)
	if err != nil {
		return execution.PayPalDraftPreview{}, err
	}
	preview.AccountReference = stub.currentAccountReference()
	return preview, nil
}

func (stub *draftReservationIdentityStub) ReserveSyntheticPayPalDraft(_ context.Context, request execution.PayPalDraftReservationRequest) (execution.PayPalDraftReservationReceipt, error) {
	stub.requests = append(stub.requests, request)
	if !isSHA256Text(request.ExpectedEvidenceSHA256) {
		return execution.PayPalDraftReservationReceipt{}, execution.ErrPayPalDraftReviewEvidenceChanged
	}
	if request.ExpectedAccountReference != stub.currentAccountReference() {
		return execution.PayPalDraftReservationReceipt{}, execution.ErrPayPalDraftReviewAccountSelection
	}
	preview, err := execution.BuildPayPalDraftPreview(request.Input)
	if err != nil {
		return execution.PayPalDraftReservationReceipt{}, err
	}
	return execution.PayPalDraftReservationReceipt{
		OperationID: request.Input.OperationID, InvoiceNumber: preview.CandidateInvoiceNo, AccountReference: stub.currentAccountReference(),
		PayloadSHA256: preview.PayloadSHA256, EvidenceSHA256: "synthetic-evidence-digest",
		PolicyID: "p0_paypal_invoice_draft", PolicyVersion: 1, AuthorizationStatus: "pending", ExecutionStatus: "draft",
		SyntheticOnlyConfirmed: request.SyntheticOnlyConfirmed, ReservedAt: preview.GeneratedAt,
		ApprovalCreated: false, ProviderContacted: false,
	}, nil
}

type frontierChangingDraftReservationStub struct {
	*draftReservationIdentityStub
	activity *sourceFrontierAPIFake
}

func (stub *frontierChangingDraftReservationStub) ReserveSyntheticPayPalDraft(_ context.Context, request execution.PayPalDraftReservationRequest) (execution.PayPalDraftReservationReceipt, error) {
	stub.requests = append(stub.requests, request)
	stub.activity.snapshot = execution.SourceFrontierSnapshot{
		Sources: []execution.SourceFrontierEntry{{
			SourceID: "src_new_unclassified", Filename: "new-unclassified-source.txt", ExtractionState: "pending",
		}},
		Limit: 100, ReadOnly: true,
	}
	return execution.PayPalDraftReservationReceipt{}, execution.ErrDraftNotReady
}

func TestReserveInvoiceDraftReportsSourceThatBlocksAfterPreview(t *testing.T) {
	store := evidence.NewStore()
	assertion := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	activity := &sourceFrontierAPIFake{snapshot: execution.SourceFrontierSnapshot{Sources: []execution.SourceFrontierEntry{}, Limit: 100, ReadOnly: true}}
	identity := &frontierChangingDraftReservationStub{
		draftReservationIdentityStub: &draftReservationIdentityStub{},
		activity:                     activity,
	}
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, identity, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	request := validPreviewRequest(assertion)
	previewBody, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal synthetic preview request: %v", err)
	}
	previewResponse := httptest.NewRecorder()
	handler.ServeHTTP(previewResponse, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(previewBody)))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview status = %d %s, want 200", previewResponse.Code, previewResponse.Body.String())
	}
	var preview draftPreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode synthetic draft preview: %v", err)
	}
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 {
		t.Fatalf("initial draft frontier = %s/%#v, want checked with no blockers", preview.SourceFrontierStatus, preview.BlockingSources)
	}

	request.OperationID = preview.Preview.CandidateOperationID
	reservationBody, err := json.Marshal(invoiceDraftReservationRequest{
		Draft: request, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256,
		ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("marshal synthetic reservation: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/reserve", string(reservationBody)))
	if response.Code != http.StatusConflict {
		t.Fatalf("reserve after frontier change status = %d %s, want 409", response.Code, response.Body.String())
	}
	var conflict draftReservationFrontierConflict
	if err := json.Unmarshal(response.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode source frontier conflict: %v", err)
	}
	if conflict.ErrorCode != "source_frontier_blocked" || conflict.SourceFrontierStatus != "checked" ||
		len(conflict.BlockingSources) != 1 || conflict.BlockingSources[0].SourceID != "src_new_unclassified" ||
		conflict.BlockingSources[0].ScopeEffect != "An unresolved source without a project blocks every invoice draft." ||
		conflict.BlockingSources[0].NextAction == "" || conflict.FrontierMessage == "" || conflict.NextAction == "" {
		t.Fatalf("source frontier conflict = %#v, want the exact fail-closed source and next action", conflict)
	}
	if len(identity.requests) != 1 || len(activity.snapshot.Sources) != 1 || strings.Contains(response.Body.String(), `"operation_id"`) {
		t.Fatalf("reservation race state/response = calls %d, frontier %#v, body %s; want one failed attempt and no reservation receipt", len(identity.requests), activity.snapshot, response.Body.String())
	}
}

func TestReserveInvoiceDraftRequiresSyntheticConfirmationAndBindsReviewedPreview(t *testing.T) {
	store := evidence.NewStore()
	assertion := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic API test): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	identity := &draftReservationIdentityStub{}
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		ledger, identity, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	request := validPreviewRequest(assertion)
	previewBody, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal synthetic preview request: %v", err)
	}
	previewResponse := httptest.NewRecorder()
	handler.ServeHTTP(previewResponse, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(previewBody)))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview status = %d %s, want 200", previewResponse.Code, previewResponse.Body.String())
	}
	var preview draftPreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode synthetic draft preview: %v", err)
	}

	request.OperationID = preview.Preview.CandidateOperationID
	reservation := invoiceDraftReservationRequest{
		Draft: request, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256,
		ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reservationBody, err := json.Marshal(reservation)
	if err != nil {
		t.Fatalf("marshal synthetic reservation: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/reserve", string(reservationBody)))
	if response.Code != http.StatusCreated {
		t.Fatalf("reserve status = %d %s, want 201", response.Code, response.Body.String())
	}
	var receipt execution.PayPalDraftReservationReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode local draft reservation receipt: %v", err)
	}
	if len(identity.requests) != 1 || identity.requests[0].Input.OperationID != preview.Preview.CandidateOperationID ||
		identity.requests[0].ExpectedPayloadSHA256 != preview.Preview.PayloadSHA256 || !identity.requests[0].SyntheticOnlyConfirmed ||
		len(identity.requests[0].Evidence) != 1 || identity.requests[0].Evidence[0].AssertionID != assertion.ID {
		t.Fatalf("reservation manager received %#v, want exact preview and selected evidence", identity.requests)
	}
	if receipt.OperationID != preview.Preview.CandidateOperationID || receipt.PayloadSHA256 != preview.Preview.PayloadSHA256 || receipt.ApprovalCreated || receipt.ProviderContacted {
		t.Fatalf("local reservation receipt = %#v, want exact payload, no approval, and no provider contact", receipt)
	}
	if receipt.AccountReference != preview.Preview.AccountReference || identity.requests[0].ExpectedAccountReference != preview.Preview.AccountReference {
		t.Fatalf("reservation account reference = receipt %q/request %q; want preview-bound %q", receipt.AccountReference, identity.requests[0].ExpectedAccountReference, preview.Preview.AccountReference)
	}
	if !isSHA256Text(preview.EvidenceSHA256) || identity.requests[0].ExpectedEvidenceSHA256 != preview.EvidenceSHA256 {
		t.Fatalf("reservation evidence digest = preview %q/request %q, want exact preview binding", preview.EvidenceSHA256, identity.requests[0].ExpectedEvidenceSHA256)
	}

	reservation.Draft.Memo = "changed after preview"
	changedBody, err := json.Marshal(reservation)
	if err != nil {
		t.Fatalf("marshal changed draft: %v", err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/reserve", string(changedBody)))
	if response.Code != http.StatusConflict || len(identity.requests) != 1 {
		t.Fatalf("changed draft reserve = %d calls=%d %s, want 409 before manager", response.Code, len(identity.requests), response.Body.String())
	}

	reservation.SyntheticOnlyConfirmed = false
	unconfirmedBody, err := json.Marshal(reservation)
	if err != nil {
		t.Fatalf("marshal unconfirmed reservation: %v", err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/reserve", string(unconfirmedBody)))
	if response.Code != http.StatusBadRequest || len(identity.requests) != 1 {
		t.Fatalf("unconfirmed reserve = %d calls=%d %s, want 400 before manager", response.Code, len(identity.requests), response.Body.String())
	}
}

func TestReserveInvoiceDraftRejectsMissingOrChangedSandboxAccountBinding(t *testing.T) {
	store := evidence.NewStore()
	assertion := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	activity := &sourceFrontierAPIFake{snapshot: execution.SourceFrontierSnapshot{Sources: []execution.SourceFrontierEntry{}, Limit: 100, ReadOnly: true}}
	identity := &draftReservationIdentityStub{}
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, identity, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	draft := validPreviewRequest(assertion)
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.Preview.AccountReference != syntheticDraftAccountReference {
		t.Fatalf("preview account reference = %q, want exact synthetic selected account", preview.Preview.AccountReference)
	}
	draft.OperationID = preview.Preview.CandidateOperationID

	missing := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256,
		ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	missingBody, err := json.Marshal(missing)
	if err != nil {
		t.Fatalf("marshal missing-account reservation: %v", err)
	}
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", string(missingBody))
	if response.Code != http.StatusConflict || len(identity.requests) != 0 {
		t.Fatalf("reservation without selected account = %d calls=%d %s, want 409 before manager", response.Code, len(identity.requests), response.Body.String())
	}

	identity.accountReference = "acct-1111111111111111"
	changed := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256,
		ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	changedBody, err := json.Marshal(changed)
	if err != nil {
		t.Fatalf("marshal changed-account reservation: %v", err)
	}
	response = apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", string(changedBody))
	if response.Code != http.StatusConflict || len(identity.requests) != 0 {
		t.Fatalf("reservation after account changed = %d calls=%d %s, want 409 before manager", response.Code, len(identity.requests), response.Body.String())
	}
}

func TestReserveInvoiceDraftRejectsChangedEvidenceSetWithSamePayload(t *testing.T) {
	store := evidence.NewStore()
	first := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	second := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	activity := &sourceFrontierAPIFake{snapshot: execution.SourceFrontierSnapshot{Sources: []execution.SourceFrontierEntry{}, Limit: 100, ReadOnly: true}}
	identity := &draftReservationIdentityStub{}
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, identity, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	draft := validPreviewRequest(first)
	preview := previewWorkflowDraft(t, handler, draft)
	draft.OperationID = preview.Preview.CandidateOperationID
	changedDraft := draft
	changedDraft.Evidence = []draftPreviewEvidenceRef{{AssertionID: second.ID, Version: second.Version}}
	changedDraft.Items = append([]draftPreviewItemRequest(nil), draft.Items...)
	changedDraft.Items[0].Evidence = []draftPreviewEvidenceRef{{AssertionID: second.ID, Version: second.Version}}
	if preview.Preview.PayloadSHA256 == "" || preview.EvidenceSHA256 == "" {
		t.Fatalf("initial preview digests = payload %q/evidence %q, want both bound", preview.Preview.PayloadSHA256, preview.EvidenceSHA256)
	}
	reservation := invoiceDraftReservationRequest{
		Draft: changedDraft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256,
		ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256,
		SyntheticOnlyConfirmed: true,
	}
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	if response.Code != http.StatusConflict || len(identity.requests) != 0 || !strings.Contains(response.Body.String(), "source or assertion evidence changed since preview") {
		t.Fatalf("reserve with changed assertion set = %d manager calls=%d %s; want evidence-bound 409 before reservation", response.Code, len(identity.requests), response.Body.String())
	}
}
