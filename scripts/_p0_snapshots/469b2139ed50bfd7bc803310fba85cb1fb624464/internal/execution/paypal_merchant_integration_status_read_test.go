package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakePayPalMerchantIntegrationStatusProvider struct {
	result PayPalMerchantIntegrationProviderStatus
	err    error
	query  PayPalMerchantIntegrationStatusProviderQuery
	calls  int
}

func (provider *fakePayPalMerchantIntegrationStatusProvider) ShowSellerStatus(
	_ context.Context,
	query PayPalMerchantIntegrationStatusProviderQuery,
) (PayPalMerchantIntegrationProviderStatus, error) {
	provider.calls++
	provider.query = query
	return provider.result, provider.err
}

func validPayPalMerchantIntegrationStatus() PayPalMerchantIntegrationProviderStatus {
	return PayPalMerchantIntegrationProviderStatus{
		PartnerID:             "BHG-PARTNER-MERCHANT-SYNTHETIC",
		MerchantID:            "BHG-SELLER-MERCHANT-SYNTHETIC",
		TrackingID:            "SYNTHETIC-TRACKING",
		GivenName:             "Synthetic",
		Surname:               "Seller",
		LegalName:             "Synthetic Seller LLC",
		PrimaryEmail:          "seller@example.invalid",
		DateCreated:           "2026-01-01T00:00:00Z",
		PaymentsReceivable:    true,
		PrimaryEmailConfirmed: true,
		Products: []PayPalMerchantIntegrationProviderProduct{
			{Name: "EXPRESS_CHECKOUT", Status: "ACTIVE", VettingStatus: "APPROVED", Capabilities: []string{"PAYMENT", "REFUND"}},
			{Name: "PPCP", Status: "PENDING", VettingStatus: "PENDING"},
		},
		GrantedPermissions: []string{"EXPRESS_CHECKOUT"},
		APICredentials: &PayPalMerchantIntegrationProviderCredentials{
			Signature: &PayPalMerchantIntegrationProviderSignature{
				APIUserName: "SYNTHETIC-CREDENTIAL-USERNAME",
				APIPassword: "SYNTHETIC-CREDENTIAL-PASSWORD",
				Signature:   "SYNTHETIC-CREDENTIAL-SIGNATURE",
			},
			Certificate: &PayPalMerchantIntegrationProviderCertificate{
				APIUserName:  "SYNTHETIC-CERT-USERNAME",
				APIPassword:  "SYNTHETIC-CERT-PASSWORD",
				Fingerprint:  "SYNTHETIC-CERT-FINGERPRINT",
				DownloadLink: "https://sandbox.example.invalid/SYNTHETIC-CERTIFICATE",
			},
		},
		OAuthIntegrations: []PayPalMerchantIntegrationProviderOAuth{
			{
				IntegrationType:   "FIRST_PARTY_INTEGRATED",
				IntegrationMethod: "PAYPAL",
				Status:            "A",
				ThirdParty: []PayPalMerchantIntegrationProviderThirdParty{
					{
						PartnerClientID:  "SYNTHETIC-PARTNER-CLIENT",
						MerchantClientID: "SYNTHETIC-MERCHANT-CLIENT",
						Scopes:           []string{"synthetic-scope-a", "synthetic-scope-b"},
						AccessToken:      "SYNTHETIC-ACCESS-TOKEN",
						RefreshToken:     "SYNTHETIC-REFRESH-TOKEN",
					},
				},
			},
		},
		Limitations: []PayPalMerchantIntegrationProviderLimitation{
			{Name: "SYNTHETIC-LIMITATION", Restrictions: []string{"SYNTHETIC-RESTRICTION"}},
		},
		Capabilities: []PayPalMerchantIntegrationProviderCapability{
			{Name: "APPLE_PAY", Status: "ACTIVE", Limits: []PayPalMerchantIntegrationProviderLimit{{Type: "GENERAL"}}},
			{Name: "PAYMENT", Status: "INACTIVE"},
		},
	}
}

