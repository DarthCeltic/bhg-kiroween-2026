package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/capabilities"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeCore struct{}

func (fakeCore) Health(context.Context) (HealthStatus, error) {
	return HealthStatus{
		Status:             "local-session-workbench",
		EvidenceStorage:    "session-memory-only",
		ExecutionLedger:    "ready-synthetic-only",
		ProviderDispatch:   "disabled",
		AgentRuntime:       "not-configured",
		ExternalConnectors: "not-configured",
		LocalModelUse:      "explicit-per-source-grant-required",
		BuildRevision:      "0123456789abcdef0123456789abcdef01234567",
		BuildModified:      "false",
		GoVersion:          "go1.27.2",
	}, nil
}

func (fakeCore) SecurityBoundary(context.Context) (SecurityBoundaryStatus, error) {
	return SecurityBoundaryStatus{
		RuntimeMode: "unpackaged-development", SameUserProcessIsolation: "not_qualified",
		OwnerVerification: "not_qualified", SensitiveAuthorizationAvailable: false,
		ProviderWritesEnabled: false, Disclosure: "Synthetic test boundary; sensitive access is unavailable.",
		HostCapabilities: capabilities.Profile{
			HostOS: "windows", HostArchitecture: "amd64", ExecutionLocation: "current-host", CoreOwner: "BHG",
			CoreScope: "shared-local-core", DataScope: "synthetic-only", OwnerVerification: "not_qualified",
			ProtectedStorage: "service-owned-synthetic-only-unqualified", BackgroundExecution: "restricted-service-present-unqualified",
			PairedDeviceApproval: "not-available", RemoteExecution: "not-available",
		},
	}, nil
}

func (fakeCore) InvoiceDraftReadiness(context.Context) (execution.DispatchReadiness, error) {
	return execution.ReadDispatchReadiness(), nil
}

func (fakeCore) ScrollResearchStatus(context.Context) (scrollresearch.Status, error) {
	return scrollresearch.New(scrollresearch.Config{}).Status(), nil
}

func (fakeCore) CallScrollResearch(_ context.Context, name string, _ json.RawMessage) (scrollresearch.Result, error) {
	return scrollresearch.Result{Tool: name, Trust: "untrusted-research-source-data", Data: map[string]any{"synthetic": true}}, nil
}

func (fakeCore) RequestContinuityAccess(_ context.Context, itemID, purpose, principal string) (authority.MCPAccessRequest, error) {
	return authority.MCPAccessRequest{ID: "mcpaccess_0123456789abcdef0123456789abcdef", Tool: "bhg_read_continuity_item", ItemID: itemID, Purpose: purpose, Principal: principal, Status: "pending", ExpiresAt: time.Now().UTC().Add(time.Minute)}, nil
}

func (fakeCore) ReadContinuityItem(_ context.Context, requestID, principal string) (ContinuityRead, error) {
	return ContinuityRead{
		Request: authority.MCPAccessRequest{ID: requestID, Tool: "bhg_read_continuity_item", ItemID: "ctx_synthetic", Principal: principal, Status: "consumed", SourceVersion: 1},
		Item:    ContinuityItem{ItemID: "ctx_synthetic", Kind: "note", Version: agentcontext.ContinuityVersion{Number: 1, Title: "Synthetic", Body: "Owner-approved body."}},
	}, nil
}

type fakeDocuments struct{}

func (fakeDocuments) ReadDocument(_ context.Context, name string) (ProjectDocument, error) {
	return ProjectDocument{Document: name, Path: "docs/BACKLOG.md", SHA256: "synthetic", Bytes: 8, Text: "synthetic", Trust: "untrusted project text"}, nil
}

type countingDocuments struct {
	calls int
}

func (d *countingDocuments) ReadDocument(ctx context.Context, name string) (ProjectDocument, error) {
	d.calls++
	return fakeDocuments{}.ReadDocument(ctx, name)
}

