package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakePayPalMerchantTrackingLookupProvider struct {
	result []PayPalMerchantTrackingProviderSeller
	err    error
	query  PayPalMerchantTrackingProviderQuery
	calls  int
}

func (provider *fakePayPalMerchantTrackingLookupProvider) FindSellerTracking(
	_ context.Context,
	query PayPalMerchantTrackingProviderQuery,
) ([]PayPalMerchantTrackingProviderSeller, error) {
	provider.calls++
	provider.query = query
	return provider.result, provider.err
}

func validPayPalMerchantTrackingQuery() PayPalMerchantTrackingLookupQuery {
	return PayPalMerchantTrackingLookupQuery{
		PartnerAlias:  PayPalMerchantTrackingPartnerAlias,
		TrackingAlias: PayPalMerchantTrackingAlias,
	}
}

func validPayPalMerchantTrackingPermission() PayPalMerchantTrackingLookupPermission {
	return PayPalMerchantTrackingLookupPermission{
		Operation:              PayPalMerchantTrackingLookupOperation,
		ExactOAuthScope:        PayPalMerchantTrackingLookupScope,
		ReadOnly:               true,
		OwnerConfirmed:         true,
		BroadScopeAcknowledged: true,
	}
}

func validPayPalMerchantTrackingRecords() []PayPalMerchantTrackingProviderSeller {
	return []PayPalMerchantTrackingProviderSeller{
		{
			MerchantID: "SYNTHETIC-MERCHANT-ID-MUST-NOT-ESCAPE",
			TrackingID: "BHG-SELLER-TRACKING-SYNTHETIC-001",
			Links: []PayPalMerchantTrackingProviderLink{
				{Href: "https://api-m.sandbox.paypal.com/self-must-not-escape", Rel: "self", Method: "GET"},
				{Href: "https://example.invalid/status-must-not-escape", Rel: "status", Method: "GET"},
			},
		},
	}
}

func TestPayPalMerchantTrackingLookupReturnsOnlyRedactedMatchStateAndReceipt(t *testing.T) {
	provider := &fakePayPalMerchantTrackingLookupProvider{result: validPayPalMerchantTrackingRecords()}
	service := &PayPalMerchantTrackingLookupService{
		provider: provider,
		now:      func() time.Time { return time.Date(2026, 11, 6, 13, 0, 0, 0, time.UTC) },
	}

	result, err := service.Find(context.Background(), validPayPalMerchantTrackingQuery(), validPayPalMerchantTrackingPermission())
	if err != nil {
		t.Fatalf("Find returned error: %v", err)
	}
	if provider.calls != 1 || provider.query.PartnerID != "BHG-PARTNER-MERCHANT-SYNTHETIC" ||
		provider.query.TrackingID != "BHG-SELLER-TRACKING-SYNTHETIC-001" {
		t.Fatalf("provider query=%+v calls=%d, want fixed synthetic IDs once", provider.query, provider.calls)
	}
	if result.State != "synthetic_fixture" || !result.SyntheticOnly ||
		result.Permission.Operation != PayPalMerchantTrackingLookupOperation ||
		result.Permission.ProviderOperation != PayPalMerchantTrackingLookupEndpoint ||
		result.Permission.ExactOAuthScope != PayPalMerchantTrackingLookupScope ||
		result.Permission.ScopeName != "Manage seller resources" ||
		result.Permission.ScopeCapability != "broad_seller_management" ||
		!result.Permission.ScopeWriteCapable ||
		result.Permission.APIVersionStatus != "deprecated_partner_only" ||
		result.Permission.ProviderPermissionState != "not_qualified" ||
		!result.Permission.OwnerConfirmed || !result.Permission.BroadScopeAcknowledged {
		t.Fatalf("permission boundary=%+v", result.Permission)
	}
	if result.Sellers.PartnerAlias != PayPalMerchantTrackingPartnerAlias ||
		result.Sellers.TrackingAlias != PayPalMerchantTrackingAlias ||
		result.Sellers.MatchCount != 1 || result.Sellers.MatchState != "matched" {
		t.Fatalf("seller projection=%+v, want one redacted match", result.Sellers)
	}
	if !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		!result.Receipt.ScopeWriteCapable || result.Receipt.ExternalProviderContacted ||
		result.Receipt.ProviderWritesAttempted || result.Receipt.QuerySHA256 == "" ||
		result.Receipt.ResultSHA256 == "" || result.Receipt.ReceiptSHA256 == "" {
		t.Fatalf("receipt=%+v, want local no-contact/no-write receipt", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{
		"SYNTHETIC-MERCHANT-ID-MUST-NOT-ESCAPE",
		"BHG-SELLER-TRACKING-SYNTHETIC-001",
		"api-m.sandbox.paypal.com",
		"status-must-not-escape",
		"https://example.invalid",
	} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("serialized result leaked %q: %s", forbidden, encoded)
		}
	}
	if !strings.Contains(string(encoded), "deprecated and partner-only") ||
		!strings.Contains(string(encoded), "provider_permission_state") ||
		!strings.Contains(string(encoded), "scope_write_capable") {
		t.Errorf("serialized result omitted lifecycle/authority disclosure: %s", encoded)
	}
}

