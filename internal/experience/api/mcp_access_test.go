package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestMCPContinuityReadRequiresVisibleOneUseOwnerConsent(t *testing.T) {
	handler := newQualifiedTestHandler()
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic handoff","body":"Only this approved synthetic paragraph is shared."}`))
	if created.Code != http.StatusCreated {
		t.Fatalf("create Continuity item status = %d, want 201: %s", created.Code, created.Body.String())
	}
	var item agentcontext.ContinuityItem
	if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode created item: %v", err)
	}

	body := `{"item_id":"` + item.ID + `","purpose":"Summarize the project handoff","principal":"Kiro test 1.0"}`
	requestResponse := httptest.NewRecorder()
	handler.ServeHTTP(requestResponse, localWriteRequest(http.MethodPost, "/api/v1/mcp/access-requests", body))
	if requestResponse.Code != http.StatusCreated {
		t.Fatalf("create MCP access request status = %d, want 201: %s", requestResponse.Code, requestResponse.Body.String())
	}
	if strings.Contains(requestResponse.Body.String(), item.Versions[0].Body) {
		t.Fatal("pending MCP request returned private Continuity body before owner approval")
	}
	var createdAccess struct {
		Request struct {
			ID                string `json:"id"`
			Status            string `json:"status"`
			PrincipalVerified bool   `json:"principal_verified"`
		} `json:"request"`
	}
	if err := json.Unmarshal(requestResponse.Body.Bytes(), &createdAccess); err != nil {
		t.Fatalf("decode MCP access request: %v", err)
	}
	if createdAccess.Request.ID == "" || createdAccess.Request.Status != "pending" || createdAccess.Request.PrincipalVerified {
		t.Fatalf("pending access request = %#v, want an unverified host awaiting owner approval", createdAccess.Request)
	}

	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/mcp/access-requests", nil))
	if listResponse.Code != http.StatusOK {
		t.Fatalf("list MCP access requests status = %d, want 200: %s", listResponse.Code, listResponse.Body.String())
	}
	var listed mcpAccessRequestListResponse
	if err := json.Unmarshal(listResponse.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode MCP access request list: %v", err)
	}
	if len(listed.Requests) != 1 || !listed.SensitivePreviewAvailable || !listed.Requests[0].SourceCurrent || listed.Requests[0].Preview == nil || listed.Requests[0].Preview.Version.Body != item.Versions[0].Body {
		t.Fatalf("owner review queue = %#v, want the exact current item preview", listed)
	}

	readPath := "/api/v1/mcp/access-requests/" + createdAccess.Request.ID + "/read"
	readBeforeApproval := httptest.NewRecorder()
	handler.ServeHTTP(readBeforeApproval, localWriteRequest(http.MethodPost, readPath, `{"principal":"Kiro test 1.0"}`))
	if readBeforeApproval.Code != http.StatusConflict || strings.Contains(readBeforeApproval.Body.String(), item.Versions[0].Body) {
		t.Fatalf("read before owner approval = %d %s, want conflict without private content", readBeforeApproval.Code, readBeforeApproval.Body.String())
	}

	decisionPath := "/api/v1/mcp/access-requests/" + createdAccess.Request.ID + "/decision"
	approved := httptest.NewRecorder()
	handler.ServeHTTP(approved, localWriteRequest(http.MethodPost, decisionPath, `{"decision":"approve"}`))
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"status":"approved"`) {
		t.Fatalf("owner approval = %d %s, want approved status", approved.Code, approved.Body.String())
	}

	wrongPrincipal := httptest.NewRecorder()
	handler.ServeHTTP(wrongPrincipal, localWriteRequest(http.MethodPost, readPath, `{"principal":"different host"}`))
	if wrongPrincipal.Code != http.StatusConflict || strings.Contains(wrongPrincipal.Body.String(), item.Versions[0].Body) {
		t.Fatalf("read as different MCP host = %d %s, want conflict without private content", wrongPrincipal.Code, wrongPrincipal.Body.String())
	}

	read := httptest.NewRecorder()
	handler.ServeHTTP(read, localWriteRequest(http.MethodPost, readPath, `{"principal":"Kiro test 1.0"}`))
	if read.Code != http.StatusOK {
		t.Fatalf("approved read status = %d, want 200: %s", read.Code, read.Body.String())
	}
	var result mcpContinuityReadResponse
	if err := json.Unmarshal(read.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode approved read: %v", err)
	}
	if result.Request.Status != "consumed" || result.Item.ItemID != item.ID || result.Item.Version.Body != item.Versions[0].Body {
		t.Fatalf("approved MCP read = %#v, want exactly the approved latest version", result)
	}
	replayed := httptest.NewRecorder()
	handler.ServeHTTP(replayed, localWriteRequest(http.MethodPost, readPath, `{"principal":"Kiro test 1.0"}`))
	if replayed.Code != http.StatusConflict || strings.Contains(replayed.Body.String(), item.Versions[0].Body) {
		t.Fatalf("replayed MCP read = %d %s, want conflict without private content", replayed.Code, replayed.Body.String())
	}
}

func TestMCPAccessPreviewDisclosesExactEgressAndBlocksBeforeApproval(t *testing.T) {
	handler := newQualifiedTestHandler()
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic egress review","body":"Synthetic exact body for egress review.","topic":"synthetic"}`))
	if created.Code != http.StatusCreated {
		t.Fatalf("create synthetic note status = %d, want 201: %s", created.Code, created.Body.String())
	}
	var item agentcontext.ContinuityItem
	if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode synthetic note: %v", err)
	}
	requestResponse := httptest.NewRecorder()
	handler.ServeHTTP(requestResponse, localWriteRequest(http.MethodPost, "/api/v1/mcp/access-requests", `{"item_id":"`+item.ID+`","purpose":"Review this synthetic note","principal":"Synthetic MCP test host"}`))
	if requestResponse.Code != http.StatusCreated {
		t.Fatalf("create pending request status = %d, want 201: %s", requestResponse.Code, requestResponse.Body.String())
	}
	var createdRequest struct {
		Request authority.MCPAccessRequest `json:"request"`
	}
	if err := json.Unmarshal(requestResponse.Body.Bytes(), &createdRequest); err != nil {
		t.Fatalf("decode pending request: %v", err)
	}
	if createdRequest.Request.Status != "pending" || createdRequest.Request.ApprovedAt != nil || strings.Contains(requestResponse.Body.String(), item.Versions[0].Body) {
		t.Fatalf("request creation released content or authority: status=%q approved_at=%v body=%s", createdRequest.Request.Status, createdRequest.Request.ApprovedAt, requestResponse.Body.String())
	}

	listed := httptest.NewRecorder()
	handler.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/mcp/access-requests", nil))
	if listed.Code != http.StatusOK {
		t.Fatalf("list egress previews status = %d, want 200: %s", listed.Code, listed.Body.String())
	}
	var snapshot mcpAccessRequestListResponse
	if err := json.Unmarshal(listed.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode egress previews: %v", err)
	}
	if len(snapshot.Requests) != 1 {
		t.Fatalf("egress preview count = %d, want 1", len(snapshot.Requests))
	}
	view := snapshot.Requests[0]
	egress := view.EgressPreview
	if egress.PolicyVersion != "mcp-continuity-egress-v2" || egress.Destination != createdRequest.Request.Destination || egress.Purpose != createdRequest.Request.Purpose || strings.Join(egress.Fields, "|") != strings.Join(createdRequest.Request.Fields, "|") {
		t.Fatalf("egress destination/purpose/fields/policy = %+v, want exact request disclosure", egress)
	}
	if egress.Retention != createdRequest.Request.Retention || egress.Retention.BHG == "" || egress.Retention.MCPHost == "" || egress.Retention.ModelProvider == "" {
		t.Fatalf("egress retention = %+v, want all three explicit retention boundaries bound to the request", egress.Retention)
	}
	wantReceiptFields := []string{"request.id", "request.tool", "request.item_id", "request.purpose", "request.principal", "request.principal_verified", "request.destination", "request.retention.bhg", "request.retention.mcp_host", "request.retention.model_provider", "request.fields", "request.policy_version", "request.scope", "request.excluded_fields", "request.redacted_fields", "request.source_session_id", "request.source_revision", "request.source_version", "request.arguments_sha256", "request.content_sha256", "request.status", "request.created_at", "request.expires_at", "request.approved_at", "request.consumed_at"}
	if strings.Join(egress.ReceiptFields, "|") != strings.Join(wantReceiptFields, "|") {
		t.Fatalf("MCP approval receipt fields = %#v, want exact read-response metadata %#v", egress.ReceiptFields, wantReceiptFields)
	}
	if egress.Scope != createdRequest.Request.Scope || strings.Join(egress.ExcludedFields, "|") != strings.Join(createdRequest.Request.ExcludedFields, "|") || egress.RedactedFields == nil || len(egress.RedactedFields) != 0 {
		t.Fatalf("egress scope/exclusions/redactions = %+v, want fixed scope, explicit exclusions, and explicit no-redaction disclosure", egress)
	}
	if egress.ReleaseStatus != "blocked_owner_approval" || egress.ReleaseReason == "" || egress.ProviderDispatchPerformed {
		t.Fatalf("pending egress status = %+v, want owner approval block and no provider dispatch", egress)
	}
	if egress.ExecutionTarget.Location != "current-host" || egress.ExecutionTarget.Status != "consent-preview-only" ||
		!egress.ExecutionTarget.OwnerPresenceRequired || egress.ExecutionTarget.RemoteExecution != "not-available" ||
		len(egress.ExecutionTarget.RequiredCapabilities) != 2 {
		t.Fatalf("MCP egress execution target = %+v, want current-host consent preview with owner and isolation requirements and no remote route", egress.ExecutionTarget)
	}
	wantHostRequirements := []string{"owner-verification", "same-user-process-isolation"}
	for index, requirement := range egress.ExecutionTarget.RequiredCapabilities {
		if requirement.Code != wantHostRequirements[index] || requirement.Status != "qualified" || requirement.NeededFor == "" {
			t.Errorf("MCP execution-host requirement %d = %+v, want %q with live status and purpose", index, requirement, wantHostRequirements[index])
		}
	}
	if view.Request.Status != "pending" || view.Request.ApprovedAt != nil || !view.SourceCurrent || view.Preview == nil || view.Preview.Version.Body != item.Versions[0].Body {
		t.Fatalf("owner preview should show exact current content while retaining a pending request: %+v", view)
	}
}

