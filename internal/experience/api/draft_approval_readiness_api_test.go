package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestExactActionApprovalReadinessAPIIsOperationBoundAndReadOnly(t *testing.T) {
	const operationID = "op_0123456789abcdef0123456789abcdef"
	reader := &exactApprovalReadinessReaderStub{readiness: execution.ExactActionApprovalReadiness{
		OperationID: operationID, AccountReference: "acct-0123456789abcdef", Status: "current", Current: true, OwnerProofVerified: true,
		ApprovalID: "apr_0123456789abcdef0123456789abcdef", CheckedAt: time.Date(2026, time.November, 3, 12, 0, 0, 0, time.UTC),
		Blockers: []string{}, ReadOnly: true, ProviderWritesEnabled: false,
	}}
	handler := newExactApprovalReadinessTestHandler(t, reader)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/operations/"+operationID+"/approval-readiness", strings.NewReader(`{"status":"current"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || reader.calls != 1 || reader.operationID != operationID {
		t.Fatalf("GET operation approval readiness = %d, calls=%d operation=%q body=%s; want one read bound to path ID", response.Code, reader.calls, reader.operationID, response.Body.String())
	}
	var readiness execution.ExactActionApprovalReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode operation approval readiness: %v", err)
	}
	if readiness.OperationID != operationID || readiness.AccountReference != "acct-0123456789abcdef" || readiness.Status != "current" || !readiness.Current || !readiness.OwnerProofVerified ||
		!readiness.ReadOnly || readiness.ProviderWritesEnabled {
		t.Errorf("GET operation approval readiness = %#v, want exact path binding, verified current status, read-only and writes closed", readiness)
	}
}

func TestExactActionApprovalReadinessAPIRejectsMismatchedReaderAndMapsLedgerFailures(t *testing.T) {
	const operationID = "op_0123456789abcdef0123456789abcdef"
	tests := []struct {
		name       string
		reader     *exactApprovalReadinessReaderStub
		wantStatus int
		wantText   string
	}{
		{
			name: "reader returned different operation",
			reader: &exactApprovalReadinessReaderStub{readiness: execution.ExactActionApprovalReadiness{
				OperationID: "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AccountReference: "acct-0123456789abcdef", Status: "current", Current: true, ReadOnly: true,
			}},
			wantStatus: http.StatusConflict, wantText: "invalid or write-enabled",
		},
		{
			name: "reader returned unredacted or malformed account reference",
			reader: &exactApprovalReadinessReaderStub{readiness: execution.ExactActionApprovalReadiness{
				OperationID: operationID, AccountReference: "paypal-sandbox:synthetic-merchant", Status: "current", Current: true, ReadOnly: true,
			}},
			wantStatus: http.StatusConflict, wantText: "invalid or write-enabled",
		},
		{name: "quarantined ledger", reader: &exactApprovalReadinessReaderStub{err: execution.ErrLedgerQuarantined}, wantStatus: http.StatusConflict, wantText: "quarantined"},
		{name: "missing operation", reader: &exactApprovalReadinessReaderStub{err: execution.ErrDraftNotReady}, wantStatus: http.StatusNotFound, wantText: "not a persisted synthetic"},
		{name: "unavailable ledger", reader: &exactApprovalReadinessReaderStub{err: execution.ErrLedgerUnavailable}, wantStatus: http.StatusServiceUnavailable, wantText: "ledger is unavailable"},
		{name: "integrity failure", reader: &exactApprovalReadinessReaderStub{err: execution.ErrExecutionReceiptIntegrity}, wantStatus: http.StatusConflict, wantText: "failed integrity"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			handler := newExactApprovalReadinessTestHandler(t, testCase.reader)
			request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/operations/"+operationID+"/approval-readiness", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != testCase.wantStatus || !strings.Contains(response.Body.String(), testCase.wantText) {
				t.Errorf("GET operation approval readiness(%s) = %d/%s, want %d with %q", testCase.name, response.Code, response.Body.String(), testCase.wantStatus, testCase.wantText)
			}
		})
	}
}

func TestExactActionApprovalReadinessAPIRequiresOwnerAuthorizationBeforeReading(t *testing.T) {
	const operationID = "op_0123456789abcdef0123456789abcdef"
	reader := &exactApprovalReadinessReaderStub{readiness: execution.ExactActionApprovalReadiness{
		OperationID: operationID, AccountReference: "acct-0123456789abcdef", Status: "current", Current: true, OwnerProofVerified: true,
		Blockers: []string{}, ReadOnly: true, ProviderWritesEnabled: false,
	}}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, reader,
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct unqualified approval-readiness handler: %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/operations/"+operationID+"/approval-readiness", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || reader.calls != 0 || !strings.Contains(response.Body.String(), "same-user process isolation and OS-backed user verification") {
		t.Fatalf("unauthorized GET approval readiness = %d/calls=%d/%s; want auth boundary to reject before ledger read", response.Code, reader.calls, response.Body.String())
	}
}

func newExactApprovalReadinessTestHandler(t *testing.T, reader *exactApprovalReadinessReaderStub) http.Handler {
	t.Helper()
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, reader,
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct exact approval readiness handler: %v", err)
	}
	return qualifyAPIHandlerForTest(handler)
}

type exactApprovalReadinessReaderStub struct {
	readiness   execution.ExactActionApprovalReadiness
	err         error
	calls       int
	operationID string
}

func (*exactApprovalReadinessReaderStub) ListOperationActivity(context.Context, int) ([]execution.OperationActivity, error) {
	return nil, nil
}

func (reader *exactApprovalReadinessReaderStub) ReadExactActionApprovalReadiness(_ context.Context, operationID string) (execution.ExactActionApprovalReadiness, error) {
	reader.calls++
	reader.operationID = operationID
	return reader.readiness, reader.err
}

var _ ExecutionActivityReader = (*exactApprovalReadinessReaderStub)(nil)
var _ ExecutionExactActionApprovalReadinessReader = (*exactApprovalReadinessReaderStub)(nil)
