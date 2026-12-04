package authority

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMCPAccessRequiresOwnerDecisionAndConsumesOnceForClaimedHost(t *testing.T) {
	store := NewMCPAccessStore()
	request, err := store.Request(validMCPAccessInput())
	if err != nil {
		t.Fatalf("Request() error = %v, want pending access request", err)
	}
	if request.Status != "pending" || request.PrincipalVerified || request.Tool != "bhg_read_continuity_item" || len(request.Fields) == 0 {
		t.Fatalf("Request() = %#v, want pending one-item request with unverified MCP identity", request)
	}
	if _, err := store.Consume(request.ID, "Kiro 1.0"); !errors.Is(err, ErrMCPAccessState) {
		t.Fatalf("Consume(before approval) error = %v, want state rejection", err)
	}
	approved, err := store.Approve(request.ID)
	if err != nil || approved.Status != "approved" {
		t.Fatalf("Approve() = %#v, %v; want approved request", approved, err)
	}
	if _, err := store.Consume(request.ID, "Other host"); !errors.Is(err, ErrMCPAccessState) {
		t.Fatalf("Consume(wrong host) error = %v, want principal rejection", err)
	}
	consumed, err := store.Consume(request.ID, "Kiro 1.0")
	if err != nil || consumed.Status != "consumed" || consumed.ConsumedAt == nil {
		t.Fatalf("Consume(approved) = %#v, %v; want one-use consumption", consumed, err)
	}
	if _, err := store.Consume(request.ID, "Kiro 1.0"); !errors.Is(err, ErrMCPAccessState) {
		t.Fatalf("Consume(replay) error = %v, want state rejection", err)
	}
}

func TestMCPAccessRequestCarriesBoundedEgressPolicy(t *testing.T) {
	store := NewMCPAccessStore()
	request, err := store.Request(validMCPAccessInput())
	if err != nil {
		t.Fatal(err)
	}
	if request.Status != "pending" || request.ApprovedAt != nil {
		t.Fatalf("new access request = %#v, want pending and unapproved", request)
	}
	if request.PolicyVersion != "mcp-continuity-egress-v2" || request.Scope != "one Continuity item; latest current version only; one read; expires after five minutes" {
		t.Fatalf("access request policy = %q / %q, want the pinned one-item, one-version, one-use scope", request.PolicyVersion, request.Scope)
	}
	if !strings.Contains(request.Destination, `"Kiro 1.0"`) ||
		request.Retention.BHG == "" || request.Retention.MCPHost == "" || request.Retention.ModelProvider == "" {
		t.Fatalf("destination/retention = %q / %+v, want explicit host identity boundary and all retention disclosures", request.Destination, request.Retention)
	}
	wantFields := []string{"item_id", "kind", "version.number", "version.title", "version.body", "version.topic", "version.valid_from", "version.valid_until", "version.saved_at"}
	if strings.Join(request.Fields, "|") != strings.Join(wantFields, "|") {
		t.Fatalf("exact fields = %#v, want %#v", request.Fields, wantFields)
	}
	wantExcluded := []string{"other_items", "prior_versions", "other_sessions", "attachments", "source_evidence", "owner_credentials", "execution_authority"}
	if strings.Join(request.ExcludedFields, "|") != strings.Join(wantExcluded, "|") {
		t.Fatalf("excluded fields = %#v, want %#v", request.ExcludedFields, wantExcluded)
	}
	if request.RedactedFields == nil || len(request.RedactedFields) != 0 {
		t.Fatalf("redacted fields = %#v, want an explicit empty list disclosing no redaction", request.RedactedFields)
	}

	request.Fields[0] = "mutated"
	request.ExcludedFields[0] = "mutated"
	listed := store.List()
	if len(listed) != 1 || listed[0].Fields[0] != "item_id" || listed[0].ExcludedFields[0] != "other_items" || listed[0].RedactedFields == nil {
		t.Fatalf("mutating returned disclosure changed retained policy: %#v", listed)
	}
}