func TestMCPAccessReleaseStatusFailsClosed(t *testing.T) {
	cases := []struct {
		name          string
		status        string
		boundary      bool
		sourceCurrent bool
		want          string
	}{
		{name: "unqualified owner boundary", status: "pending", want: "blocked_owner_verification"},
		{name: "changed source", status: "pending", boundary: true, want: "blocked_source_changed"},
		{name: "pending approval", status: "pending", boundary: true, sourceCurrent: true, want: "blocked_owner_approval"},
		{name: "approved one-use read", status: "approved", boundary: true, sourceCurrent: true, want: "approved_waiting_for_one_use_read"},
		{name: "consumed replay", status: "consumed", boundary: true, want: "blocked_replay"},
		{name: "denied", status: "denied", boundary: true, want: "blocked_inactive_request"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			status, reason := mcpAccessReleaseStatus(test.status, test.boundary, test.sourceCurrent)
			if status != test.want || reason == "" {
				t.Fatalf("mcpAccessReleaseStatus(%q, %t, %t) = %q, %q; want %q and explanation", test.status, test.boundary, test.sourceCurrent, status, reason, test.want)
			}
		})
	}
}

func TestMCPContinuityConsentRejectsStaleSourceAndMalformedRequests(t *testing.T) {
	handler := newQualifiedTestHandler()
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic original","body":"Original version."}`))
	if created.Code != http.StatusCreated {
		t.Fatalf("create Continuity item status = %d, want 201: %s", created.Code, created.Body.String())
	}
	var item agentcontext.ContinuityItem
	if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode created item: %v", err)
	}

	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, localWriteRequest(http.MethodPost, "/api/v1/mcp/access-requests", `{"item_id":"`+item.ID+`","purpose":"short","principal":"Kiro"}`))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("short-purpose request status = %d, want 400: %s", bad.Code, bad.Body.String())
	}
	unknown := httptest.NewRecorder()
	handler.ServeHTTP(unknown, localWriteRequest(http.MethodPost, "/api/v1/mcp/access-requests", `{"item_id":"`+item.ID+`","purpose":"Read for summary","principal":"Kiro","allow_all":true}`))
	if unknown.Code != http.StatusBadRequest {
		t.Fatalf("unknown request field status = %d, want 400: %s", unknown.Code, unknown.Body.String())
	}

	requested := httptest.NewRecorder()
	handler.ServeHTTP(requested, localWriteRequest(http.MethodPost, "/api/v1/mcp/access-requests", `{"item_id":"`+item.ID+`","purpose":"Read for summary","principal":"Kiro"}`))
	var request struct {
		Request struct {
			ID string `json:"id"`
		} `json:"request"`
	}
	if requested.Code != http.StatusCreated || json.Unmarshal(requested.Body.Bytes(), &request) != nil || request.Request.ID == "" {
		t.Fatalf("create valid access request = %d %s", requested.Code, requested.Body.String())
	}

	reviseBody := `{"title":"Synthetic updated","body":"Updated version."}`
	revised := httptest.NewRecorder()
	handler.ServeHTTP(revised, localWriteRequest(http.MethodPut, "/api/v1/continuity/items/"+item.ID, reviseBody))
	if revised.Code != http.StatusOK {
		t.Fatalf("revise source item status = %d, want 200: %s", revised.Code, revised.Body.String())
	}
	decision := httptest.NewRecorder()
	handler.ServeHTTP(decision, localWriteRequest(http.MethodPost, "/api/v1/mcp/access-requests/"+request.Request.ID+"/decision", `{"decision":"approve"}`))
	if decision.Code != http.StatusConflict || strings.Contains(decision.Body.String(), "Updated version.") {
		t.Fatalf("approve stale source status = %d %s, want conflict without returning content", decision.Code, decision.Body.String())
	}
}

