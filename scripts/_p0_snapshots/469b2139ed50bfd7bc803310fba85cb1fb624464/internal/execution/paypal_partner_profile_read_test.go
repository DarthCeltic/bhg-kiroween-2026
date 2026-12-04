package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakePayPalPartnerProfileReadProvider struct {
	raw     PayPalPartnerProfileRaw
	err     error
	queries []PayPalPartnerProfileProviderQuery
}

func (provider *fakePayPalPartnerProfileReadProvider) ShowPartnerProfile(
	_ context.Context,
	query PayPalPartnerProfileProviderQuery,
) (PayPalPartnerProfileRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}

func validPayPalPartnerProfilePermission() PayPalPartnerProfileReadPermission {
	return PayPalPartnerProfileReadPermission{
		Operation: PayPalPartnerProfileReadOperation, ExactOAuthScope: PayPalPartnerProfileReadScope,
		ReadOnly: true, OwnerConfirmed: true, BroadScopeAcknowledged: true,
	}
}

func validPayPalPartnerProfileRaw() PayPalPartnerProfileRaw {
	return PayPalPartnerProfileRaw{
		PartnerID: PayPalPartnerProfileSyntheticID, LaunchType: "SYNTHETIC-LAUNCH-PRIVATE",
		ReceivesCredential: true, ProductSelection: "SYNTHETIC-PRODUCT-SELECTION-PRIVATE",
		LogoURL: "https://example.invalid/private/logo", NotificationURL: "https://example.invalid/private/notification",
		DisplayName: "Synthetic Partner Private Display Name",
		IntegrationPreferences: []PayPalPartnerIntegrationPreference{{
			Product: "SYNTHETIC-PRODUCT-PRIVATE", IntegrationType: "SYNTHETIC-INTEGRATION-PRIVATE",
			CredentialType: "SYNTHETIC-CREDENTIAL-PRIVATE", Permissions: []string{"SYNTHETIC-PERMISSION-PRIVATE"},
		}},
		RegionPreferences: []PayPalPartnerRegionPreference{{
			CountryCode: "ZZ", ProductPreferences: []PayPalPartnerProductPreference{{
				Product: "SYNTHETIC-REGION-PRODUCT-PRIVATE", URL: "https://example.invalid/private/return",
				ReturnMessage: []PayPalPartnerReturnMessage{{Message: "Private synthetic return message", LanguageCode: "en_US"}},
			}},
		}},
		AgreementTypes: []string{"SYNTHETIC-AGREEMENT-PRIVATE"},
	}
}

