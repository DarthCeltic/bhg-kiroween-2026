package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
)

type syntheticMCPResearchCatalog struct {
	result scrollresearch.Result
	err    error
	calls  int
}

func (c *syntheticMCPResearchCatalog) Call(_ context.Context, name string, _ json.RawMessage) (scrollresearch.Result, error) {
	c.calls++
	if name != "bhg_research_actions" {
		return scrollresearch.Result{}, fmt.Errorf("unexpected research tool %q", name)
	}
	return c.result, c.err
}

func TestMCPResearchProposalAPIRequestApprovalConsumeAndRevocation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		revoke     bool
		wantStatus int
		wantState  string
	}{
		{name: "approved proposal consumed once", wantStatus: http.StatusOK, wantState: "consumed"},
		{name: "revoked proposal denied", revoke: true, wantStatus: http.StatusConflict, wantState: "revoked"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			catalog := syntheticResearchCatalog()
			store := authority.NewMCPResearchProposalStore()
			api, err := NewMCPResearchProposalAPI(store, catalog, syntheticOwnerGate)
			if err != nil {
				t.Fatalf("NewMCPResearchProposalAPI() error = %v, want mounted synthetic owner gate", err)
			}
			mux := http.NewServeMux()
			if err := api.Register(mux); err != nil {
				t.Fatalf("MCPResearchProposalAPI.Register() error = %v, want fixed proposal routes", err)
			}

			created := proposalAPICall(t, mux, http.MethodPost, mcpResearchProposalRoute, proposalAPIRequest(catalog), false)
			if created.Code != http.StatusCreated {
				t.Fatalf("POST %s = %d %s, want 201 pending proposal", mcpResearchProposalRoute, created.Code, created.Body.String())
			}
			var createBody struct {
				Request authority.MCPResearchProposal `json:"request"`
			}
			if err := json.Unmarshal(created.Body.Bytes(), &createBody); err != nil {
				t.Fatalf("decode created MCP proposal: %v", err)
			}
			proposal := createBody.Request
			if proposal.Status != "pending" || proposal.PrincipalVerified || proposal.Action != "acquire.dry_run" ||
				proposal.Parameters != `{"scroll":"SYNTHETIC-CONTROL-001"}` || proposal.CatalogSHA256 != syntheticResearchCatalogDigest(t, catalog.result.Data) {
				t.Fatalf("created proposal = %+v, want exact synthetic action, current catalog, and unverified host", proposal)
			}
			if created.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("POST proposal Cache-Control = %q, want no-store", created.Header().Get("Cache-Control"))
			}

			list := proposalAPICall(t, mux, http.MethodGet, mcpResearchProposalRoute, nil, true)
			if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), proposal.ID) {
				t.Fatalf("GET %s = %d %s, want owner-visible exact request", mcpResearchProposalRoute, list.Code, list.Body.String())
			}
			if unauthenticated := proposalAPICall(t, mux, http.MethodGet, mcpResearchProposalRoute, nil, false); unauthenticated.Code != http.StatusForbidden {
				t.Errorf("GET %s without owner gate = %d, want 403", mcpResearchProposalRoute, unauthenticated.Code)
			}

			decision := map[string]string{"decision": "approve"}
			if test.revoke {
				decisionResponse := proposalAPICall(t, mux, http.MethodPost, mcpResearchProposalRoute+"/"+proposal.ID+"/decision", decision, true)
				if decisionResponse.Code != http.StatusOK {
					t.Fatalf("POST proposal approve = %d %s, want 200", decisionResponse.Code, decisionResponse.Body.String())
				}
				decision["decision"] = "revoke"
				decisionResponse = proposalAPICall(t, mux, http.MethodPost, mcpResearchProposalRoute+"/"+proposal.ID+"/decision", decision, true)
				if decisionResponse.Code != http.StatusOK {
					t.Fatalf("POST proposal revoke = %d %s, want 200", decisionResponse.Code, decisionResponse.Body.String())
				}
			} else {
				decisionResponse := proposalAPICall(t, mux, http.MethodPost, mcpResearchProposalRoute+"/"+proposal.ID+"/decision", decision, true)
				if decisionResponse.Code != http.StatusOK {
					t.Fatalf("POST proposal approve = %d %s, want 200", decisionResponse.Code, decisionResponse.Body.String())
				}
			}

			consume := proposalAPICall(t, mux, http.MethodPost, mcpResearchProposalRoute+"/"+proposal.ID+"/consume", map[string]string{"principal": proposal.Principal}, false)
			if consume.Code != test.wantStatus {
				t.Fatalf("POST proposal consume after %s = %d %s, want %d", test.name, consume.Code, consume.Body.String(), test.wantStatus)
			}
			stored := store.List()
			if len(stored) != 1 || stored[0].Status != test.wantState {
				t.Errorf("MCPResearchProposalStore.List() after %s = %+v, want state %q", test.name, stored, test.wantState)
			}
			if catalog.calls != 3 {
				t.Errorf("local action catalog calls across create, approve, consume = %d, want 3 current-catalog checks", catalog.calls)
			}
		})
	}
}