func validPayPalMerchantIntegrationPermission() PayPalMerchantIntegrationStatusReadPermission {
	return PayPalMerchantIntegrationStatusReadPermission{
		Operation:              PayPalMerchantIntegrationStatusReadOperation,
		ExactOAuthScope:        PayPalMerchantIntegrationStatusReadScope,
		ReadOnly:               true,
		OwnerConfirmed:         true,
		BroadScopeAcknowledged: true,
	}
}

func validPayPalMerchantIntegrationQuery() PayPalMerchantIntegrationStatusReadQuery {
	return PayPalMerchantIntegrationStatusReadQuery{
		PartnerAlias: PayPalMerchantIntegrationPartnerAlias,
		SellerAlias:  PayPalMerchantIntegrationSellerAlias,
	}
}

func TestPayPalMerchantIntegrationStatusReadProjectsRedactedSyntheticReceipt(t *testing.T) {
	provider := &fakePayPalMerchantIntegrationStatusProvider{result: validPayPalMerchantIntegrationStatus()}
	service := &PayPalMerchantIntegrationStatusReadService{
		provider: provider,
		now:      func() time.Time { return time.Date(2026, 11, 6, 12, 30, 0, 0, time.UTC) },
	}

	result, err := service.Show(context.Background(), validPayPalMerchantIntegrationQuery(), validPayPalMerchantIntegrationPermission())
	if err != nil {
		t.Fatalf("Show returned error: %v", err)
	}
	if provider.calls != 1 || provider.query.PartnerID != "BHG-PARTNER-MERCHANT-SYNTHETIC" ||
		provider.query.MerchantID != "BHG-SELLER-MERCHANT-SYNTHETIC" {
		t.Fatalf("provider call = %+v calls=%d, want fixed synthetic IDs once", provider.query, provider.calls)
	}
	if result.State != "synthetic_fixture" || !result.SyntheticOnly ||
		result.Permission.ProviderPermissionState != "not_qualified" ||
		result.Permission.ExactOAuthScope != PayPalMerchantIntegrationStatusReadScope ||
		result.Permission.ScopeName != "Manage seller resources" ||
		!result.Permission.ScopeWriteCapable ||
		result.Permission.APIVersionStatus != "deprecated_partner_only" {
		t.Fatalf("result boundary = %+v, want synthetic/unqualified/deprecated broad-scope boundary", result)
	}
	if result.Seller.ProductCount != 2 || result.Seller.ActiveProductCount != 1 ||
		result.Seller.ProductCapabilityCount != 2 || result.Seller.GrantedPermissionCount != 1 ||
		result.Seller.APICredentialMethodCount != 2 || result.Seller.OAuthIntegrationCount != 1 ||
		result.Seller.ActiveOAuthIntegrationCount != 1 || result.Seller.OAuthScopeCount != 2 ||
		result.Seller.CapabilityCount != 2 || result.Seller.ActiveCapabilityCount != 1 ||
		result.Seller.LimitationCount != 1 || !result.Seller.PaymentsReceivable ||
		!result.Seller.PrimaryEmailConfirmed {
		t.Fatalf("redacted status summary = %+v, want deterministic fixture counts", result.Seller)
	}
	if !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || !result.Receipt.ScopeWriteCapable ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.QuerySHA256 == "" || result.Receipt.ResultSHA256 == "" || result.Receipt.ReceiptSHA256 == "" {
		t.Fatalf("receipt = %+v, want synthetic local read receipt with no external activity", result.Receipt)
	}

	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	for _, secret := range []string{
		"Synthetic Seller LLC", "seller@example.invalid", "SYNTHETIC-TRACKING",
		"SYNTHETIC-CREDENTIAL-USERNAME", "SYNTHETIC-CREDENTIAL-PASSWORD",
		"SYNTHETIC-CREDENTIAL-SIGNATURE", "SYNTHETIC-CERTIFICATE", "SYNTHETIC-ACCESS-TOKEN",
		"SYNTHETIC-REFRESH-TOKEN", "synthetic-scope-a", "APPLE_PAY", "EXPRESS_CHECKOUT",
		"SYNTHETIC-RESTRICTION", "SYNTHETIC-PARTNER-CLIENT", "SYNTHETIC-MERCHANT-CLIENT",
	} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("serialized result leaked %q: %s", secret, encoded)
		}
	}
	for _, required := range []string{
		"no provider account was contacted",
		"deprecated and partner-only",
		"provider_permission_state",
		"scope_write_capable",
	} {
		if !strings.Contains(strings.ToLower(string(encoded)), strings.ToLower(required)) {
			t.Errorf("serialized result missing disclosure %q: %s", required, encoded)
		}
	}
}