type duplicateKeyWriter struct {
	io.WriteCloser
	frame   strings.Builder
	mutated bool
}

func (w *duplicateKeyWriter) Write(input []byte) (int, error) {
	inputLength := len(input)
	for _, value := range input {
		if value != '\n' {
			if err := w.frame.WriteByte(value); err != nil {
				return 0, err
			}
			continue
		}

		frame := w.frame.String()
		w.frame.Reset()
		if strings.Contains(frame, `"method":"tools/call"`) && strings.Contains(frame, `"document":"backlog"`) {
			frame = strings.Replace(frame, `"document":"backlog"`, `"document":"backlog","document":"decisions"`, 1)
			w.mutated = true
		}
		if _, err := io.WriteString(w.WriteCloser, frame+"\n"); err != nil {
			return 0, err
		}
	}
	return inputLength, nil
}

func TestServerExposesBoundedReadOnlyToolsAndCurrentStatus(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	server, err := NewServer(fakeCore{}, fakeDocuments{})
	if err != nil {
		t.Fatalf("NewServer() error = %v, want BHG MCP server", err)
	}
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("Server.Connect() error = %v, want in-memory server transport", err)
	}
	defer serverSession.Close()
	client := sdk.NewClient(&sdk.Implementation{Name: "bhg-mcp-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("Client.Connect() error = %v, want in-memory MCP client", err)
	}
	defer clientSession.Close()

	listed, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ClientSession.ListTools() error = %v, want bounded tool catalog", err)
	}
	if len(listed.Tools) != 17 {
		t.Fatalf("ClientSession.ListTools() returned %d tools, want six bounded tools, nine Scroll Research tools, and two review-only proposal tools", len(listed.Tools))
	}
	toolNames := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		toolNames = append(toolNames, tool.Name)
		if tool.Annotations == nil {
			t.Errorf("MCP tool %q has no annotations", tool.Name)
			continue
		}
		wantReadOnly := tool.Name != "bhg_request_continuity_item_access" && tool.Name != "bhg_read_continuity_item" &&
			tool.Name != "bhg_research_plan" && tool.Name != "bhg_request_research_proposal" && tool.Name != "bhg_read_research_proposal"
		if tool.Annotations.ReadOnlyHint != wantReadOnly {
			t.Errorf("MCP tool %q read-only hint = %t, want %t", tool.Name, tool.Annotations.ReadOnlyHint, wantReadOnly)
		}
		if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
			t.Errorf("MCP tool %q destructive hint = %#v, want false", tool.Name, tool.Annotations.DestructiveHint)
		}
		if tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
			t.Errorf("MCP tool %q open-world hint = %#v, want false", tool.Name, tool.Annotations.OpenWorldHint)
		}
	}
	wantToolNames := []string{"bhg_invoice_draft_readiness", "bhg_project_document", "bhg_read_continuity_item", "bhg_read_research_proposal", "bhg_request_continuity_item_access", "bhg_request_research_proposal", "bhg_research_actions", "bhg_research_findings", "bhg_research_jobs", "bhg_research_open", "bhg_research_overview", "bhg_research_plan", "bhg_research_scroll_brief", "bhg_research_scrolls", "bhg_research_status", "bhg_security_boundary", "bhg_status"}
	if !slices.Equal(toolNames, wantToolNames) {
		t.Errorf("ClientSession.ListTools() names = %v, want deterministic BHG allowlist %v", toolNames, wantToolNames)
	}
	listedAgain, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ClientSession.ListTools() second call error = %v, want repeatable catalog", err)
	}
	toolNamesAgain := make([]string, 0, len(listedAgain.Tools))
	for _, tool := range listedAgain.Tools {
		toolNamesAgain = append(toolNamesAgain, tool.Name)
	}
	if !slices.Equal(toolNamesAgain, wantToolNames) {
		t.Errorf("ClientSession.ListTools() repeat names = %v, want deterministic allowlist %v", toolNamesAgain, wantToolNames)
	}

	researchStatusResult, err := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_research_status"})
	if err != nil || researchStatusResult.IsError {
		t.Fatalf("ClientSession.CallTool(bhg_research_status) = %#v, %v; want BHG connector configuration", researchStatusResult, err)
	}
	researchStatusJSON, err := json.Marshal(researchStatusResult.StructuredContent)
	if err != nil || !strings.Contains(string(researchStatusJSON), `"target_details":"withheld"`) || !strings.Contains(string(researchStatusJSON), `"mcp_connection":"not-checked"`) {
		t.Errorf("bhg_research_status = %s, %v; want withheld targets and unverified MCP state", researchStatusJSON, err)
	}
	researchPlanResult, err := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_research_plan", Arguments: map[string]any{"action": "acquire.dry_run", "params": map[string]any{"scroll": "SYNTHETIC-CONTROL-001"}}})
	if err != nil || researchPlanResult.IsError {
		t.Fatalf("ClientSession.CallTool(bhg_research_plan) = %#v, %v; want fixed BHG dry-run tool", researchPlanResult, err)
	}
	researchPlanJSON, err := json.Marshal(researchPlanResult.StructuredContent)
	if err != nil || !strings.Contains(string(researchPlanJSON), "untrusted-research-source-data") {
		t.Errorf("bhg_research_plan = %s, %v; want untrusted research data label", researchPlanJSON, err)
	}

	result, err := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_status"})
	if err != nil {
		t.Fatalf("ClientSession.CallTool(bhg_status) error = %v, want read-only status result", err)
	}
	if result.IsError {
		t.Fatalf("ClientSession.CallTool(bhg_status).IsError = true, want status result")
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("json.Marshal(bhg_status result) error = %v, want structured status", err)
	}
	var status HealthStatus
	if err := json.Unmarshal(encoded, &status); err != nil {
		t.Fatalf("json.Unmarshal(bhg_status result) error = %v, want status fields", err)
	}
	if status.ProviderDispatch != "disabled" || status.EvidenceStorage != "session-memory-only" {
		t.Errorf("bhg_status = %#v, want provider dispatch disabled and session-only evidence", status)
	}
	if status.BuildRevision != "0123456789abcdef0123456789abcdef01234567" || status.BuildModified != "false" || status.GoVersion != "go1.27.2" {
		t.Errorf("bhg_status build identity = %#v, want revision, modified state, and Go version", status)
	}
	boundaryResult, err := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_security_boundary"})
	if err != nil || boundaryResult == nil || boundaryResult.IsError {
		t.Fatalf("ClientSession.CallTool(bhg_security_boundary) = %#v, %v; want current qualification state", boundaryResult, err)
	}
	boundaryJSON, err := json.Marshal(boundaryResult.StructuredContent)
	if err != nil {
		t.Fatalf("json.Marshal(bhg_security_boundary) error = %v", err)
	}
	var boundary SecurityBoundaryStatus
	if err := json.Unmarshal(boundaryJSON, &boundary); err != nil {
		t.Fatalf("json.Unmarshal(bhg_security_boundary) error = %v", err)
	}
	if boundary.SensitiveAuthorizationAvailable || boundary.ProviderWritesEnabled || boundary.SameUserProcessIsolation != "not_qualified" || boundary.OwnerVerification != "not_qualified" {
		t.Errorf("bhg_security_boundary = %#v; want sensitive authorization and provider writes disabled, qualification unproven", boundary)
	}
	if boundary.HostCapabilities.CoreOwner != "BHG" || boundary.HostCapabilities.ExecutionLocation != "current-host" ||
		boundary.HostCapabilities.RemoteExecution != "not-available" {
		t.Errorf("bhg_security_boundary host profile = %#v; want BHG-owned current-host execution with remote execution unavailable", boundary.HostCapabilities)
	}
	deniedAction, deniedErr := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_execute_action", Arguments: map[string]any{"action": "synthetic-test"}})
	var protocolErr *jsonrpc.Error
	if !errors.As(deniedErr, &protocolErr) {
		t.Fatalf("CallTool(bhg_execute_action) = result %#v, error %v; want JSON-RPC unknown-tool error", deniedAction, deniedErr)
	}
	if protocolErr.Code != jsonrpc.CodeInvalidParams || !strings.Contains(protocolErr.Message, `unknown tool "bhg_execute_action"`) {
		t.Fatalf("CallTool(bhg_execute_action) error = %#v, want code %d and the specific unknown-tool message", protocolErr, jsonrpc.CodeInvalidParams)
	}
	postDenialStatus, postDenialErr := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_status"})
	if postDenialErr != nil || postDenialStatus == nil || postDenialStatus.IsError {
		t.Fatalf("CallTool(bhg_status) after unknown-tool rejection = %#v, %v; want same MCP session to remain usable", postDenialStatus, postDenialErr)
	}
	if _, ok := postDenialStatus.StructuredContent.(map[string]any); !ok {
		t.Fatalf("CallTool(bhg_status) after unknown-tool rejection structured content = %T, want status metadata", postDenialStatus.StructuredContent)
	}
	invalidCall, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "bhg_status",
		Arguments: map[string]any{"authority": "owner"},
	})
	if err == nil && (invalidCall == nil || !invalidCall.IsError) {
		t.Errorf("ClientSession.CallTool(bhg_status, unknown field) = %#v, %v; want schema rejection", invalidCall, err)
	}

	readinessResult, err := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_invoice_draft_readiness"})
	if err != nil {
		t.Fatalf("ClientSession.CallTool(bhg_invoice_draft_readiness) error = %v, want read-only gate view", err)
	}
	encoded, err = json.Marshal(readinessResult.StructuredContent)
	if err != nil {
		t.Fatalf("json.Marshal(invoice readiness result) error = %v, want structured readiness", err)
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(encoded, &readiness); err != nil {
		t.Fatalf("json.Unmarshal(invoice readiness result) error = %v, want gate fields", err)
	}
	if readiness.ProviderWritesEnabled || len(readiness.Gates) != 6 {
		t.Errorf("bhg_invoice_draft_readiness = %#v, want six gates and provider writes disabled", readiness)
	}

	accessRequest, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name: "bhg_request_continuity_item_access",
		Arguments: map[string]any{
			"item_id": "ctx_synthetic",
			"purpose": "Summarize the approved test note",
		},
	})
	if err != nil || accessRequest.IsError {
		t.Fatalf("CallTool(bhg_request_continuity_item_access) = %#v, %v; want a pending request without item text", accessRequest, err)
	}
	requestJSON, err := json.Marshal(accessRequest.StructuredContent)
	if err != nil {
		t.Fatalf("marshal pending access request: %v", err)
	}
	if strings.Contains(string(requestJSON), "Owner-approved body") || !strings.Contains(string(requestJSON), "pending") {
		t.Fatalf("pending access result = %s, want status only and no private body", requestJSON)
	}
	readResult, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "bhg_read_continuity_item",
		Arguments: map[string]any{"request_id": "mcpaccess_0123456789abcdef0123456789abcdef"},
	})
	if err != nil || readResult.IsError {
		t.Fatalf("CallTool(bhg_read_continuity_item) = %#v, %v; want one approved item", readResult, err)
	}
	readJSON, err := json.Marshal(readResult.StructuredContent)
	if err != nil || !strings.Contains(string(readJSON), "Owner-approved body") || !strings.Contains(string(readJSON), "bhg-mcp-test test") {
		t.Fatalf("approved Continuity read = %s, %v; want exact item and the claimed MCP host identity", readJSON, err)
	}
}

