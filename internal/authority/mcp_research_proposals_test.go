package authority

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMCPResearchProposalStoreBindsSyntheticRequestAndConsumesOnce(t *testing.T) {
	t.Parallel()
	store := NewMCPResearchProposalStore()
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	catalogDigest := strings.Repeat("a", 64)
	input := validMCPResearchProposalInput(catalogDigest)
	request, err := store.Request(input)
	if err != nil {
		t.Fatalf("MCPResearchProposalStore.Request(synthetic action) error = %v, want pending inert proposal", err)
	}
	if request.ID == "" || request.Tool != "bhg_research_plan" || request.Action != "acquire.dry_run" ||
		request.Parameters != `{"scroll":"SYNTHETIC-CONTROL-001"}` || request.Status != "pending" ||
		request.Principal != "Kiro test 1.0" || request.PrincipalVerified || request.CatalogSHA256 != catalogDigest ||
		!validMCPResearchDigest(request.ProposalSHA256) || !validMCPResearchDigest(request.ArgumentsSHA256) ||
		!now.Before(request.ExpiresAt) || !strings.Contains(request.Destination, "provider is visible to BHG") {
		t.Fatalf("MCPResearchProposalStore.Request(synthetic action) = %+v, want exact pending proposal metadata, unverified host, and bounded expiry", request)
	}
	listed := store.List()
	if len(listed) != 1 || listed[0].ProposalSHA256 != request.ProposalSHA256 {
		t.Fatalf("MCPResearchProposalStore.List() = %+v, want exact stored proposal", listed)
	}
	approved, err := store.Approve(request.ID, catalogDigest)
	if err != nil || approved.Status != "approved" || approved.ApprovedAt == nil {
		t.Fatalf("MCPResearchProposalStore.Approve(%q, current catalog) = %+v, %v; want approved review-only proposal", request.ID, approved, err)
	}
	consumed, err := store.Consume(request.ID, "Kiro test 1.0", catalogDigest)
	if err != nil || consumed.Status != "consumed" || consumed.ConsumedAt == nil || consumed.ProposalSHA256 != request.ProposalSHA256 {
		t.Fatalf("MCPResearchProposalStore.Consume(%q, matching principal/catalog) = %+v, %v; want exact one-use proposal receipt", request.ID, consumed, err)
	}
	if _, err := store.Consume(request.ID, "Kiro test 1.0", catalogDigest); !errors.Is(err, ErrMCPResearchProposalState) {
		t.Errorf("MCPResearchProposalStore.Consume(%q, replay) error = %v, want ErrMCPResearchProposalState", request.ID, err)
	}
}

func TestMCPResearchProposalStoreFailsClosedOnNonSyntheticOrMismatchedInput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*MCPResearchProposalInput)
	}{
		{name: "unknown action", mutate: func(input *MCPResearchProposalInput) { input.Action = "scroll.acquire" }},
		{name: "real source identifier", mutate: func(input *MCPResearchProposalInput) { input.Parameters = json.RawMessage(`{"scroll":"PHERC-1234"}`) }},
		{name: "additional personal content", mutate: func(input *MCPResearchProposalInput) {
			input.Parameters = json.RawMessage(`{"scroll":"SYNTHETIC-CONTROL-001","notes":"private"}`)
		}},
		{name: "duplicate parameter key", mutate: func(input *MCPResearchProposalInput) {
			input.Parameters = json.RawMessage(`{"scroll":"SYNTHETIC-CONTROL-001","scroll":"SYNTHETIC-CONTROL-002"}`)
		}},
		{name: "invalid catalog digest", mutate: func(input *MCPResearchProposalInput) { input.CatalogSHA256 = "not-a-digest" }},
		{name: "missing purpose", mutate: func(input *MCPResearchProposalInput) { input.Purpose = "" }},
		{name: "missing principal", mutate: func(input *MCPResearchProposalInput) { input.Principal = "" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := NewMCPResearchProposalStore()
			input := validMCPResearchProposalInput(strings.Repeat("b", 64))
			test.mutate(&input)
			if _, err := store.Request(input); !errors.Is(err, ErrMCPResearchProposalInvalid) {
				t.Errorf("MCPResearchProposalStore.Request(%s) error = %v, want ErrMCPResearchProposalInvalid", test.name, err)
			}
			if got := len(store.List()); got != 0 {
				t.Errorf("MCPResearchProposalStore.List() after %s = %d requests, want 0", test.name, got)
			}
		})
	}
}