func TestPayPalMerchantIntegrationStatusReadRequiresExactConsentAndAliases(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalMerchantIntegrationStatusReadPermission
		query      PayPalMerchantIntegrationStatusReadQuery
		wantError  error
	}{
		{name: "wrong operation", permission: func() PayPalMerchantIntegrationStatusReadPermission {
			p := validPayPalMerchantIntegrationPermission()
			p.Operation = "paypal.partner_referrals.create"
			return p
		}(), query: validPayPalMerchantIntegrationQuery(), wantError: ErrPayPalMerchantIntegrationStatusPermission},
		{name: "wrong scope", permission: func() PayPalMerchantIntegrationStatusReadPermission {
			p := validPayPalMerchantIntegrationPermission()
			p.ExactOAuthScope = "https://uri.paypal.com/services/customer/partner-referrals/readwrite"
			return p
		}(), query: validPayPalMerchantIntegrationQuery(), wantError: ErrPayPalMerchantIntegrationStatusPermission},
		{name: "not read only", permission: func() PayPalMerchantIntegrationStatusReadPermission {
			p := validPayPalMerchantIntegrationPermission()
			p.ReadOnly = false
			return p
		}(), query: validPayPalMerchantIntegrationQuery(), wantError: ErrPayPalMerchantIntegrationStatusPermission},
		{name: "owner not confirmed", permission: func() PayPalMerchantIntegrationStatusReadPermission {
			p := validPayPalMerchantIntegrationPermission()
			p.OwnerConfirmed = false
			return p
		}(), query: validPayPalMerchantIntegrationQuery(), wantError: ErrPayPalMerchantIntegrationStatusPermission},
		{name: "broad scope not acknowledged", permission: func() PayPalMerchantIntegrationStatusReadPermission {
			p := validPayPalMerchantIntegrationPermission()
			p.BroadScopeAcknowledged = false
			return p
		}(), query: validPayPalMerchantIntegrationQuery(), wantError: ErrPayPalMerchantIntegrationStatusPermission},
		{name: "wrong partner", permission: validPayPalMerchantIntegrationPermission(), query: PayPalMerchantIntegrationStatusReadQuery{PartnerAlias: "REAL-PARTNER", SellerAlias: PayPalMerchantIntegrationSellerAlias}, wantError: ErrPayPalMerchantIntegrationStatusQuery},
		{name: "wrong seller", permission: validPayPalMerchantIntegrationPermission(), query: PayPalMerchantIntegrationStatusReadQuery{PartnerAlias: PayPalMerchantIntegrationPartnerAlias, SellerAlias: "REAL-SELLER"}, wantError: ErrPayPalMerchantIntegrationStatusQuery},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalMerchantIntegrationStatusProvider{result: validPayPalMerchantIntegrationStatus()}
			service := &PayPalMerchantIntegrationStatusReadService{provider: provider, now: time.Now}
			_, err := service.Show(context.Background(), testCase.query, testCase.permission)
			if !errors.Is(err, testCase.wantError) {
				t.Fatalf("Show error = %v, want %v", err, testCase.wantError)
			}
			if provider.calls != 0 {
				t.Fatalf("provider calls = %d, want zero on denied input", provider.calls)
			}
		})
	}
}

