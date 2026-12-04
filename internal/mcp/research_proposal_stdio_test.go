package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type stdioProposalCatalog struct {
	result      scrollresearch.Result
	calls       int
	blockCall   int
	blockedCall chan struct{}
	releaseCall chan struct{}
	blockOnce   sync.Once
	releaseOnce sync.Once
}

func (c *stdioProposalCatalog) Call(_ context.Context, tool string, _ json.RawMessage) (scrollresearch.Result, error) {
	c.calls++
	if c.blockCall > 0 && c.calls == c.blockCall {
		c.blockOnce.Do(func() { close(c.blockedCall) })
		<-c.releaseCall
	}
	if tool != "bhg_research_actions" {
		return scrollresearch.Result{}, scrollresearch.ErrInvalidTool
	}
	return c.result, nil
}

func TestMCPStdioSyntheticResearchDiscoveryReadProposalAndRevocation(t *testing.T) {
	tests := []struct {
		name             string
		revoke           bool
		revokeDuringRead bool
		mutateCatalog    bool
		wantError        bool
		wantStatus       string
	}{
		{name: "approved proposal read once", wantStatus: "consumed"},
		{name: "revoked proposal stays blocked", revoke: true, wantError: true, wantStatus: "revoked"},
		{name: "revocation during catalog recheck denies late proposal and replay", revokeDuringRead: true, wantError: true, wantStatus: "revoked"},
		{name: "changed catalog blocks release", mutateCatalog: true, wantError: true, wantStatus: "stale"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			catalog := stdioSyntheticResearchCatalog()
			store := authority.NewMCPResearchProposalStore()
			proposalAPI, err := api.NewMCPResearchProposalAPI(store, catalog, syntheticProposalOwnerGate)
			if err != nil {
				t.Fatalf("NewMCPResearchProposalAPI() error = %v, want synthetic owner-review queue", err)
			}
			mux := http.NewServeMux()
			if err := proposalAPI.Register(mux); err != nil {
				t.Fatalf("MCPResearchProposalAPI.Register() error = %v, want proposal routes", err)
			}
			planCalls := 0
			mux.HandleFunc("POST /api/v1/research/tools/bhg_research_actions", func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("research action route method = %s, want POST", r.Method)
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				_ = json.NewEncoder(w).Encode(catalog.result)
			})
			mux.HandleFunc("POST /api/v1/research/tools/bhg_research_plan", func(w http.ResponseWriter, _ *http.Request) {
				planCalls++
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				_ = json.NewEncoder(w).Encode(scrollresearch.Result{Tool: "bhg_research_plan", Trust: "untrusted-research-source-data", Data: map[string]any{"dry_run": true}})
			})
			coreServer := httptest.NewServer(mux)
			t.Cleanup(coreServer.Close)
			parsedURL, err := url.Parse(coreServer.URL)
			if err != nil {
				t.Fatalf("url.Parse(%q) error = %v, want local synthetic API", coreServer.URL, err)
			}
			core, err := NewCoreAPI(parsedURL.Host)
			if err != nil {
				t.Fatalf("NewCoreAPI(%q) error = %v, want fixed loopback API client", parsedURL.Host, err)
			}
			t.Cleanup(core.Close)

			serverInput, clientOutput := io.Pipe()
			clientInput, serverOutput := io.Pipe()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			serveDone := make(chan error, 1)
			go func() {
				serveDone <- Serve(ctx, core, proposalTestDocuments{}, serverInput, serverOutput)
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
				t.Fatalf("Client.Connect(stdio) error = %v, want synthetic BHG MCP connection", err)
			}
			t.Cleanup(func() { _ = clientSession.Close() })
			listed, err := clientSession.ListTools(ctx, nil)
			if err != nil {
				t.Fatalf("ClientSession.ListTools(stdio) error = %v, want BHG action discovery tool", err)
			}
			if !hasMCPTool(listed.Tools, "bhg_research_actions") || !hasMCPTool(listed.Tools, "bhg_request_research_proposal") || !hasMCPTool(listed.Tools, "bhg_read_research_proposal") {
				t.Fatalf("ClientSession.ListTools(stdio) omitted discovery/proposal/read tools: %v", mcpToolNames(listed.Tools))
			}

			discovery, err := clientSession.CallTool(ctx, &sdk.CallToolParams{Name: "bhg_research_actions"})
			if err != nil || discovery == nil || discovery.IsError {
				t.Fatalf("CallTool(bhg_research_actions) = %#v, %v; want current synthetic action catalog", discovery, err)
			}
			discoveredJSON, err := json.Marshal(discovery.StructuredContent)
			if err != nil || !strings.Contains(string(discoveredJSON), "untrusted-research-source-data") || !strings.Contains(string(discoveredJSON), "catalog_sha256") {
				t.Fatalf("bhg_research_actions response = %s, %v; want untrusted catalog and exact digest", discoveredJSON, err)
			}
			catalogDigest := stdioCatalogDigest(t, catalog.result.Data)
			if !strings.Contains(string(discoveredJSON), catalogDigest) {
				t.Fatalf("bhg_research_actions response = %s, want catalog digest %s", discoveredJSON, catalogDigest)
			}

			requestResult, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
				Name: "bhg_request_research_proposal",
				Arguments: map[string]any{
					"action": "acquire.dry_run", "params": map[string]any{"scroll": "SYNTHETIC-CONTROL-001"},
					"purpose": "Review synthetic Scroll Research plan", "catalog_sha256": catalogDigest,
				},
			})
			if err != nil || requestResult == nil || requestResult.IsError {
				t.Fatalf("CallTool(bhg_request_research_proposal) = %#v, %v; want pending owner-review request", requestResult, err)
			}
			requestJSON, err := json.Marshal(requestResult.StructuredContent)
			if err != nil || !strings.Contains(string(requestJSON), `"status":"pending"`) || !strings.Contains(string(requestJSON), catalogDigest) {
				t.Fatalf("research proposal request = %s, %v; want pending exact catalog-bound metadata", requestJSON, err)
			}
			var proposal authority.MCPResearchProposal
			if err := json.Unmarshal(requestJSON, &proposal); err != nil {
				t.Fatalf("decode pending proposal: %v", err)
			}
			if proposal.ID == "" || proposal.Principal != "bhg-stdio-test test" || proposal.PrincipalVerified || proposal.Action != "acquire.dry_run" || proposal.Parameters != `{"scroll":"SYNTHETIC-CONTROL-001"}` {
				t.Fatalf("pending MCP proposal = %+v, want exact synthetic action and self-reported host", proposal)
			}

			ownerClient := &http.Client{Timeout: time.Second}
			ownerDecision := func(decision string) *http.Response {
				body, _ := json.Marshal(map[string]string{"decision": decision})
				request, _ := http.NewRequestWithContext(ctx, http.MethodPost, coreServer.URL+"/api/v1/mcp/research-proposals/"+proposal.ID+"/decision", strings.NewReader(string(body)))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("X-Synthetic-Owner", "verified")
				response, requestErr := ownerClient.Do(request)
				if requestErr != nil {
					t.Fatalf("owner decision %q request error = %v", decision, requestErr)
				}
				return response
			}
			approvedResponse := ownerDecision("approve")
			if approvedResponse.StatusCode != http.StatusOK {
				data, _ := io.ReadAll(approvedResponse.Body)
				_ = approvedResponse.Body.Close()
				t.Fatalf("owner approve response = %d %s, want 200", approvedResponse.StatusCode, data)
			}
			_ = approvedResponse.Body.Close()
			if test.revoke {
				revokedResponse := ownerDecision("revoke")
				if revokedResponse.StatusCode != http.StatusOK {
					data, _ := io.ReadAll(revokedResponse.Body)
					_ = revokedResponse.Body.Close()
					t.Fatalf("owner revoke response = %d %s, want 200", revokedResponse.StatusCode, data)
				}
				_ = revokedResponse.Body.Close()
			}
			if test.mutateCatalog {
				catalog.result.Data = map[string]any{"contract": "bhg-scroll-research-v1", "data": []any{
					map[string]any{"action": "acquire.dry_run", "changes": "changed synthetic action", "dry_run": true},
					map[string]any{"action": "inspect.dry_run", "changes": "synthetic inspection", "dry_run": true},
				}}
			}

			readParams := &sdk.CallToolParams{
				Name: "bhg_read_research_proposal", Arguments: map[string]any{"request_id": proposal.ID},
			}
			var read *sdk.CallToolResult
			var readErr error
			if test.revokeDuringRead {
				catalog.blockCall = 3 // create, approve, then the in-flight consume catalog recheck.
				catalog.blockedCall = make(chan struct{})
				catalog.releaseCall = make(chan struct{})
				t.Cleanup(func() { catalog.releaseOnce.Do(func() { close(catalog.releaseCall) }) })
				type readOutcome struct {
					result *sdk.CallToolResult
					err    error
				}
				readDone := make(chan readOutcome, 1)
				go func() {
					result, err := clientSession.CallTool(ctx, readParams)
					readDone <- readOutcome{result: result, err: err}
				}()
				select {
				case <-catalog.blockedCall:
				case <-time.After(2 * time.Second):
					t.Fatal("consume did not pause in the synthetic current-catalog recheck")
				}
				revokedResponse := ownerDecision("revoke")
				if revokedResponse.StatusCode != http.StatusOK {
					data, _ := io.ReadAll(revokedResponse.Body)
					_ = revokedResponse.Body.Close()
					t.Fatalf("owner revoke during delayed consume response = %d %s, want 200", revokedResponse.StatusCode, data)
				}
				var revokedBody struct {
					Request authority.MCPResearchProposal `json:"request"`
				}
				if err := json.NewDecoder(revokedResponse.Body).Decode(&revokedBody); err != nil {
					_ = revokedResponse.Body.Close()
					t.Fatalf("decode owner revoke response: %v", err)
				}
				_ = revokedResponse.Body.Close()
				if revokedBody.Request.Status != "revoked" || revokedBody.Request.RevokedAt == nil || revokedBody.Request.ConsumedAt != nil {
					t.Fatalf("owner revoke response = %+v; want revoked before any consume receipt", revokedBody.Request)
				}
				catalog.releaseOnce.Do(func() { close(catalog.releaseCall) })
				select {
				case outcome := <-readDone:
					read, readErr = outcome.result, outcome.err
				case <-time.After(2 * time.Second):
					t.Fatal("delayed consume did not return after catalog recheck resumed")
				}
			} else {
				read, readErr = clientSession.CallTool(ctx, readParams)
			}
			if test.wantError {
				if readErr == nil && (read == nil || !read.IsError) {
					t.Fatalf("CallTool(bhg_read_research_proposal, %s) = %#v, nil; want revoked/stale denial", test.name, read)
				}
			} else {
				if readErr != nil || read == nil || read.IsError {
					t.Fatalf("CallTool(bhg_read_research_proposal) = %#v, %v; want one exact approved proposal read", read, readErr)
				}
				readJSON, err := json.Marshal(read.StructuredContent)
				if err != nil || !strings.Contains(string(readJSON), `"status":"consumed"`) || !strings.Contains(string(readJSON), proposal.ProposalSHA256) {
					t.Fatalf("read research proposal = %s, %v; want consumed exact proposal receipt", readJSON, err)
				}
			}
			if test.revokeDuringRead {
				if read != nil {
					encoded, err := json.Marshal(read)
					if err != nil {
						t.Fatalf("json.Marshal(late consume denial) error = %v", err)
					}
					for _, marker := range []string{"SYNTHETIC-CONTROL-001", proposal.ProposalSHA256, `"status":"consumed"`} {
						if strings.Contains(string(encoded), marker) {
							t.Fatalf("late consume denial retained proposal marker %q: %s", marker, encoded)
						}
					}
				}
				replay, replayErr := clientSession.CallTool(ctx, readParams)
				if replayErr == nil && (replay == nil || !replay.IsError) {
					t.Fatalf("replayed CallTool(bhg_read_research_proposal) = %#v, nil; want revoked denial", replay)
				}
				if replay != nil {
					encoded, err := json.Marshal(replay)
					if err != nil {
						t.Fatalf("json.Marshal(replay denial) error = %v", err)
					}
					for _, marker := range []string{"SYNTHETIC-CONTROL-001", proposal.ProposalSHA256, `"status":"consumed"`} {
						if strings.Contains(string(encoded), marker) {
							t.Fatalf("replay denial retained proposal marker %q: %s", marker, encoded)
						}
					}
				}
			}
			if planCalls != 0 {
				t.Errorf("research planning calls during owner review lifecycle = %d, want 0; proposal must remain inert", planCalls)
			}
			wantCatalogCalls := 3
			if test.revokeDuringRead {
				wantCatalogCalls = 4 // one exact replay is rechecked, then denied by the terminal store state.
			}
			if test.mutateCatalog {
				wantCatalogCalls = 3
			}
			if catalog.calls != wantCatalogCalls {
				t.Errorf("current catalog rechecks across proposal path = %d, want %d", catalog.calls, wantCatalogCalls)
			}
			stored := store.List()
			if len(stored) != 1 || stored[0].Status != test.wantStatus {
				t.Errorf("proposal queue after %s = %+v, want status %q", test.name, stored, test.wantStatus)
			}

			_ = clientSession.Close()
			cancel()
			_ = serverInput.Close()
			_ = clientOutput.Close()
			_ = clientInput.Close()
			_ = serverOutput.Close()
			select {
			case serveErr := <-serveDone:
				if serveErr != nil && serveErr != context.Canceled && serveErr != io.ErrClosedPipe {
					t.Errorf("Serve(stdio) returned %v, want clean or cancelled shutdown", serveErr)
				}
			case <-time.After(time.Second):
				t.Error("Serve(stdio) did not stop after synthetic proposal flow")
			}
		})
	}
}

