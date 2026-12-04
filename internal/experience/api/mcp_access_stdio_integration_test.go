package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	bhgmcp "github.com/DarthCeltic/brain-housing-group/internal/mcp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPStdioContinuityConsentOwnerDecisionAndOneUseRead(t *testing.T) {
	// The API handler below uses a fake qualified owner-action contract only so
	// this test can exercise the owner decision route. MCP client identity stays
	// self-reported, and the test is not evidence of installed owner or host
	// authentication qualification.
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen on a synthetic loopback port: %v", err)
	}
	coreAddress := listener.Addr().String()
	baseURL := "http://" + coreAddress
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizer(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(),
		nil, nil, nil, nil, nil, authorizer, coreAddress, "http://127.0.0.1:5173",
	)
	if err != nil {
		_ = listener.Close()
		t.Fatalf("construct API with synthetic owner-action contract: %v", err)
	}
	apiServer := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	go func() { _ = apiServer.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = apiServer.Shutdown(ctx)
		if closeable, ok := handler.(interface{ Close() error }); ok {
			_ = closeable.Close()
		}
	})

	ownerHTTP := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 3 * time.Second}
	t.Cleanup(ownerHTTP.CloseIdleConnections)
	core, err := bhgmcp.NewCoreAPI(coreAddress)
	if err != nil {
		t.Fatalf("NewCoreAPI(%q): %v", coreAddress, err)
	}
	t.Cleanup(core.Close)
	const (
		itemBody              = "SYNTHETIC_MCP_ITEM_BODY_b3e7f9_exact_owner_review_only"
		itemTitle             = "Synthetic MCP one-item review"
		approvedClientName    = "synthetic-mcp-owner-approved-client"
		approvedClientVersion = "1.0"
		otherClientName       = "synthetic-mcp-different-client"
		otherClientVersion    = "9.0"
	)
	item := createSyntheticMCPContinuityItem(t, ownerHTTP, baseURL, itemTitle, itemBody)
	approvedClient := newMCPAccessStdioClient(t, core, approvedClientName, approvedClientVersion)
	otherClient := newMCPAccessStdioClient(t, core, otherClientName, otherClientVersion)
	approvedPrincipal := approvedClientName + " " + approvedClientVersion

	approvedPurpose := "Summarize this exact synthetic note for review."
	approvedID := requestMCPContinuityAccess(t, approvedClient, item.ID, approvedPurpose, itemBody)
	approvedView := readMCPAccessQueueItem(t, ownerHTTP, baseURL, approvedID)
	assertMCPAccessOwnerPreview(t, approvedView, item.ID, itemTitle, itemBody, approvedPurpose, approvedPrincipal, "pending")
	decisionReceipt := postMCPWorkbenchDecision(t, ownerHTTP, baseURL, approvedID, "approve")
	if decisionReceipt.Status != "approved" || decisionReceipt.ItemID != item.ID || decisionReceipt.Purpose != approvedPurpose || decisionReceipt.Principal != approvedPrincipal {
		t.Fatalf("Workbench approval receipt = %+v; want approval bound to exact item, purpose, and stdio principal", decisionReceipt)
	}
	if encoded, _ := json.Marshal(decisionReceipt); strings.Contains(string(encoded), itemBody) {
		t.Fatalf("Workbench approval receipt exposed item content: %s", encoded)
	}

	otherRead, otherErr := callMCPContinuityRead(t, otherClient, approvedID)
	assertMCPReadDeniedWithoutContent(t, otherRead, otherErr, itemBody, "different client")
	approvedRead, approvedErr := callMCPContinuityRead(t, approvedClient, approvedID)
	if approvedErr != nil || approvedRead == nil || approvedRead.IsError {
		t.Fatalf("approved original stdio client read = %#v, %v; want one exact item read", approvedRead, approvedErr)
	}
	var returned bhgmcp.ContinuityRead
	if err := decodeStructuredMCPResult(approvedRead.StructuredContent, &returned); err != nil {
		t.Fatalf("decode approved MCP Continuity read: %v", err)
	}
	if returned.Request.Status != "consumed" || returned.Request.ItemID != item.ID || returned.Request.Purpose != approvedPurpose ||
		returned.Request.Principal != approvedPrincipal || returned.Request.PrincipalVerified ||
		returned.Item.ItemID != item.ID || returned.Item.Version.Title != itemTitle || returned.Item.Version.Body != itemBody {
		t.Fatalf("approved MCP read = %+v; want only the exact approved item version and self-reported client binding", returned)
	}
	requestReceiptJSON, err := json.Marshal(returned.Request)
	if err != nil || strings.Contains(string(requestReceiptJSON), itemBody) || strings.Contains(string(requestReceiptJSON), itemTitle) {
		t.Fatalf("consumed access receipt = %s, %v; want metadata and digests without item title/body", requestReceiptJSON, err)
	}
	replay, replayErr := callMCPContinuityRead(t, approvedClient, approvedID)
	assertMCPReadDeniedWithoutContent(t, replay, replayErr, itemBody, "same-client replay")

	deniedPurpose := "Review this note for a separate synthetic purpose."
	deniedID := requestMCPContinuityAccess(t, approvedClient, item.ID, deniedPurpose, itemBody)
	deniedView := readMCPAccessQueueItem(t, ownerHTTP, baseURL, deniedID)
	assertMCPAccessOwnerPreview(t, deniedView, item.ID, itemTitle, itemBody, deniedPurpose, approvedPrincipal, "pending")
	deniedReceipt := postMCPWorkbenchDecision(t, ownerHTTP, baseURL, deniedID, "deny")
	if deniedReceipt.Status != "denied" || deniedReceipt.ItemID != item.ID || deniedReceipt.Purpose != deniedPurpose || deniedReceipt.Principal != approvedPrincipal {
		t.Fatalf("Workbench denial receipt = %+v; want denied exact item/purpose/principal without content", deniedReceipt)
	}
	deniedRead, deniedErr := callMCPContinuityRead(t, approvedClient, deniedID)
	assertMCPReadDeniedWithoutContent(t, deniedRead, deniedErr, itemBody, "owner-denied request")

	revokedPurpose := "Review the exact note before revoking access."
	revokedID := requestMCPContinuityAccess(t, approvedClient, item.ID, revokedPurpose, itemBody)
	assertMCPAccessOwnerPreview(t, readMCPAccessQueueItem(t, ownerHTTP, baseURL, revokedID), item.ID, itemTitle, itemBody, revokedPurpose, approvedPrincipal, "pending")
	if receipt := postMCPWorkbenchDecision(t, ownerHTTP, baseURL, revokedID, "approve"); receipt.Status != "approved" {
		t.Fatalf("Workbench approval before revocation = %+v, want approved", receipt)
	}
	revokedReceipt := postMCPWorkbenchDecision(t, ownerHTTP, baseURL, revokedID, "revoke")
	if revokedReceipt.Status != "revoked" || revokedReceipt.ItemID != item.ID || revokedReceipt.Purpose != revokedPurpose || revokedReceipt.Principal != approvedPrincipal {
		t.Fatalf("Workbench revoke receipt = %+v; want revoked exact item/purpose/principal without content", revokedReceipt)
	}
	revokedRead, revokedErr := callMCPContinuityRead(t, approvedClient, revokedID)
	assertMCPReadDeniedWithoutContent(t, revokedRead, revokedErr, itemBody, "owner-revoked request")

	if authorizer.calls < 6 {
		t.Fatalf("synthetic owner-action authorization calls = %d; want protected owner queue/decision routes to use the injected test contract", authorizer.calls)
	}
}