func TestMCPScrollResearchStatusReportsCatalogDriftAsToolError(t *testing.T) {
	t.Parallel()

	status := scrollresearch.New(scrollresearch.Config{}).Status()
	status.Tools[0].Name = "argus_submit"
	requestCount := 0
	coreHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/research/status" {
			t.Errorf("Core request = %s %s; want GET /api/v1/research/status", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(status); err != nil {
			t.Errorf("json.NewEncoder(w).Encode(status) error = %v, want nil", err)
		}
	}))
	t.Cleanup(coreHTTP.Close)
	parsedURL, err := url.Parse(coreHTTP.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v, want valid httptest URL", coreHTTP.URL, err)
	}
	core, err := NewCoreAPI(parsedURL.Host)
	if err != nil {
		t.Fatalf("NewCoreAPI(%q) error = %v, want synthetic loopback client", parsedURL.Host, err)
	}
	t.Cleanup(core.Close)

	server, err := NewServer(core, fakeDocuments{})
	if err != nil {
		t.Fatalf("NewServer() error = %v, want BHG MCP server backed by synthetic loopback client", err)
	}
	ctx := context.Background()
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("Server.Connect() error = %v, want in-memory MCP server transport", err)
	}
	defer serverSession.Close()
	client := sdk.NewClient(&sdk.Implementation{Name: "bhg-mcp-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("Client.Connect() error = %v, want in-memory MCP client transport", err)
	}
	defer clientSession.Close()

	result, callErr := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_research_status"})
	if callErr == nil && (result == nil || !result.IsError) {
		t.Fatalf("CallTool(bhg_research_status) = %#v, %v; want catalog drift surfaced as an MCP tool error", result, callErr)
	}
	if result != nil && !result.IsError && result.StructuredContent != nil {
		t.Errorf("CallTool(bhg_research_status) exposed structured status %#v alongside error %v; want drifted status withheld", result.StructuredContent, callErr)
	}
	if requestCount != 1 {
		t.Errorf("synthetic core request count = %d, want one fixed read-only status request", requestCount)
	}
}

