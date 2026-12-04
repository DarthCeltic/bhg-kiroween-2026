package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestExecutionActivityAPIIsBoundedReadOnlyAndRedacted(t *testing.T) {
	reader := &fakeExecutionActivityReader{operations: []execution.OperationActivity{{
		OperationID: "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", OperationType: "invoice.draft.create", Environment: "sandbox",
		CurrencyCode: "USD", CurrencyExponent: 2, TotalMinor: "15000", AuthorizationStatus: "consumed",
		ExecutionStatus: "unknown", PayloadSHA256: strings.Repeat("a", 64), CreatedAt: "2026-11-01T10:00:00Z",
		UpdatedAt: "2026-11-01T10:02:00Z", AttemptStatus: "unknown", ObservationKind: "search_result",
	}}}
	handler := newExecutionActivityTestHandler(t, reader)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8788/api/v1/execution/operations", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET execution activity status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if reader.calls != 1 || reader.limit != execution.OperationActivityLimit {
		t.Fatalf("activity reader calls/limit = %d/%d, want 1/%d", reader.calls, reader.limit, execution.OperationActivityLimit)
	}
	var actual executionActivityResponse
	if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
		t.Fatalf("decode execution activity: %v", err)
	}
	if !actual.ReadOnly || actual.Limit != execution.OperationActivityLimit || len(actual.Operations) != 1 || actual.Operations[0].ExecutionStatus != "unknown" {
		t.Errorf("execution activity response = %#v, want read-only UNKNOWN operation summary", actual)
	}
	for _, forbidden := range []string{"canonical_payload", "provider_invoice_id", "recipient_email", "approval_nonce", "access_token", "paypal-sandbox:synthetic-merchant"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Errorf("execution activity API leaked %q: %s", forbidden, response.Body.String())
		}
	}
}

func TestExecutionActivityAPIExplainsUnavailableAndQuarantinedLedger(t *testing.T) {
	cases := []struct {
		name       string
		reader     *fakeExecutionActivityReader
		statusCode int
		message    string
	}{
		{name: "unavailable", reader: &fakeExecutionActivityReader{err: execution.ErrLedgerUnavailable}, statusCode: http.StatusServiceUnavailable, message: "local execution ledger is unavailable"},
		{name: "quarantined", reader: &fakeExecutionActivityReader{err: execution.ErrLedgerQuarantined}, statusCode: http.StatusConflict, message: "ledger is quarantined"},
		{name: "read failure", reader: &fakeExecutionActivityReader{err: errors.New("private database detail")}, statusCode: http.StatusServiceUnavailable, message: "could not be read"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			handler := newExecutionActivityTestHandler(t, testCase.reader)
			request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8788/api/v1/execution/operations", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != testCase.statusCode || !strings.Contains(response.Body.String(), testCase.message) {
				t.Fatalf("GET execution activity response = %d/%s, want %d and %q", response.Code, response.Body.String(), testCase.statusCode, testCase.message)
			}
			if strings.Contains(response.Body.String(), "private database detail") {
				t.Fatal("execution activity API exposed the underlying database error")
			}
		})
	}
}

func TestExecutionActivityAPIRequiresConfiguredReader(t *testing.T) {
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, nil,
		"127.0.0.1:8788", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct handler without execution ledger: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8788/api/v1/execution/operations", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "not configured") {
		t.Fatalf("GET execution activity without reader = %d/%s, want 503 with safe explanation", response.Code, response.Body.String())
	}
}

func TestExecutionReceiptVerificationAPIIsReadOnlyAndBoundsErrors(t *testing.T) {
	reader := &fakeExecutionReceiptVerifier{result: execution.ExecutionReceiptVerification{
		Verified: true, ReceiptsChecked: 2, HistoryEventsChecked: 9, SourceScopeClassificationsChecked: 3, ApprovalsChecked: 4, TerminalAttemptsWithoutReceipts: 1,
	}}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, reader,
		"127.0.0.1:8788", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct execution receipt verification handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8788/api/v1/execution/receipts/verify", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET receipt verification status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var actual executionReceiptVerificationResponse
	if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
		t.Fatalf("decode receipt verification: %v", err)
	}
	if !actual.ReadOnly || !actual.Verified || actual.ReceiptsChecked != 2 || actual.HistoryEventsChecked != 9 || actual.SourceScopeClassificationsChecked != 3 || actual.ApprovalsChecked != 4 || actual.TerminalAttemptsWithoutReceipts != 1 || reader.calls != 1 {
		t.Fatalf("receipt verification response/calls = %#v/%d, want verified read-only counts and one call", actual, reader.calls)
	}

	reader.err = execution.ErrExecutionReceiptIntegrity
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "integrity check failed") || strings.Contains(response.Body.String(), "database") {
		t.Fatalf("GET corrupted receipt verification = %d/%s, want bounded 409", response.Code, response.Body.String())
	}
}

func newExecutionActivityTestHandler(t *testing.T, reader ExecutionActivityReader) http.Handler {
	t.Helper()
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, reader,
		"127.0.0.1:8788", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct execution activity handler: %v", err)
	}
	return qualifyAPIHandlerForTest(handler)
}

type fakeExecutionActivityReader struct {
	operations []execution.OperationActivity
	err        error
	calls      int
	limit      int
}

func (f *fakeExecutionActivityReader) ListOperationActivity(_ context.Context, limit int) ([]execution.OperationActivity, error) {
	f.calls++
	f.limit = limit
	return f.operations, f.err
}

var _ ExecutionActivityReader = (*fakeExecutionActivityReader)(nil)

type fakeExecutionReceiptVerifier struct {
	result execution.ExecutionReceiptVerification
	err    error
	calls  int
}

func (f *fakeExecutionReceiptVerifier) ListOperationActivity(context.Context, int) ([]execution.OperationActivity, error) {
	return nil, nil
}

func (f *fakeExecutionReceiptVerifier) VerifyExecutionReceiptChain(context.Context) (execution.ExecutionReceiptVerification, error) {
	f.calls++
	return f.result, f.err
}

var _ ExecutionActivityReader = (*fakeExecutionReceiptVerifier)(nil)
var _ ExecutionReceiptVerifier = (*fakeExecutionReceiptVerifier)(nil)