func TestPayPalMerchantTrackingLookupNoMatchAndMultipleMatchesAreExplicit(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		records []PayPalMerchantTrackingProviderSeller
		count   int
		state   string
	}{
		{name: "no match", records: []PayPalMerchantTrackingProviderSeller{}, count: 0, state: "no_match"},
		{name: "multiple matches", records: []PayPalMerchantTrackingProviderSeller{
			{MerchantID: "SYNTHETIC-MERCHANT-A", TrackingID: "BHG-SELLER-TRACKING-SYNTHETIC-001"},
			{MerchantID: "SYNTHETIC-MERCHANT-B", TrackingID: "BHG-SELLER-TRACKING-SYNTHETIC-001"},
		}, count: 2, state: "multiple_matches"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalMerchantTrackingLookupProvider{result: testCase.records}
			service := &PayPalMerchantTrackingLookupService{provider: provider, now: time.Now}
			result, err := service.Find(context.Background(), validPayPalMerchantTrackingQuery(), validPayPalMerchantTrackingPermission())
			if err != nil {
				t.Fatalf("Find error: %v", err)
			}
			if result.Sellers.MatchCount != testCase.count || result.Sellers.MatchState != testCase.state {
				t.Fatalf("seller projection=%+v, want count=%d state=%q", result.Sellers, testCase.count, testCase.state)
			}
		})
	}
}

func TestPayPalMerchantTrackingLookupRequiresExactScopeConsentAndQuery(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalMerchantTrackingLookupPermission
		query      PayPalMerchantTrackingLookupQuery
		wantError  error
	}{
		{name: "wrong operation", permission: func() PayPalMerchantTrackingLookupPermission {
			p := validPayPalMerchantTrackingPermission()
			p.Operation = "merchant-integration.credentials"
			return p
		}(), query: validPayPalMerchantTrackingQuery(), wantError: ErrPayPalMerchantTrackingPermission},
		{name: "wrong scope", permission: func() PayPalMerchantTrackingLookupPermission {
			p := validPayPalMerchantTrackingPermission()
			p.ExactOAuthScope = "https://uri.paypal.com/services/customer/partner-referrals/readwrite"
			return p
		}(), query: validPayPalMerchantTrackingQuery(), wantError: ErrPayPalMerchantTrackingPermission},
		{name: "not read-only", permission: func() PayPalMerchantTrackingLookupPermission {
			p := validPayPalMerchantTrackingPermission()
			p.ReadOnly = false
			return p
		}(), query: validPayPalMerchantTrackingQuery(), wantError: ErrPayPalMerchantTrackingPermission},
		{name: "no owner confirmation", permission: func() PayPalMerchantTrackingLookupPermission {
			p := validPayPalMerchantTrackingPermission()
			p.OwnerConfirmed = false
			return p
		}(), query: validPayPalMerchantTrackingQuery(), wantError: ErrPayPalMerchantTrackingPermission},
		{name: "no broad scope acknowledgement", permission: func() PayPalMerchantTrackingLookupPermission {
			p := validPayPalMerchantTrackingPermission()
			p.BroadScopeAcknowledged = false
			return p
		}(), query: validPayPalMerchantTrackingQuery(), wantError: ErrPayPalMerchantTrackingPermission},
		{name: "wrong partner", permission: validPayPalMerchantTrackingPermission(), query: PayPalMerchantTrackingLookupQuery{PartnerAlias: "REAL-PARTNER", TrackingAlias: PayPalMerchantTrackingAlias}, wantError: ErrPayPalMerchantTrackingQuery},
		{name: "wrong tracking alias", permission: validPayPalMerchantTrackingPermission(), query: PayPalMerchantTrackingLookupQuery{PartnerAlias: PayPalMerchantTrackingPartnerAlias, TrackingAlias: "REAL-TRACKING-ID"}, wantError: ErrPayPalMerchantTrackingQuery},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalMerchantTrackingLookupProvider{result: validPayPalMerchantTrackingRecords()}
			service := &PayPalMerchantTrackingLookupService{provider: provider, now: time.Now}
			_, err := service.Find(context.Background(), testCase.query, testCase.permission)
			if !errors.Is(err, testCase.wantError) {
				t.Fatalf("Find error=%v, want %v", err, testCase.wantError)
			}
			if provider.calls != 0 {
				t.Fatalf("provider calls=%d, want zero on denied input", provider.calls)
			}
		})
	}
}