func TestServerRejectsUnlistedProjectDocuments(t *testing.T) {
	t.Parallel()
	server, err := NewServer(fakeCore{}, fakeDocuments{})
	if err != nil {
		t.Fatalf("NewServer() error = %v, want BHG MCP server", err)
	}
	ctx := context.Background()
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("Server.Connect() error = %v, want in-memory server transport", err)
	}
	defer serverSession.Close()
	client := sdk.NewClient(&sdk.Implementation{Name: "bhg-mcp-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("Client.Connect() error = %v, want in-memory MCP client", err)
	}
	defer clientSession.Close()
	result, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "bhg_project_document",
		Arguments: map[string]any{"document": "../../.env"},
	})
	if err == nil && (result == nil || !result.IsError) {
		t.Errorf("ClientSession.CallTool(bhg_project_document, ../../.env) = %#v, %v; want tool error", result, err)
	}
}

func TestServeRejectsDuplicateToolArgumentKeysBeforeDocumentRead(t *testing.T) {
	t.Parallel()
	serverInput, clientOutput := io.Pipe()
	clientInput, serverOutput := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	serveDone := make(chan error, 1)
	documents := &countingDocuments{}
	go func() {
		serveDone <- Serve(ctx, fakeCore{}, documents, serverInput, serverOutput)
	}()
	t.Cleanup(func() {
		cancel()
		_ = serverInput.Close()
		_ = clientOutput.Close()
		_ = clientInput.Close()
		_ = serverOutput.Close()
	})

	writer := &duplicateKeyWriter{WriteCloser: clientOutput}
	client := sdk.NewClient(&sdk.Implementation{Name: "bhg-duplicate-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientInput, Writer: writer}, nil)
	if err != nil {
		t.Fatalf("Client.Connect(stdio) error = %v, want MCP connection before the malformed tool call", err)
	}
	result, callErr := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "bhg_project_document",
		Arguments: map[string]any{"document": "backlog"},
	})
	if !writer.mutated {
		t.Fatalf("duplicateKeyWriter.mutated = false, request result %#v, %v; want one raw duplicate-key request", result, callErr)
	}
	if callErr == nil {
		t.Errorf("CallTool(bhg_project_document, duplicate document keys) = %#v, nil; want the strict stdio boundary to reject the malformed JSON frame", result)
	}
	if err := clientSession.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("ClientSession.Close(stdio) error = %v, want clean close", err)
	}
	cancel()
	select {
	case <-serveDone:
	case <-time.After(time.Second):
		t.Error("Serve(stdio) did not stop after duplicate-key request and cancellation")
	}
	if documents.calls != 0 {
		t.Errorf("ProjectDocumentReader.ReadDocument calls for duplicate MCP argument keys = %d, want 0", documents.calls)
	}
}

