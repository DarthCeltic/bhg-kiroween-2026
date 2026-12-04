package execution

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestDispatchAfterLinkedAmendmentMakesNoProviderRequests(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	source, successor := syntheticDraftAmendmentFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, source, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSourceWithAssertions(linked amendment): %v", err)
	}
	assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "supersession")
	readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, reserved.OperationID)
	if err != nil || readiness.Status != "stale" || readiness.Current || readiness.ApprovalID != approval.ApprovalID || readiness.ProviderWritesEnabled {
		t.Fatalf("ReadExactActionApprovalReadiness(after amendment) = %+v, %v; want exact approval stale before dispatch", readiness, err)
	}

	var mu sync.Mutex
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		routes = append(routes, request.Method+" "+request.URL.Path)
		mu.Unlock()
		http.Error(writer, "unexpected provider request after stale approval", http.StatusInternalServerError)
	}))
	defer server.Close()

	client := &paypalClient{
		clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL,
		httpClient: server.Client(), allowExternalRequests: true,
	}
	if _, err := ledger.dispatchDraft(ctx, client, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(after linked amendment) error = %v, want ErrApprovalRejected", err)
	}
	mu.Lock()
	gotRoutes := append([]string(nil), routes...)
	mu.Unlock()
	if len(gotRoutes) != 0 {
		t.Fatalf("provider requests after linked amendment invalidated approval = %v, want none", gotRoutes)
	}

	var attempts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count attempts after stale-amendment dispatch rejection: %v", err)
	}
	if attempts != 0 {
		t.Fatalf("attempt rows after stale-amendment dispatch rejection = %d, want 0", attempts)
	}
	var decisions, consumptions int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, reserved.OperationID).Scan(&decisions); err != nil {
		t.Fatalf("count dispatch decisions after stale-amendment rejection: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count approval consumptions after stale-amendment rejection: %v", err)
	}
	if decisions != 0 || consumptions != 0 {
		t.Fatalf("dispatch decisions/approval consumptions after stale-amendment rejection = %d/%d, want 0/0", decisions, consumptions)
	}
}