type proposalTestDocuments struct{}

func (proposalTestDocuments) ReadDocument(context.Context, string) (ProjectDocument, error) {
	return ProjectDocument{Document: "build_status", Path: "docs/BUILD-STATUS.md", SHA256: strings.Repeat("a", 64), Bytes: 9, Text: "synthetic", Trust: "untrusted synthetic project text"}, nil
}

func stdioSyntheticResearchCatalog() *stdioProposalCatalog {
	return &stdioProposalCatalog{result: scrollresearch.Result{
		Tool: "bhg_research_actions", Trust: "untrusted-research-source-data",
		Data: map[string]any{"contract": "bhg-scroll-research-v1", "trust": "untrusted-research-source-data", "data": []any{
			map[string]any{"action": "acquire.dry_run", "changes": "synthetic changes", "dry_run": true},
			map[string]any{"action": "inspect.dry_run", "changes": "synthetic inspection", "dry_run": true},
		}},
	}}
}

func stdioCatalogDigest(t *testing.T, data any) string {
	t.Helper()
	envelope, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("synthetic catalog data = %T, want map", data)
	}
	actions, ok := envelope["data"].([]any)
	if !ok {
		t.Fatalf("synthetic catalog actions = %T, want []any", envelope["data"])
	}
	encoded, err := json.Marshal(actions)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic action list) error = %v", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func syntheticProposalOwnerGate(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Synthetic-Owner") != "verified" {
			http.Error(w, "synthetic owner gate denied", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func hasMCPTool(tools []*sdk.Tool, name string) bool {
	for _, tool := range tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

func mcpToolNames(tools []*sdk.Tool) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}
