package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type sdkFrameBudgetCore struct {
	fakeCore
	bytes int
}

func (core sdkFrameBudgetCore) CallScrollResearch(_ context.Context, name string, _ json.RawMessage) (scrollresearch.Result, error) {
	return scrollresearch.Result{
		Tool: name, Trust: "untrusted-research-source-data",
		Data: map[string]any{"synthetic_excerpt": "SYNTHETIC_FRAME_MARKER" + strings.Repeat("x", core.bytes)},
	}, nil
}

func TestMCPStdioSDKClientRejectsDoubleEncodedLargeResultWithinFrame(t *testing.T) {
	client := newMCPStdioTestClient(t, sdkFrameBudgetCore{bytes: 600_000}, "synthetic-capped-host", "1.0")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	listed, err := client.ListTools(ctx, nil)
	if err != nil || !hasMCPTool(listed.Tools, "bhg_research_overview") {
		t.Fatalf("official SDK tools/list = %#v, %v; want BHG research overview", listed, err)
	}
	result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_research_overview"})
	if err != nil || result == nil || !result.IsError {
		t.Fatalf("capped SDK tools/call = %#v, %v; want bounded tool error, not a transport failure", result, err)
	}
	if result.StructuredContent != nil {
		t.Fatalf("oversized result exposed structured content: %#v", result.StructuredContent)
	}
	var message string
	for _, content := range result.Content {
		if block, ok := content.(*sdk.TextContent); ok {
			message += block.Text
		}
	}
	if !strings.Contains(message, "safe MCP frame budget") || strings.Contains(message, "SYNTHETIC_FRAME_MARKER") {
		t.Fatalf("bounded host error = %q; want retry guidance without the oversized source text", message)
	}
	status, err := client.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_status"})
	if err != nil || status == nil || status.IsError {
		t.Fatalf("status after oversized denial = %#v, %v; want same SDK session usable", status, err)
	}
}

