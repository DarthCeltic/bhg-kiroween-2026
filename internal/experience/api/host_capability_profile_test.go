package api

import (
	"encoding/json"
	"net/http"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/capabilities"
)

func TestWorkbenchAndOperationPreviewsShareHostCapabilityProfile(t *testing.T) {
	handler := newQualifiedTestHandler()
	closeable := handler.(*closeableHandler)

	boundaryResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/security-boundary", "")
	if boundaryResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/security-boundary = %d %s, want 200", boundaryResponse.Code, boundaryResponse.Body.String())
	}
	var boundary SecurityBoundaryStatus
	if err := json.Unmarshal(boundaryResponse.Body.Bytes(), &boundary); err != nil {
		t.Fatalf("decode security boundary: %v", err)
	}

	workbenchResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/workbench", "")
	if workbenchResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/workbench = %d %s, want 200", workbenchResponse.Code, workbenchResponse.Body.String())
	}
	var workbench struct {
		SecurityBoundary SecurityBoundaryStatus `json:"security_boundary"`
	}
	if err := json.Unmarshal(workbenchResponse.Body.Bytes(), &workbench); err != nil {
		t.Fatalf("decode workbench security boundary: %v", err)
	}
	if workbench.SecurityBoundary != boundary {
		t.Fatalf("standalone and workbench host boundaries differ: %#v != %#v", boundary, workbench.SecurityBoundary)
	}
	profile := boundary.HostCapabilities
	if profile.SameUserProcessIsolation != boundary.SameUserProcessIsolation || profile.OwnerVerification != boundary.OwnerVerification {
		t.Fatalf("host profile disagrees with authorization boundary: profile=%+v boundary=%+v", profile, boundary)
	}

	assertion := addSyntheticDraftEvidence(t, closeable.api.evidence, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	previewResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/preview", mustMarshalWorkflowJSON(t, validPreviewRequest(assertion)))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/execution/drafts/preview = %d %s, want 200", previewResponse.Code, previewResponse.Body.String())
	}
	var draftPreview draftPreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &draftPreview); err != nil {
		t.Fatalf("decode draft preview: %v", err)
	}
	assertExecutionTargetMatchesProfile(t, draftPreview.ExecutionTarget, profile, "preview-only", []string{
		"owner-verification", "same-user-process-isolation", "protected-storage",
	})

	itemResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/continuity/items",
		`{"kind":"note","title":"Synthetic host-boundary note","body":"Synthetic content for host-boundary testing.","topic":"synthetic"}`)
	if itemResponse.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/continuity/items = %d %s, want 201", itemResponse.Code, itemResponse.Body.String())
	}
	var item agentcontext.ContinuityItem
	if err := json.Unmarshal(itemResponse.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode synthetic Continuity item: %v", err)
	}
	requestResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/mcp/access-requests",
		`{"item_id":"`+item.ID+`","purpose":"Check the shared synthetic host profile","principal":"Synthetic MCP test host"}`)
	if requestResponse.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/mcp/access-requests = %d %s, want 201", requestResponse.Code, requestResponse.Body.String())
	}
	listResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/mcp/access-requests", "")
	if listResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/mcp/access-requests = %d %s, want 200", listResponse.Code, listResponse.Body.String())
	}
	var mcpSnapshot mcpAccessRequestListResponse
	if err := json.Unmarshal(listResponse.Body.Bytes(), &mcpSnapshot); err != nil {
		t.Fatalf("decode MCP access preview: %v", err)
	}
	if len(mcpSnapshot.Requests) != 1 {
		t.Fatalf("MCP access preview count = %d, want one request", len(mcpSnapshot.Requests))
	}
	assertExecutionTargetMatchesProfile(t, mcpSnapshot.Requests[0].EgressPreview.ExecutionTarget, profile,
		"consent-preview-only", []string{"owner-verification", "same-user-process-isolation"})
}

func assertExecutionTargetMatchesProfile(t *testing.T, target execution.ExecutionTarget, profile capabilities.Profile, status string, requirementCodes []string) {
	t.Helper()
	if target.Location != profile.ExecutionLocation || target.HostOS != profile.HostOS || target.HostArchitecture != profile.HostArchitecture {
		t.Fatalf("execution target host = %q/%q/%q, want profile host %q/%q/%q", target.Location, target.HostOS, target.HostArchitecture, profile.ExecutionLocation, profile.HostOS, profile.HostArchitecture)
	}
	if target.Status != status || !target.OwnerPresenceRequired || target.PairedDeviceApproval != profile.PairedDeviceApproval || target.RemoteExecution != profile.RemoteExecution {
		t.Fatalf("execution target capability boundary = %+v, want status %q, owner presence, and the same paired/remote state as profile %+v", target, status, profile)
	}
	if len(target.RequiredCapabilities) != len(requirementCodes) {
		t.Fatalf("execution target requirements = %+v, want %v", target.RequiredCapabilities, requirementCodes)
	}
	wantStatus := map[string]string{
		"owner-verification":          profile.OwnerVerification,
		"same-user-process-isolation": profile.SameUserProcessIsolation,
		"protected-storage":           profile.ProtectedStorage,
	}
	seen := make(map[string]bool, len(requirementCodes))
	for _, requirement := range target.RequiredCapabilities {
		if seen[requirement.Code] || wantStatus[requirement.Code] == "" || requirement.Status != wantStatus[requirement.Code] || requirement.NeededFor == "" {
			t.Errorf("execution target requirement = %+v, want a unique profile-bound status and purpose", requirement)
		}
		seen[requirement.Code] = true
	}
	for _, code := range requirementCodes {
		if !seen[code] {
			t.Errorf("execution target is missing profile capability %q", code)
		}
	}
}