func TestStrictJSONLineReaderRejectsMalformedFrames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		frame []byte
		limit int
	}{
		{name: "invalid UTF-8", frame: []byte{'{', '"', 'v', '"', ':', '"', 0xff, '"', '}', '\n'}, limit: 32},
		{name: "oversized frame", frame: []byte(`{"value":"too long"}` + "\n"), limit: 8},
		{name: "missing newline", frame: []byte(`{"value":1}`), limit: 32},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reader := newStrictJSONLineReader(io.NopCloser(strings.NewReader(string(test.frame))), test.limit)
			defer reader.Close()
			if _, err := reader.Read(make([]byte, test.limit+2)); err == nil {
				t.Fatalf("strictJSONLineReader.Read(%s) error = nil, want frame rejection", test.name)
			}
		})
	}
}

func TestServeUsesStdioMCPFrames(t *testing.T) {
	t.Parallel()
	serverInput, clientOutput := io.Pipe()
	clientInput, serverOutput := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- Serve(ctx, fakeCore{}, fakeDocuments{}, serverInput, serverOutput)
	}()
	t.Cleanup(func() {
		cancel()
		_ = serverInput.Close()
		_ = clientOutput.Close()
		_ = clientInput.Close()
		_ = serverOutput.Close()
	})

	client := sdk.NewClient(&sdk.Implementation{Name: "bhg-stdio-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientInput, Writer: clientOutput}, nil)
	if err != nil {
		t.Fatalf("Client.Connect(stdio) error = %v, want MCP connection over newline-delimited JSON", err)
	}
	discovery := clientSession.InitializeResult()
	if discovery == nil {
		t.Fatal("ClientSession.InitializeResult(stdio) = nil, want server discovery result")
	}
	if got, want := discovery.ProtocolVersion, "2026-07-28"; got != want {
		t.Fatalf("ClientSession.InitializeResult(stdio).ProtocolVersion = %q, want %q", got, want)
	}
	if discovery.ServerInfo == nil {
		t.Fatal("ClientSession.InitializeResult(stdio).ServerInfo = nil, want BHG identity")
	}
	if got, want := discovery.ServerInfo.Name, "bhg"; got != want {
		t.Fatalf("ClientSession.InitializeResult(stdio).ServerInfo.Name = %q, want %q", got, want)
	}
	listed, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ClientSession.ListTools(stdio) error = %v, want BHG tool list", err)
	}
	if len(listed.Tools) != 17 {
		t.Fatalf("ClientSession.ListTools(stdio) returned %d tools, want seventeen BHG tools", len(listed.Tools))
	}
	result, err := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_status"})
	if err != nil {
		t.Fatalf("ClientSession.CallTool(stdio, bhg_status) error = %v, want bounded status result", err)
	}
	if result.IsError {
		t.Errorf("ClientSession.CallTool(stdio, bhg_status).IsError = true, want status response")
	}
	if err := clientSession.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("ClientSession.Close(stdio) error = %v, want clean close", err)
	}
	cancel()
	select {
	case err := <-serveDone:
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("Serve(stdio) error = %v, want clean or cancelled shutdown", err)
		}
	case <-time.After(time.Second):
		t.Error("Serve(stdio) did not stop within 1 second after cancellation")
	}
}