func TestMCPResearchProposalAPIFailsClosedOnCatalogDriftAndServiceFailure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		mutate     func(*syntheticMCPResearchCatalog)
		wantCreate int
	}{
		{name: "stale discovered catalog", wantCreate: http.StatusConflict},
		{name: "unavailable catalog", mutate: func(catalog *syntheticMCPResearchCatalog) { catalog.err = errors.New("synthetic service unavailable") }, wantCreate: http.StatusServiceUnavailable},
		{name: "wrong response tool", mutate: func(catalog *syntheticMCPResearchCatalog) { catalog.result.Tool = "bhg_research_findings" }, wantCreate: http.StatusServiceUnavailable},
		{name: "action absent from catalog", mutate: func(catalog *syntheticMCPResearchCatalog) {
			catalog.result.Data = map[string]any{"data": []any{map[string]any{"action": "other.dry_run"}}}
		}, wantCreate: http.StatusConflict},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			catalog := syntheticResearchCatalog()
			request := proposalAPIRequest(catalog)
			if test.name == "stale discovered catalog" {
				request["catalog_sha256"] = strings.Repeat("f", 64)
			}
			if test.mutate != nil {
				test.mutate(catalog)
			}
			store := authority.NewMCPResearchProposalStore()
			api, err := NewMCPResearchProposalAPI(store, catalog, syntheticOwnerGate)
			if err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			if err := api.Register(mux); err != nil {
				t.Fatal(err)
			}
			response := proposalAPICall(t, mux, http.MethodPost, mcpResearchProposalRoute, request, false)
			if response.Code != test.wantCreate {
				t.Fatalf("POST proposal for %s = %d %s, want %d", test.name, response.Code, response.Body.String(), test.wantCreate)
			}
			if got := len(store.List()); got != 0 {
				t.Errorf("MCPResearchProposalStore.List() after %s = %d, want no proposal", test.name, got)
			}
		})
	}
}

func TestMCPResearchProposalAPIRequiresOwnerGateDependency(t *testing.T) {
	t.Parallel()
	if _, err := NewMCPResearchProposalAPI(authority.NewMCPResearchProposalStore(), syntheticResearchCatalog(), nil); err == nil {
		t.Error("NewMCPResearchProposalAPI(store, catalog, nil) error = nil, want missing owner-review gate rejected")
	}
}

func syntheticResearchCatalog() *syntheticMCPResearchCatalog {
	return &syntheticMCPResearchCatalog{result: scrollresearch.Result{
		Tool: "bhg_research_actions", Trust: "untrusted-research-source-data",
		Data: map[string]any{"contract": "bhg-scroll-research-v1", "data": []any{
			map[string]any{"action": "acquire.dry_run", "changes": "synthetic changes", "dry_run": true},
			map[string]any{"action": "inspect.dry_run", "changes": "synthetic inspection", "dry_run": true},
		}},
	}}
}

func proposalAPIRequest(catalog *syntheticMCPResearchCatalog) map[string]any {
	return map[string]any{
		"action": "acquire.dry_run", "parameters": map[string]string{"scroll": "SYNTHETIC-CONTROL-001"},
		"purpose": "Review synthetic Scroll Research plan", "principal": "Kiro test 1.0",
		"catalog_sha256": syntheticResearchCatalogDigest(nil, catalog.result.Data),
	}
}

func syntheticResearchCatalogDigest(t *testing.T, data any) string {
	if t != nil {
		t.Helper()
	}
	envelope, ok := data.(map[string]any)
	if !ok {
		if t != nil {
			t.Fatalf("synthetic catalog data = %T, want map", data)
		}
		return ""
	}
	actions, ok := envelope["data"].([]any)
	if !ok {
		if t != nil {
			t.Fatalf("synthetic catalog actions = %T, want []any", envelope["data"])
		}
		return ""
	}
	encoded, err := json.Marshal(actions)
	if err != nil {
		if t != nil {
			t.Fatalf("json.Marshal(synthetic actions) error = %v", err)
		}
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func syntheticOwnerGate(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Synthetic-Owner") != "verified" {
			http.Error(w, "synthetic owner gate denied", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func proposalAPICall(t *testing.T, mux http.Handler, method, route string, body any, owner bool) *httptest.ResponseRecorder {
	t.Helper()
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("json.Marshal(proposal API body) error = %v", err)
		}
	}
	request := httptest.NewRequest(method, route, strings.NewReader(string(encoded)))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if owner {
		request.Header.Set("X-Synthetic-Owner", "verified")
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}