func TestMCPStdioSDKClientReceivesBoundedStructuredResultAndLargeFindingsPage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ordinary := newMCPStdioTestClient(t, sdkFrameBudgetCore{bytes: 220_000}, "synthetic-bounded-host", "1.0")
	result, err := ordinary.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_research_overview"})
	if err != nil || result == nil || result.IsError {
		t.Fatalf("bounded structured result over capped stdio = %#v, %v", result, err)
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil || !strings.Contains(string(encoded), "SYNTHETIC_FRAME_MARKER") {
		t.Fatalf("bounded result lost its synthetic content: %v", err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("bounded result text fallback count = %d, want one SDK compatibility block", len(result.Content))
	}
	if fallback, ok := result.Content[0].(*sdk.TextContent); !ok || !strings.Contains(fallback.Text, "SYNTHETIC_FRAME_MARKER") {
		t.Fatalf("bounded result lost its SDK text fallback: %#v", result.Content[0])
	}

	largeRow := strings.Repeat("x", 500_000)
	core := &pagedFindingsCore{result: syntheticMCPFindingsResult([]any{
		map[string]any{"id": "safe-large-1", "title": "Synthetic first", "kind": "CURRENT", "excerpt": largeRow},
		map[string]any{"id": "safe-large-2", "title": "Synthetic second", "kind": "CURRENT", "excerpt": largeRow},
	}, 2, true)}
	findingsClient := newMCPStdioTestClient(t, core, "synthetic-bounded-findings-host", "1.0")
	first, err := findingsClient.CallTool(ctx, &sdk.CallToolParams{
		Name: "bhg_research_findings", Arguments: map[string]any{"limit": 2, "page_size": 1},
	})
	if err != nil || first == nil || first.IsError {
		t.Fatalf("large findings page over capped stdio = %#v, %v", first, err)
	}
	_, receipt, cursor := researchFindingsPageData(t, decodeResearchFindingsResult(t, first))
	if cursor == "" || receipt["source_rows_truncated"] != true || receipt["rows_remaining_in_snapshot"] != float64(1) {
		t.Fatalf("large findings page receipt = %#v; want continuation and source truncation", receipt)
	}
	if len(first.Content) != 1 {
		t.Fatalf("large findings summary block count = %d, want one host-visible receipt", len(first.Content))
	}
	if summary, ok := first.Content[0].(*sdk.TextContent); !ok ||
		!strings.Contains(summary.Text, "Additional rows from this fixed bounded result snapshot") ||
		!strings.Contains(summary.Text, "Additional safe rows were omitted") {
		t.Fatalf("large findings host summary = %#v; want cursor and source-truncation guidance", first.Content[0])
	}
	core.mu.Lock()
	calls := core.calls
	core.mu.Unlock()
	if calls != 1 {
		t.Fatalf("large findings page fetched source %d times, want one", calls)
	}
}

type sdkHostJourneyCore struct {
	fakeCore
	mu              sync.Mutex
	now             time.Time
	item            ContinuityItem
	request         authority.MCPAccessRequest
	sourceRevision  uint64
	sourceReadCalls int
	findingsCalls   int
}

func newSDKHostJourneyCore() *sdkHostJourneyCore {
	return &sdkHostJourneyCore{
		now:            time.Now().UTC(),
		sourceRevision: 1,
		item: ContinuityItem{ItemID: "ctx_sdk_host_synthetic", Kind: "note", Version: agentcontext.ContinuityVersion{
			Number: 3, Title: "Synthetic host review", Body: "SYNTHETIC_EXACT_CONSENTED_ITEM",
		}},
	}
}

func (core *sdkHostJourneyCore) RequestContinuityAccess(_ context.Context, itemID, purpose, principal string) (authority.MCPAccessRequest, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.request.ID != "" || itemID != core.item.ItemID || purpose != "Review one synthetic item" || principal != "synthetic-sdk-host 1.0" {
		return authority.MCPAccessRequest{}, errors.New("synthetic request binding failed")
	}
	itemJSON, err := json.Marshal(core.item)
	if err != nil {
		return authority.MCPAccessRequest{}, err
	}
	digest := sha256.Sum256(itemJSON)
	core.request = authority.MCPAccessRequest{
		ID: "mcpaccess_0123456789abcdef0123456789abcdef", Tool: "bhg_read_continuity_item",
		ItemID: itemID, Purpose: purpose, Principal: principal, Status: "pending",
		SourceSessionID: "continuity_sdk_synthetic", SourceRevision: core.sourceRevision,
		SourceVersion: core.item.Version.Number, ArgumentsSHA256: digestContinuityAccessArguments(itemID, purpose),
		ContentSHA256: hex.EncodeToString(digest[:]), ExpiresAt: core.now.Add(5 * time.Minute),
	}
	return core.request, nil
}

func (core *sdkHostJourneyCore) approve() {
	core.mu.Lock()
	defer core.mu.Unlock()
	core.request.Status = "approved"
	approvedAt := core.now
	core.request.ApprovedAt = &approvedAt
}

func (core *sdkHostJourneyCore) ReadContinuityItem(_ context.Context, requestID, principal string) (ContinuityRead, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.request.ID != requestID || core.request.Principal != principal || core.request.Status != "approved" ||
		!core.now.Before(core.request.ExpiresAt) || core.sourceRevision != core.request.SourceRevision {
		return ContinuityRead{}, errors.New("synthetic consent expired, was consumed, or source changed")
	}
	core.sourceReadCalls++
	core.request.Status = "consumed"
	consumedAt := core.now
	core.request.ConsumedAt = &consumedAt
	return ContinuityRead{Request: core.request, Item: core.item}, nil
}

func (core *sdkHostJourneyCore) CallScrollResearch(_ context.Context, name string, _ json.RawMessage) (scrollresearch.Result, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	if name != "bhg_research_findings" {
		return scrollresearch.Result{}, errors.New("unexpected synthetic research tool")
	}
	core.findingsCalls++
	return syntheticMCPFindingsResult([]any{
		map[string]any{"id": "safe-1", "title": "Synthetic first", "kind": "CURRENT", "excerpt": "Synthetic safe text one."},
		map[string]any{"id": "safe-2", "title": "Synthetic second", "kind": "CURRENT", "excerpt": "Synthetic safe text two."},
	}, 2, true), nil
}

func TestMCPStdioSDKHostJourneyKeepsConsentAndSourceReadBounded(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		invalidate func(*sdkHostJourneyCore)
	}{
		{name: "approved exact read"},
		{name: "expired consent", invalidate: func(core *sdkHostJourneyCore) { core.now = core.now.Add(6 * time.Minute) }},
		{name: "changed source revision", invalidate: func(core *sdkHostJourneyCore) { core.sourceRevision++ }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			core := newSDKHostJourneyCore()
			client := newMCPStdioTestClient(t, core, "synthetic-sdk-host", "1.0")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			listed, err := client.ListTools(ctx, nil)
			if err != nil || !hasMCPTool(listed.Tools, "bhg_request_continuity_item_access") ||
				!hasMCPTool(listed.Tools, "bhg_read_continuity_item") || !hasMCPTool(listed.Tools, "bhg_research_findings") ||
				hasMCPTool(listed.Tools, "bhg_execute_action") || hasMCPTool(listed.Tools, "bhg_research_submit") {
				t.Fatalf("official SDK discovered unexpected BHG tool scope: %v, %v", mcpToolNames(listed.Tools), err)
			}
			pending, err := client.CallTool(ctx, &sdk.CallToolParams{
				Name:      "bhg_request_continuity_item_access",
				Arguments: map[string]any{"item_id": core.item.ItemID, "purpose": "Review one synthetic item"},
			})
			if err != nil || pending == nil || pending.IsError {
				t.Fatalf("SDK pending access request = %#v, %v", pending, err)
			}
			pendingJSON, err := json.Marshal(pending)
			if err != nil || strings.Contains(string(pendingJSON), core.item.Version.Body) {
				t.Fatalf("pending request exposed private text: %v", err)
			}
			core.approve() // Synthetic owner decision; no host self-approval tool exists.
			if scenario.invalidate != nil {
				core.mu.Lock()
				scenario.invalidate(core)
				core.mu.Unlock()
			}
			read, readErr := client.CallTool(ctx, &sdk.CallToolParams{
				Name: "bhg_read_continuity_item", Arguments: map[string]any{"request_id": core.request.ID},
			})
			core.mu.Lock()
			reads := core.sourceReadCalls
			findingsCallsOnRead := core.findingsCalls
			core.mu.Unlock()
			if scenario.invalidate != nil {
				if readErr == nil && (read == nil || !read.IsError) {
					t.Fatalf("stale or expired tools/call = %#v, %v; want denial", read, readErr)
				}
				encoded, _ := json.Marshal(read)
				if reads != 0 || findingsCallsOnRead != 0 || strings.Contains(string(encoded), core.item.Version.Body) {
					t.Fatalf("denied read dispatched %d source reads, %d research calls, or exposed private item: %s", reads, findingsCallsOnRead, encoded)
				}
				return
			}
			if readErr != nil || read == nil || read.IsError || reads != 1 {
				t.Fatalf("exact approved read = %#v, %v; source reads=%d, want one", read, readErr, reads)
			}
			encoded, err := json.Marshal(read.StructuredContent)
			if err != nil || !strings.Contains(string(encoded), core.item.Version.Body) || !strings.Contains(string(encoded), core.request.ContentSHA256) {
				t.Fatalf("approved read lost exact body/digest: %s, %v", encoded, err)
			}
			replay, replayErr := client.CallTool(ctx, &sdk.CallToolParams{
				Name: "bhg_read_continuity_item", Arguments: map[string]any{"request_id": core.request.ID},
			})
			if replayErr == nil && (replay == nil || !replay.IsError) {
				t.Fatalf("replayed one-use read = %#v, %v; want denial", replay, replayErr)
			}
			core.mu.Lock()
			replayReads := core.sourceReadCalls
			core.mu.Unlock()
			if replayReads != 1 {
				t.Fatalf("replayed read dispatched source again: %d", replayReads)
			}

			first, err := client.CallTool(ctx, &sdk.CallToolParams{
				Name: "bhg_research_findings", Arguments: map[string]any{"limit": 2, "page_size": 1},
			})
			if err != nil || first == nil || first.IsError {
				t.Fatalf("SDK findings first page = %#v, %v", first, err)
			}
			_, metadata, cursor := researchFindingsPageData(t, decodeResearchFindingsResult(t, first))
			if cursor == "" || metadata["source_rows_truncated"] != true || metadata["rows_remaining_in_snapshot"] != float64(1) {
				t.Fatalf("findings truncation receipt = %#v; want cursor and explicit omitted source rows", metadata)
			}
			second, err := client.CallTool(ctx, &sdk.CallToolParams{
				Name: "bhg_research_findings", Arguments: map[string]any{"limit": 2, "page_size": 1, "cursor": cursor},
			})
			if err != nil || second == nil || second.IsError {
				t.Fatalf("SDK findings continuation = %#v, %v", second, err)
			}
			ids, secondMetadata, next := researchFindingsPageData(t, decodeResearchFindingsResult(t, second))
			if len(ids) != 1 || ids[0] != "safe-2" || next != "" || secondMetadata["source_rows_truncated"] != true {
				t.Fatalf("findings continuation = %v/%v/%q; want second row and retained truncation receipt", ids, secondMetadata, next)
			}
			core.mu.Lock()
			findingsCalls := core.findingsCalls
			core.mu.Unlock()
			if findingsCalls != 1 {
				t.Fatalf("findings continuation fetched source %d times, want one bounded snapshot", findingsCalls)
			}
		})
	}
}