func TestMCPResearchProposalStoreRevocationExpiryAndStaleCatalogBlockConsume(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		mutate     func(*testing.T, *MCPResearchProposalStore, MCPResearchProposal, *time.Time, string)
		wantErr    error
		wantStatus string
	}{
		{
			name:       "revoked proposal",
			wantErr:    ErrMCPResearchProposalState,
			wantStatus: "revoked",
			mutate: func(t *testing.T, store *MCPResearchProposalStore, request MCPResearchProposal, _ *time.Time, digest string) {
				if _, err := store.Approve(request.ID, digest); err != nil {
					t.Fatalf("MCPResearchProposalStore.Approve(%q) error = %v", request.ID, err)
				}
				if _, err := store.Revoke(request.ID); err != nil {
					t.Fatalf("MCPResearchProposalStore.Revoke(%q) error = %v", request.ID, err)
				}
			},
		},
		{
			name:       "expired approval",
			wantErr:    ErrMCPResearchProposalExpired,
			wantStatus: "expired",
			mutate: func(t *testing.T, store *MCPResearchProposalStore, request MCPResearchProposal, now *time.Time, digest string) {
				if _, err := store.Approve(request.ID, digest); err != nil {
					t.Fatalf("MCPResearchProposalStore.Approve(%q) error = %v", request.ID, err)
				}
				*now = request.ExpiresAt
			},
		},
		{
			name:       "catalog changed after approval",
			wantErr:    ErrMCPResearchProposalStale,
			wantStatus: "stale",
			mutate: func(t *testing.T, store *MCPResearchProposalStore, request MCPResearchProposal, _ *time.Time, digest string) {
				if _, err := store.Approve(request.ID, digest); err != nil {
					t.Fatalf("MCPResearchProposalStore.Approve(%q) error = %v", request.ID, err)
				}
			},
		},
		{
			name:       "wrong host principal",
			wantErr:    ErrMCPResearchProposalState,
			wantStatus: "approved",
			mutate: func(t *testing.T, store *MCPResearchProposalStore, request MCPResearchProposal, _ *time.Time, digest string) {
				if _, err := store.Approve(request.ID, digest); err != nil {
					t.Fatalf("MCPResearchProposalStore.Approve(%q) error = %v", request.ID, err)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := NewMCPResearchProposalStore()
			now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return now }
			digest := strings.Repeat("c", 64)
			request, err := store.Request(validMCPResearchProposalInput(digest))
			if err != nil {
				t.Fatalf("MCPResearchProposalStore.Request() error = %v, want pending proposal", err)
			}
			test.mutate(t, store, request, &now, digest)
			consumePrincipal := "Kiro test 1.0"
			consumeDigest := digest
			if test.name == "catalog changed after approval" {
				consumeDigest = strings.Repeat("d", 64)
			}
			if test.name == "wrong host principal" {
				consumePrincipal = "Other MCP host"
			}
			_, consumeErr := store.Consume(request.ID, consumePrincipal, consumeDigest)
			if !errors.Is(consumeErr, test.wantErr) {
				t.Errorf("MCPResearchProposalStore.Consume(%q, %s) error = %v, want %v", request.ID, test.name, consumeErr, test.wantErr)
			}
			listed := store.List()
			if len(listed) != 1 || listed[0].Status != test.wantStatus {
				t.Errorf("MCPResearchProposalStore.List() after %s = %+v, want retained status %q", test.name, listed, test.wantStatus)
			}
		})
	}
}

func validMCPResearchProposalInput(catalogDigest string) MCPResearchProposalInput {
	return MCPResearchProposalInput{
		Action: mcpResearchProposalAction, Parameters: json.RawMessage(`{"scroll":"SYNTHETIC-CONTROL-001"}`),
		Purpose: "Review a synthetic Scroll Research dry-run proposal", Principal: "Kiro test 1.0", CatalogSHA256: catalogDigest,
	}
}