func createSyntheticMCPContinuityItem(t *testing.T, client *http.Client, baseURL, title, body string) agentcontext.ContinuityItem {
	t.Helper()
	response, responseBody := mcpOwnerAPIRequest(t, client, baseURL, http.MethodPost, "/api/v1/continuity/items",
		`{"kind":"note","title":"`+title+`","body":"`+body+`"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create synthetic Continuity item = %d %s, want 201", response.StatusCode, responseBody)
	}
	var item agentcontext.ContinuityItem
	if err := json.Unmarshal(responseBody, &item); err != nil || item.ID == "" || len(item.Versions) != 1 || item.Versions[0].Title != title || item.Versions[0].Body != body {
		t.Fatalf("synthetic Continuity item = %+v, decode error %v; want exact test-only item", item, err)
	}
	return item
}

func requestMCPContinuityAccess(t *testing.T, session *sdk.ClientSession, itemID, purpose, itemBody string) string {
	t.Helper()
	result, err := session.CallTool(context.Background(), &sdk.CallToolParams{
		Name:      "bhg_request_continuity_item_access",
		Arguments: map[string]any{"item_id": itemID, "purpose": purpose},
	})
	if err != nil || result == nil || result.IsError {
		t.Fatalf("stdio request for exact Continuity item = %#v, %v; want pending owner request", result, err)
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil || strings.Contains(string(encoded), itemBody) {
		t.Fatalf("pending stdio receipt = %s, %v; want request metadata only without item body", encoded, err)
	}
	var receipt struct {
		RequestID string `json:"request_id"`
		Status    string `json:"status"`
	}
	if err := json.Unmarshal(encoded, &receipt); err != nil || receipt.RequestID == "" || receipt.Status != "pending" {
		t.Fatalf("pending stdio receipt = %s, decode error %v; want request ID/status", encoded, err)
	}
	return receipt.RequestID
}

func readMCPAccessQueueItem(t *testing.T, client *http.Client, baseURL, requestID string) mcpAccessRequestView {
	t.Helper()
	response, body := mcpOwnerAPIRequest(t, client, baseURL, http.MethodGet, "/api/v1/mcp/access-requests", "")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("Workbench MCP queue = %d %s; want 200", response.StatusCode, body)
	}
	var queue mcpAccessRequestListResponse
	if err := json.Unmarshal(body, &queue); err != nil || !queue.ReadOnly || !queue.SensitivePreviewAvailable {
		t.Fatalf("Workbench MCP queue = %+v, decode error %v; want owner-visible synthetic preview", queue, err)
	}
	for _, item := range queue.Requests {
		if item.Request.ID == requestID {
			return item
		}
	}
	t.Fatalf("Workbench MCP queue omitted exact request %q", requestID)
	return mcpAccessRequestView{}
}

func assertMCPAccessOwnerPreview(t *testing.T, view mcpAccessRequestView, itemID, title, body, purpose, principal, status string) {
	t.Helper()
	if view.Request.ID == "" || view.Request.ItemID != itemID || view.Request.Purpose != purpose || view.Request.Principal != principal ||
		view.Request.PrincipalVerified || view.Request.Status != status || !view.SourceCurrent || view.Preview == nil ||
		view.Preview.ItemID != itemID || view.Preview.Version.Title != title || view.Preview.Version.Body != body ||
		view.EgressPreview.Purpose != purpose || view.EgressPreview.ReleaseStatus != "blocked_owner_approval" {
		t.Fatalf("owner-facing MCP preview = %+v; want exact current item/purpose/self-reported principal in %s state", view, status)
	}
	requestBytes, err := json.Marshal(view.Request)
	if err != nil || strings.Contains(string(requestBytes), title) || strings.Contains(string(requestBytes), body) {
		t.Fatalf("owner request receipt = %s, %v; want metadata/digests only, with text confined to the explicit preview", requestBytes, err)
	}
	for _, field := range view.EgressPreview.ReceiptFields {
		if strings.Contains(strings.ToLower(field), "body") || strings.Contains(strings.ToLower(field), "title") {
			t.Errorf("MCP egress receipt field %q exposes content instead of a redacted receipt", field)
		}
	}
}

func postMCPWorkbenchDecision(t *testing.T, client *http.Client, baseURL, requestID, decision string) authority.MCPAccessRequest {
	t.Helper()
	response, body := mcpOwnerAPIRequest(t, client, baseURL, http.MethodPost,
		"/api/v1/mcp/access-requests/"+requestID+"/decision", `{"decision":"`+decision+`"}`)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("Workbench MCP %s decision = %d %s; want 200", decision, response.StatusCode, body)
	}
	var result struct {
		Request authority.MCPAccessRequest `json:"request"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Request.ID != requestID {
		t.Fatalf("Workbench MCP %s decision receipt = %s, decode error %v", decision, body, err)
	}
	if strings.Contains(string(body), "SYNTHETIC_MCP_ITEM_BODY_b3e7f9_exact_owner_review_only") {
		t.Fatalf("Workbench MCP %s decision receipt exposed content: %s", decision, body)
	}
	return result.Request
}

func callMCPContinuityRead(t *testing.T, session *sdk.ClientSession, requestID string) (*sdk.CallToolResult, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "bhg_read_continuity_item",
		Arguments: map[string]any{"request_id": requestID},
	})
}