func TestMCPContinuityReadBlocksVersionChangedAfterApproval(t *testing.T) {
	handler := newQualifiedTestHandler()
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic original","body":"Approved text must not escape after a revision."}`))
	if created.Code != http.StatusCreated {
		t.Fatalf("create Continuity item status = %d, want 201: %s", created.Code, created.Body.String())
	}
	var item agentcontext.ContinuityItem
	if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode created item: %v", err)
	}
	requested := httptest.NewRecorder()
	handler.ServeHTTP(requested, localWriteRequest(http.MethodPost, "/api/v1/mcp/access-requests", `{"item_id":"`+item.ID+`","purpose":"Review the synthetic original","principal":"Kiro test 1.0"}`))
	var request struct {
		Request struct {
			ID string `json:"id"`
		} `json:"request"`
	}
	if requested.Code != http.StatusCreated || json.Unmarshal(requested.Body.Bytes(), &request) != nil || request.Request.ID == "" {
		t.Fatalf("create MCP access request = %d %s", requested.Code, requested.Body.String())
	}
	decision := httptest.NewRecorder()
	handler.ServeHTTP(decision, localWriteRequest(http.MethodPost, "/api/v1/mcp/access-requests/"+request.Request.ID+"/decision", `{"decision":"approve"}`))
	if decision.Code != http.StatusOK {
		t.Fatalf("approve MCP access request status = %d, want 200: %s", decision.Code, decision.Body.String())
	}
	revised := httptest.NewRecorder()
	handler.ServeHTTP(revised, localWriteRequest(http.MethodPut, "/api/v1/continuity/items/"+item.ID, `{"title":"Synthetic revised","body":"This text was not part of the approved preview."}`))
	if revised.Code != http.StatusOK {
		t.Fatalf("revise Continuity item status = %d, want 200: %s", revised.Code, revised.Body.String())
	}
	read := httptest.NewRecorder()
	path := "/api/v1/mcp/access-requests/" + request.Request.ID + "/read"
	handler.ServeHTTP(read, localWriteRequest(http.MethodPost, path, `{"principal":"Kiro test 1.0"}`))
	if read.Code != http.StatusConflict || strings.Contains(read.Body.String(), "Approved text must not escape") || strings.Contains(read.Body.String(), "not part of the approved preview") {
		t.Fatalf("read stale MCP approval = %d %s, want conflict without any item text", read.Code, read.Body.String())
	}
	listed := httptest.NewRecorder()
	handler.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/mcp/access-requests", nil))
	var state mcpAccessRequestListResponse
	if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &state) != nil || len(state.Requests) != 1 || state.Requests[0].Request.Status != "revoked" {
		t.Fatalf("stale MCP approval state = %d %s, want revoked request", listed.Code, listed.Body.String())
	}
}
