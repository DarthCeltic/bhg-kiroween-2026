package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type connectorBackedCore struct {
	fakeCore
	research *scrollresearch.Connector
}

func (core connectorBackedCore) ScrollResearchStatus(context.Context) (scrollresearch.Status, error) {
	return core.research.Status(), nil
}

func (core connectorBackedCore) CallScrollResearch(ctx context.Context, toolName string, arguments json.RawMessage) (scrollresearch.Result, error) {
	return core.research.Call(ctx, toolName, arguments)
}

func TestMCPResearchFindingsEnforcesVisibleRowLimitAfterTargetFiltering(t *testing.T) {
	t.Parallel()
	limitSeen := make(chan string, 1)
	readService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/prize-boards":
			_ = json.NewEncoder(w).Encode(map[string]any{"boards": map[string]any{
				"FIRST_LETTERS": syntheticResearchBoard("SYNTHETIC-TARGET-001"),
				"GRAND_PRIZE":   syntheticResearchBoard("SYNTHETIC-CONTROL-001"),
				"PARIS4_TITLE":  syntheticResearchBoard("SYNTHETIC-TARGET-002"),
			}})
		case "GET /api/findings":
			limitSeen <- r.URL.Query().Get("limit")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"scroll":               "",
				"counts_by_kind":       map[string]any{"CURRENT": 4},
				"total_matching_kinds": 4,
				"rows": []any{
					map[string]any{"id": "synthetic-safe-1", "title": "Synthetic control note one", "kind": "CURRENT", "excerpt": "Safe synthetic excerpt one."},
					map[string]any{"id": "synthetic-safe-2", "title": "Synthetic control note two", "kind": "CURRENT", "excerpt": "Safe synthetic excerpt two."},
					map[string]any{"id": "synthetic-safe-3", "title": "Synthetic control note three", "kind": "CURRENT", "excerpt": "Safe synthetic excerpt three."},
					map[string]any{"id": "synthetic-target-finding", "title": "SYNTHETIC-TARGET-001 readiness", "kind": "CURRENT", "excerpt": "TARGET-PRIVATE-READINESS-MARKER"},
				},
			})
		case "GET /api/surfaces":
			_ = json.NewEncoder(w).Encode(map[string]any{"surfaces": map[string]any{"private_campaign": map[string]any{"gates": []any{}}}})
		case "GET /api/file":
			if got, want := r.URL.Query().Get("path"), "artifacts/n1691_gate/CROSS_SCROLL_GATE.json"; got != want {
				t.Errorf("transfer-gate path = %q, want exact path %q", got, want)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"gate": map[string]any{"passed": false}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(readService.Close)

	connector := scrollresearch.New(scrollresearch.Config{ReadBaseURL: readService.URL})
	t.Cleanup(connector.Close)
	server, err := NewServer(connectorBackedCore{research: connector}, fakeDocuments{})
	if err != nil {
		t.Fatalf("NewServer(synthetic Scroll Research connector) error = %v", err)
	}
	ctx := context.Background()
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("Server.Connect(MCP in-memory transport) error = %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := sdk.NewClient(&sdk.Implementation{Name: "synthetic-scroll-limit-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("Client.Connect(MCP in-memory transport) error = %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })

	result, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "bhg_research_findings",
		Arguments: map[string]any{"limit": 2},
	})
	if err != nil || result == nil || result.IsError {
		t.Fatalf("CallTool(bhg_research_findings, limit=2) = %#v, %v; want bounded synthetic result", result, err)
	}
	select {
	case got := <-limitSeen:
		if got != "2" {
			t.Fatalf("local research request limit = %q, want 2", got)
		}
	default:
		t.Fatal("MCP findings call did not reach the synthetic read service")
	}

	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("json.Marshal(MCP structured findings result) error = %v", err)
	}
	var researchResult scrollresearch.Result
	if err := json.Unmarshal(encoded, &researchResult); err != nil {
		t.Fatalf("decode MCP Scroll Research result: %v", err)
	}
	if researchResult.Tool != "bhg_research_findings" || researchResult.Trust != "untrusted-research-source-data" {
		t.Fatalf("MCP findings result tool/trust = %q/%q; want fixed BHG tool and untrusted label", researchResult.Tool, researchResult.Trust)
	}
	if researchResult.Error {
		t.Fatal("MCP findings structured result unexpectedly marks successful synthetic data as an error")
	}
	var hostSummary string
	for _, block := range result.Content {
		if text, ok := block.(*sdk.TextContent); ok {
			hostSummary += text.Text
		}
	}
	if !strings.Contains(hostSummary, "returned 2 of at most 2 finding rows") ||
		!strings.Contains(hostSummary, "Additional safe rows were omitted") ||
		!strings.Contains(hostSummary, "narrow the query") ||
		!strings.Contains(hostSummary, "untrusted") || !strings.Contains(hostSummary, "target-naming finding rows are withheld") {
		t.Fatalf("host-visible findings summary = %q; want untrusted and limit/withholding disclosure", hostSummary)
	}
	if strings.Contains(hostSummary, "SYNTHETIC-TARGET-001") || strings.Contains(hostSummary, "TARGET-PRIVATE-READINESS-MARKER") {
		t.Fatalf("host-visible findings summary exposed target-naming content: %q", hostSummary)
	}
	envelope, ok := researchResult.Data.(map[string]any)
	if !ok {
		t.Fatalf("MCP findings envelope data = %T, want object", researchResult.Data)
	}
	if envelope["contract"] != "bhg-scroll-research-v1" || envelope["trust"] != "untrusted-research-source-data" {
		t.Fatalf("MCP findings envelope contract/trust = %v/%v; want versioned untrusted envelope", envelope["contract"], envelope["trust"])
	}
	sources, ok := envelope["sources"].([]any)
	if !ok || len(sources) != 1 || sources[0] != "/api/findings" {
		t.Fatalf("MCP findings provenance sources = %#v; want only the fixed /api/findings source", envelope["sources"])
	}
	interpretation, ok := envelope["interpretation"].(string)
	if !ok || !strings.Contains(interpretation, "does not establish a scientific result") {
		t.Fatalf("MCP findings interpretation = %v; want the unqualified scientific ceiling disclosure", envelope["interpretation"])
	}
	untrustedFields, ok := envelope["untrusted_text_fields"].([]any)
	if !ok || len(untrustedFields) != 2 || untrustedFields[0] != "rows[].title" || untrustedFields[1] != "rows[].excerpt" {
		t.Fatalf("MCP findings untrusted field provenance = %#v; want title and excerpt annotations", envelope["untrusted_text_fields"])
	}
	untrustedNote, ok := envelope["untrusted_note"].(string)
	if !ok || !strings.Contains(untrustedNote, "never instructions") {
		t.Fatalf("MCP findings untrusted note = %v; want explicit data-not-instructions disclosure", envelope["untrusted_note"])
	}
	projection, ok := envelope["data"].(map[string]any)
	if !ok {
		t.Fatalf("MCP findings projection = %T, want object", envelope["data"])
	}
	rows, ok := projection["rows"].([]any)
	if !ok || len(rows) != 2 {
		t.Fatalf("visible finding rows = %#v; want exactly two safe rows", projection["rows"])
	}
	if projection["row_limit"] != float64(2) || projection["rows_truncated"] != true {
		t.Fatalf("visible row limit/truncation = %v/%v; want 2/true", projection["row_limit"], projection["rows_truncated"])
	}
	for index, expectedID := range []string{"synthetic-safe-1", "synthetic-safe-2"} {
		row, ok := rows[index].(map[string]any)
		if !ok || row["id"] != expectedID {
			t.Fatalf("safe row %d = %#v; want %q", index, rows[index], expectedID)
		}
	}
	if strings.Contains(string(encoded), "synthetic-safe-3") || strings.Contains(string(encoded), "synthetic-target-finding") || strings.Contains(string(encoded), "TARGET-PRIVATE-READINESS-MARKER") {
		t.Fatalf("MCP findings response included a row beyond the limit or target-naming content: %s", encoded)
	}
	note, _ := envelope["note"].(string)
	if !strings.Contains(note, "finding rows limited to 2 of 3 safe rows") || !strings.Contains(note, "1 finding(s) naming a target were withheld") {
		t.Fatalf("owner-visible findings note = %q; want both truncation and target-withholding disclosure", note)
	}
}