func TestMCPAccessDenyRevokeAndExpiryFailClosed(t *testing.T) {
	store := NewMCPAccessStore()
	denied, err := store.Request(validMCPAccessInput())
	if err != nil {
		t.Fatal(err)
	}
	if denied, err = store.Deny(denied.ID); err != nil || denied.Status != "denied" {
		t.Fatalf("Deny() = %#v, %v; want denied request", denied, err)
	}
	if _, err := store.Approve(denied.ID); !errors.Is(err, ErrMCPAccessState) {
		t.Fatalf("Approve(denied) error = %v, want state rejection", err)
	}

	revoked, err := store.Request(validMCPAccessInput())
	if err != nil {
		t.Fatal(err)
	}
	if revoked, err = store.Approve(revoked.ID); err != nil {
		t.Fatal(err)
	}
	if revoked, err = store.Revoke(revoked.ID); err != nil || revoked.Status != "revoked" {
		t.Fatalf("Revoke() = %#v, %v; want revoked request", revoked, err)
	}
	if _, err := store.Consume(revoked.ID, "Kiro 1.0"); !errors.Is(err, ErrMCPAccessState) {
		t.Fatalf("Consume(revoked) error = %v, want state rejection", err)
	}

	expired, err := store.Request(validMCPAccessInput())
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return expired.ExpiresAt.Add(time.Nanosecond) }
	if _, err := store.Approve(expired.ID); !errors.Is(err, ErrMCPAccessExpired) {
		t.Fatalf("Approve(expired) error = %v, want expiry rejection", err)
	}
	if got := store.List(); len(got) == 0 || got[0].Status != "expired" {
		t.Fatalf("List() after expiry = %#v, want retained expired status", got)
	}
}

func TestMCPAccessRejectsUnboundOrInvalidInputs(t *testing.T) {
	store := NewMCPAccessStore()
	cases := []struct {
		name string
		edit func(*MCPAccessRequestInput)
	}{
		{name: "blank item", edit: func(input *MCPAccessRequestInput) { input.ItemID = " " }},
		{name: "short purpose", edit: func(input *MCPAccessRequestInput) { input.Purpose = "help" }},
		{name: "control in purpose", edit: func(input *MCPAccessRequestInput) { input.Purpose = "review\nthis" }},
		{name: "missing session", edit: func(input *MCPAccessRequestInput) { input.SourceSessionID = "" }},
		{name: "missing version", edit: func(input *MCPAccessRequestInput) { input.SourceVersion = 0 }},
		{name: "invalid content digest", edit: func(input *MCPAccessRequestInput) { input.ContentSHA256 = "not-a-digest" }},
		{name: "oversized client identity", edit: func(input *MCPAccessRequestInput) { input.Principal = strings.Repeat("x", 121) }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			input := validMCPAccessInput()
			test.edit(&input)
			if _, err := store.Request(input); !errors.Is(err, ErrMCPAccessInvalid) {
				t.Fatalf("Request() error = %v, want ErrMCPAccessInvalid", err)
			}
		})
	}
}

func TestMCPAccessConcurrentConsumptionIsOneUse(t *testing.T) {
	store := NewMCPAccessStore()
	request, err := store.Request(validMCPAccessInput())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Approve(request.ID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.Consume(request.ID, "Kiro 1.0"); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("successful concurrent consumes = %d, want exactly one", successes)
	}
}

func validMCPAccessInput() MCPAccessRequestInput {
	return MCPAccessRequestInput{
		ItemID:          "ctx_synthetic",
		Purpose:         "Summarize this active project note",
		Principal:       "Kiro 1.0",
		SourceSessionID: "continuity_synthetic",
		SourceRevision:  4,
		SourceVersion:   2,
		ContentSHA256:   strings.Repeat("a", 64),
	}
}