func TestPayPalPartnerProfileReadUsesFixedSyntheticQueryAndRedactsSensitiveFields(t *testing.T) {
	provider := &fakePayPalPartnerProfileReadProvider{raw: validPayPalPartnerProfileRaw()}
	service := &PayPalPartnerProfileReadService{
		provider: provider,
		now:      func() time.Time { return time.Date(2026, 11, 6, 14, 0, 0, 0, time.UTC) },
	}
	got, err := service.Show(context.Background(), validPayPalPartnerProfilePermission())
	if err != nil {
		t.Fatalf("PayPalPartnerProfileReadService.Show(valid permission) error = %v, want nil", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].PartnerID != PayPalPartnerProfileSyntheticID {
		t.Fatalf("Show(valid permission) provider queries = %+v, want one fixed synthetic partner ID", provider.queries)
	}
	if got.State != "synthetic_fixture" || !got.SyntheticOnly ||
		got.Permission.Operation != PayPalPartnerProfileReadOperation ||
		got.Permission.ProviderOperation != PayPalPartnerProfileReadEndpoint ||
		got.Permission.ExactOAuthScope != PayPalPartnerProfileReadScope ||
		got.Permission.ScopeName != PayPalPartnerProfileScopeName ||
		got.Permission.ScopeCapability != "broad_seller_management" || !got.Permission.ScopeWriteCapable ||
		got.Permission.APIVersionStatus != "deprecated_partner_only" ||
		got.Permission.ProviderPermissionState != "not_qualified" ||
		!got.Permission.OwnerConfirmed || !got.Permission.BroadScopeAcknowledged {
		t.Fatalf("Show(valid permission) metadata = %+v, want deprecated, broad-scope synthetic and unqualified", got.Permission)
	}
	wantProjection := PayPalPartnerProfileProjection{
		ReferenceAlias: PayPalPartnerProfileReferenceAlias, ReceivesCredential: true,
		ProductSelectionPresent: true, LogoURLPresent: true, NotificationURLPresent: true, DisplayNamePresent: true,
		IntegrationPreferenceCount: 1, CredentialTypeEntryCount: 1, PermissionEntryCount: 1,
		RegionPreferenceCount: 1, ProductPreferenceCount: 1, ReturnMessageCount: 1, AgreementTypeCount: 1,
	}
	if got.Profile != wantProjection {
		t.Errorf("Show(valid permission) profile = %+v, want %+v", got.Profile, wantProjection)
	}
	if !got.Receipt.SyntheticOnly || !got.Receipt.ReadOnly || !got.Receipt.ScopeWriteCapable ||
		got.Receipt.ExternalProviderContacted || got.Receipt.ProviderWritesAttempted ||
		!strings.HasPrefix(got.Receipt.ReceiptID, "pppf_") || len(got.Receipt.QuerySHA256) != 64 ||
		len(got.Receipt.ResultSHA256) != 64 || len(got.Receipt.ReceiptSHA256) != 64 {
		t.Errorf("Show(valid permission) receipt = %+v, want synthetic read-only local receipt with SHA-256 digests", got.Receipt)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, privateValue := range []string{
		PayPalPartnerProfileSyntheticID, "SYNTHETIC-LAUNCH-PRIVATE", "SYNTHETIC-PRODUCT-SELECTION-PRIVATE",
		"https://example.invalid/private/logo", "https://example.invalid/private/notification",
		"Synthetic Partner Private Display Name", "SYNTHETIC-PRODUCT-PRIVATE", "SYNTHETIC-INTEGRATION-PRIVATE",
		"SYNTHETIC-CREDENTIAL-PRIVATE", "SYNTHETIC-PERMISSION-PRIVATE", "SYNTHETIC-REGION-PRODUCT-PRIVATE",
		"https://example.invalid/private/return", "Private synthetic return message", "SYNTHETIC-AGREEMENT-PRIVATE",
	} {
		if strings.Contains(string(encoded), privateValue) {
			t.Errorf("Show(valid permission) JSON leaked sensitive fixture value %q: %s", privateValue, encoded)
		}
	}
}

func TestPayPalPartnerProfileReadRejectsMissingOrMismatchedPermissionBeforeProvider(t *testing.T) {
	permission := validPayPalPartnerProfilePermission()
	tests := []struct {
		name   string
		mutate func(*PayPalPartnerProfileReadPermission)
	}{
		{name: "wrong operation", mutate: func(p *PayPalPartnerProfileReadPermission) {
			p.Operation = "paypal.partner_referrals.partner_profile.update"
		}},
		{name: "wrong scope", mutate: func(p *PayPalPartnerProfileReadPermission) {
			p.ExactOAuthScope = "https://uri.paypal.com/services/customer/partner-referrals/readwrite"
		}},
		{name: "operation is not read-only", mutate: func(p *PayPalPartnerProfileReadPermission) { p.ReadOnly = false }},
		{name: "owner confirmation missing", mutate: func(p *PayPalPartnerProfileReadPermission) { p.OwnerConfirmed = false }},
		{name: "broad scope acknowledgement missing", mutate: func(p *PayPalPartnerProfileReadPermission) { p.BroadScopeAcknowledged = false }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPartnerProfileReadProvider{raw: validPayPalPartnerProfileRaw()}
			service := &PayPalPartnerProfileReadService{provider: provider, now: time.Now}
			input := permission
			testCase.mutate(&input)
			if _, err := service.Show(context.Background(), input); !errors.Is(err, ErrPayPalPartnerProfilePermission) {
				t.Errorf("PayPalPartnerProfileReadService.Show(%+v) error = %v, want permission error", input, err)
			}
			if len(provider.queries) != 0 {
				t.Errorf("Show(%+v) provider queries = %+v, want none", input, provider.queries)
			}
		})
	}
}

func TestProjectPayPalPartnerProfileRejectsWrongIdentityAndUnboundedOrMalformedData(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*PayPalPartnerProfileRaw)
	}{
		{name: "wrong partner id", mutate: func(raw *PayPalPartnerProfileRaw) { raw.PartnerID = "REAL-PARTNER-ID" }},
		{name: "too many agreements", mutate: func(raw *PayPalPartnerProfileRaw) {
			raw.AgreementTypes = make([]string, PayPalPartnerProfileMaxRecords+1)
		}},
		{name: "blank agreement value", mutate: func(raw *PayPalPartnerProfileRaw) { raw.AgreementTypes[0] = "  " }},
		{name: "oversized display name", mutate: func(raw *PayPalPartnerProfileRaw) { raw.DisplayName = strings.Repeat("x", 257) }},
		{name: "too many nested permissions", mutate: func(raw *PayPalPartnerProfileRaw) {
			raw.IntegrationPreferences[0].Permissions = make([]string, PayPalPartnerProfileMaxRecords+1)
		}},
		{name: "blank region code", mutate: func(raw *PayPalPartnerProfileRaw) { raw.RegionPreferences[0].CountryCode = " " }},
		{name: "oversized return message", mutate: func(raw *PayPalPartnerProfileRaw) {
			raw.RegionPreferences[0].ProductPreferences[0].ReturnMessage[0].Message = strings.Repeat("x", 256)
		}},
		{name: "invalid url placeholder", mutate: func(raw *PayPalPartnerProfileRaw) { raw.LogoURL = " " }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			raw := validPayPalPartnerProfileRaw()
			testCase.mutate(&raw)
			if _, err := projectPayPalPartnerProfile(raw); !errors.Is(err, ErrPayPalPartnerProfileResult) {
				t.Errorf("projectPayPalPartnerProfile(mutated raw) error = %v, want invalid-result error", err)
			}
		})
	}
}

func TestPayPalPartnerProfileReadProviderAndCancellationFailuresFailClosed(t *testing.T) {
	provider := &fakePayPalPartnerProfileReadProvider{err: errors.New("private upstream detail")}
	service := &PayPalPartnerProfileReadService{provider: provider, now: time.Now}
	if _, err := service.Show(context.Background(), validPayPalPartnerProfilePermission()); !errors.Is(err, ErrPayPalPartnerProfileProvider) {
		t.Errorf("Show(provider failure) error = %v, want provider unavailable", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	service.provider = &fakePayPalPartnerProfileReadProvider{raw: validPayPalPartnerProfileRaw()}
	if _, err := service.Show(cancelled, validPayPalPartnerProfilePermission()); !errors.Is(err, ErrPayPalPartnerProfileProvider) {
		t.Errorf("Show(cancelled context) error = %v, want provider unavailable", err)
	}
	if _, err := (*PayPalPartnerProfileReadService)(nil).Show(context.Background(), validPayPalPartnerProfilePermission()); !errors.Is(err, ErrPayPalPartnerProfileProvider) {
		t.Errorf("Show(nil service) error = %v, want provider unavailable", err)
	}
}