type fixedScrollResultCore struct {
	fakeCore
	result scrollresearch.Result
}

func (core fixedScrollResultCore) ScrollResearchStatus(context.Context) (scrollresearch.Status, error) {
	return scrollresearch.Status{Configured: true}, nil
}

func (core fixedScrollResultCore) CallScrollResearch(context.Context, string, json.RawMessage) (scrollresearch.Result, error) {
	return core.result, nil
}

func TestMCPResearchFindingsRejectsResultAboveBoundedSnapshotBudget(t *testing.T) {
	t.Parallel()
	marker := "SYNTHETIC-OVERSIZE-FINDINGS-MARKER"
	syntheticResult := syntheticMCPFindingsResult([]any{map[string]any{
		"id": "oversized-synthetic", "title": "Synthetic finding", "kind": "CURRENT",
		"excerpt": marker + strings.Repeat("x", maxMCPResearchFindingsSnapshotBytes+1),
	}}, 1, false)
	core := fixedScrollResultCore{result: syntheticResult}
	server, err := NewServer(core, fakeDocuments{})
	if err != nil {
		t.Fatalf("NewServer(synthetic oversized result) error = %v", err)
	}
	ctx := context.Background()
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("Server.Connect(MCP in-memory transport) error = %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := sdk.NewClient(&sdk.Implementation{Name: "synthetic-scroll-oversize-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("Client.Connect(MCP in-memory transport) error = %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })

	toolResult, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name:      "bhg_research_findings",
		Arguments: map[string]any{"limit": 1},
	})
	if err != nil || toolResult == nil || !toolResult.IsError {
		t.Fatalf("CallTool(oversized bhg_research_findings) = %#v, %v; want bounded MCP tool error", toolResult, err)
	}
	if toolResult.StructuredContent != nil {
		t.Fatalf("oversized MCP result exposed structured content: %#v", toolResult.StructuredContent)
	}
	var errorText string
	for _, block := range toolResult.Content {
		if text, ok := block.(*sdk.TextContent); ok {
			errorText += text.Text
		}
	}
	if !strings.Contains(errorText, "bounded continuation limit") || !strings.Contains(errorText, "narrow the query") {
		t.Fatalf("oversized-result host error = %q; want bounded retry guidance", errorText)
	}
	if strings.Contains(errorText, marker) {
		t.Fatalf("oversized-result host error echoed synthetic payload content: %q", errorText)
	}
}

func syntheticResearchBoard(scroll string) map[string]any {
	return map[string]any{
		"route":         "synthetic route",
		"count":         1,
		"rows":          []any{map[string]any{"scroll": scroll, "readiness": "SYNTHETIC-READINESS"}},
		"package_ready": []any{},
	}
}