func assertMCPReadDeniedWithoutContent(t *testing.T, result *sdk.CallToolResult, err error, itemBody, scenario string) {
	t.Helper()
	if err == nil && (result == nil || !result.IsError) {
		t.Fatalf("MCP read %s = %#v, %v; want denial", scenario, result, err)
	}
	if result != nil {
		encoded, marshalErr := json.Marshal(result)
		if marshalErr != nil || strings.Contains(string(encoded), itemBody) {
			t.Fatalf("MCP read denial %s = %s, %v; want no item content", scenario, encoded, marshalErr)
		}
	}
}

func mcpOwnerAPIRequest(t *testing.T, client *http.Client, baseURL, method, path, body string) (*http.Response, []byte) {
	t.Helper()
	request, err := http.NewRequest(method, baseURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build owner-facing MCP API request: %v", err)
	}
	request.Header.Set("Origin", baseURL)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("send owner-facing MCP API request %s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		t.Fatalf("read owner-facing MCP API response: %v", err)
	}
	return response, responseBody
}

func newMCPAccessStdioClient(t *testing.T, core bhgmcp.CoreReader, name, version string) *sdk.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	serverInput, clientOutput := io.Pipe()
	clientInput, serverOutput := io.Pipe()
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- bhgmcp.Serve(ctx, core, emptyMCPAccessDocuments{}, serverInput, serverOutput)
	}()
	client := sdk.NewClient(&sdk.Implementation{Name: name, Version: version}, nil)
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientInput, Writer: clientOutput}, nil)
	if err != nil {
		cancel()
		_ = serverInput.Close()
		_ = clientOutput.Close()
		_ = clientInput.Close()
		_ = serverOutput.Close()
		t.Fatalf("connect synthetic MCP stdio client %q: %v", name, err)
	}
	t.Cleanup(func() {
		cancel()
		_ = session.Close()
		_ = serverInput.Close()
		_ = clientOutput.Close()
		_ = clientInput.Close()
		_ = serverOutput.Close()
		select {
		case serveErr := <-serveDone:
			if serveErr != nil && !errors.Is(serveErr, context.Canceled) && !errors.Is(serveErr, io.ErrClosedPipe) {
				t.Errorf("synthetic MCP stdio server %q stopped with %v", name, serveErr)
			}
		case <-time.After(time.Second):
			t.Errorf("synthetic MCP stdio server %q did not stop after test cleanup", name)
		}
	})
	return session
}

type emptyMCPAccessDocuments struct{}

func (emptyMCPAccessDocuments) ReadDocument(context.Context, string) (bhgmcp.ProjectDocument, error) {
	return bhgmcp.ProjectDocument{}, errors.New("project documents are not used by the Continuity consent test")
}

func decodeStructuredMCPResult(value any, destination any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, destination)
}

var _ bhgmcp.ProjectDocumentReader = emptyMCPAccessDocuments{}