func TestPayPalMerchantIntegrationStatusReadFailsClosedOnProviderAndMalformedStatus(t *testing.T) {
	tests := []struct {
		name        string
		result      PayPalMerchantIntegrationProviderStatus
		providerErr error
		wantError   error
	}{
		{name: "provider error", result: validPayPalMerchantIntegrationStatus(), providerErr: errors.New("synthetic-provider-error"), wantError: ErrPayPalMerchantIntegrationStatusProvider},
		{name: "wrong partner binding", result: func() PayPalMerchantIntegrationProviderStatus {
			v := validPayPalMerchantIntegrationStatus()
			v.PartnerID = "OTHER"
			return v
		}(), wantError: ErrPayPalMerchantIntegrationStatusResult},
		{name: "wrong merchant binding", result: func() PayPalMerchantIntegrationProviderStatus {
			v := validPayPalMerchantIntegrationStatus()
			v.MerchantID = "OTHER"
			return v
		}(), wantError: ErrPayPalMerchantIntegrationStatusResult},
		{name: "missing tracking ID", result: func() PayPalMerchantIntegrationProviderStatus {
			v := validPayPalMerchantIntegrationStatus()
			v.TrackingID = ""
			return v
		}(), wantError: ErrPayPalMerchantIntegrationStatusResult},
		{name: "too many products", result: func() PayPalMerchantIntegrationProviderStatus {
			v := validPayPalMerchantIntegrationStatus()
			v.Products = make([]PayPalMerchantIntegrationProviderProduct, PayPalMerchantIntegrationMaxRecords+1)
			return v
		}(), wantError: ErrPayPalMerchantIntegrationStatusResult},
		{name: "missing product name", result: func() PayPalMerchantIntegrationProviderStatus {
			v := validPayPalMerchantIntegrationStatus()
			v.Products[0].Name = ""
			return v
		}(), wantError: ErrPayPalMerchantIntegrationStatusResult},
		{name: "missing oauth scope", result: func() PayPalMerchantIntegrationProviderStatus {
			v := validPayPalMerchantIntegrationStatus()
			v.OAuthIntegrations[0].ThirdParty[0].Scopes[0] = ""
			return v
		}(), wantError: ErrPayPalMerchantIntegrationStatusResult},
		{name: "bad capability", result: func() PayPalMerchantIntegrationProviderStatus {
			v := validPayPalMerchantIntegrationStatus()
			v.Capabilities[0].Name = ""
			return v
		}(), wantError: ErrPayPalMerchantIntegrationStatusResult},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalMerchantIntegrationStatusProvider{result: testCase.result, err: testCase.providerErr}
			service := &PayPalMerchantIntegrationStatusReadService{provider: provider, now: time.Now}
			_, err := service.Show(context.Background(), validPayPalMerchantIntegrationQuery(), validPayPalMerchantIntegrationPermission())
			if !errors.Is(err, testCase.wantError) {
				t.Fatalf("Show error = %v, want %v", err, testCase.wantError)
			}
		})
	}
}

func TestPayPalMerchantIntegrationStatusReadCancelledContextDoesNotCallProvider(t *testing.T) {
	provider := &fakePayPalMerchantIntegrationStatusProvider{result: validPayPalMerchantIntegrationStatus()}
	service := &PayPalMerchantIntegrationStatusReadService{provider: provider, now: time.Now}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := service.Show(ctx, validPayPalMerchantIntegrationQuery(), validPayPalMerchantIntegrationPermission())
	if !errors.Is(err, ErrPayPalMerchantIntegrationStatusProvider) {
		t.Fatalf("Show error = %v, want unavailable", err)
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls = %d, want zero for canceled context", provider.calls)
	}
}

func TestPayPalMerchantIntegrationStatusReadRejectsNilService(t *testing.T) {
	var service *PayPalMerchantIntegrationStatusReadService
	_, err := service.Show(context.Background(), validPayPalMerchantIntegrationQuery(), validPayPalMerchantIntegrationPermission())
	if !errors.Is(err, ErrPayPalMerchantIntegrationStatusProvider) {
		t.Fatalf("Show error = %v, want unavailable", err)
	}
}