func TestPayPalMerchantTrackingLookupFailsClosedOnProviderOrMalformedReferences(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		result      []PayPalMerchantTrackingProviderSeller
		providerErr error
		wantError   error
	}{
		{name: "provider failure", result: validPayPalMerchantTrackingRecords(), providerErr: errors.New("fake failure"), wantError: ErrPayPalMerchantTrackingProvider},
		{name: "missing merchant ID", result: []PayPalMerchantTrackingProviderSeller{{TrackingID: "BHG-SELLER-TRACKING-SYNTHETIC-001"}}, wantError: ErrPayPalMerchantTrackingResult},
		{name: "wrong tracking ID", result: []PayPalMerchantTrackingProviderSeller{{MerchantID: "SYNTHETIC-MERCHANT", TrackingID: "OTHER"}}, wantError: ErrPayPalMerchantTrackingResult},
		{name: "too many seller records", result: make([]PayPalMerchantTrackingProviderSeller, PayPalMerchantTrackingMaxRecords+1), wantError: ErrPayPalMerchantTrackingResult},
		{name: "too many links", result: []PayPalMerchantTrackingProviderSeller{{MerchantID: "SYNTHETIC-MERCHANT", TrackingID: "BHG-SELLER-TRACKING-SYNTHETIC-001", Links: make([]PayPalMerchantTrackingProviderLink, PayPalMerchantTrackingMaxLinks+1)}}, wantError: ErrPayPalMerchantTrackingResult},
		{name: "malformed link", result: []PayPalMerchantTrackingProviderSeller{{MerchantID: "SYNTHETIC-MERCHANT", TrackingID: "BHG-SELLER-TRACKING-SYNTHETIC-001", Links: []PayPalMerchantTrackingProviderLink{{Href: "", Rel: "self", Method: "GET"}}}}, wantError: ErrPayPalMerchantTrackingResult},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalMerchantTrackingLookupProvider{result: testCase.result, err: testCase.providerErr}
			service := &PayPalMerchantTrackingLookupService{provider: provider, now: time.Now}
			_, err := service.Find(context.Background(), validPayPalMerchantTrackingQuery(), validPayPalMerchantTrackingPermission())
			if !errors.Is(err, testCase.wantError) {
				t.Fatalf("Find error=%v, want %v", err, testCase.wantError)
			}
		})
	}
}

func TestPayPalMerchantTrackingLookupCanceledContextDoesNotCallProvider(t *testing.T) {
	provider := &fakePayPalMerchantTrackingLookupProvider{result: validPayPalMerchantTrackingRecords()}
	service := &PayPalMerchantTrackingLookupService{provider: provider, now: time.Now}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.Find(ctx, validPayPalMerchantTrackingQuery(), validPayPalMerchantTrackingPermission())
	if !errors.Is(err, ErrPayPalMerchantTrackingProvider) || provider.calls != 0 {
		t.Fatalf("Find error=%v calls=%d, want canceled failure and no provider call", err, provider.calls)
	}
}
