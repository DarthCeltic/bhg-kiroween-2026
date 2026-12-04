package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalPaymentExperienceProfileDetailReadReturnsRedactedSyntheticDetail(t *testing.T) {
	provider := &fakePayPalPaymentExperienceProfileDetailReadProvider{raw: syntheticPayPalPaymentExperienceProfileDetailRaw()}
	service := newTestPayPalPaymentExperienceProfileDetailReadService(provider)
	result, err := service.Show(context.Background(),
		PayPalPaymentExperienceProfileDetailReadQuery{ProfileID: PayPalPaymentExperienceProfileDetailID},
		validPayPalPaymentExperienceProfileDetailReadPermission(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if provider.calls != 1 || provider.query.ProfileID != PayPalPaymentExperienceProfileDetailID {
		t.Fatalf("provider calls/query = %d/%+v, want exact fixed profile once", provider.calls, provider.query)
	}
	if result.State != "synthetic_fixture" || !result.SyntheticOnly ||
		result.Profile.ProfileID != PayPalPaymentExperienceProfileDetailID ||
		result.Profile.LandingPageType != "login" || result.Profile.PaymentAction != "commit" ||
		result.Profile.ShippingAddressMode != "display" || result.Profile.AddressOverrideMode != "request-address" ||
		result.Profile.LocaleCode != "US" {
		t.Fatalf("redacted profile result = %+v", result)
	}
	if result.Permission.Operation != PayPalPaymentExperienceProfileDetailOperation ||
		result.Permission.ProviderOperation != PayPalPaymentExperienceProfileDetailEndpoint ||
		result.Permission.ExactOAuthScope != PayPalPaymentExperienceProfileDetailScope ||
		result.Permission.OperationAccess != "read_only" || !result.Permission.ScopeWriteCapable || !strings.Contains(result.Permission.ScopeDescription, "internal clients") ||
		!result.Permission.ScopeAcknowledged || result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("permission receipt = %+v", result.Permission)
	}
	if result.Receipt.ReceiptID == "" || len(result.Receipt.ReceiptSHA256) != 64 ||
		len(result.Receipt.QuerySHA256) != 64 || len(result.Receipt.ResultSHA256) != 64 ||
		result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.ReadOnly ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ScopeWriteCapable ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Fatalf("read receipt = %+v", result.Receipt)
	}

	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded)
	for _, forbidden := range []string{
		"Private synthetic profile name", "Private synthetic brand", "private-logo", "private-return",
		"mutation_links", "https://example.test", "bank_txn_pending_url",
	} {
		if strings.Contains(body, forbidden) {
			t.Errorf("serialized profile detail leaked %q: %s", forbidden, body)
		}
	}
}

func TestPayPalPaymentExperienceProfileDetailReadRequiresExactOwnerPermissionAndID(t *testing.T) {
	valid := validPayPalPaymentExperienceProfileDetailReadPermission()
	tests := []struct {
		name       string
		query      PayPalPaymentExperienceProfileDetailReadQuery
		permission PayPalPaymentExperienceProfileDetailReadPermission
	}{
		{name: "wrong operation", query: validPayPalPaymentExperienceProfileDetailReadQuery(), permission: PayPalPaymentExperienceProfileDetailReadPermission{Operation: "paypal.payment_experience.web_profiles.update", ExactOAuthScope: PayPalPaymentExperienceProfileDetailScope, ReadOnly: true, OwnerConfirmed: true, ScopeAcknowledged: true}},
		{name: "wrong scope", query: validPayPalPaymentExperienceProfileDetailReadQuery(), permission: PayPalPaymentExperienceProfileDetailReadPermission{Operation: PayPalPaymentExperienceProfileDetailOperation, ExactOAuthScope: PayPalPaymentExperienceProfileRealtimeScope, ReadOnly: true, OwnerConfirmed: true, ScopeAcknowledged: true}},
		{name: "write operation", query: validPayPalPaymentExperienceProfileDetailReadQuery(), permission: PayPalPaymentExperienceProfileDetailReadPermission{Operation: PayPalPaymentExperienceProfileDetailOperation, ExactOAuthScope: PayPalPaymentExperienceProfileDetailScope, OwnerConfirmed: true, ScopeAcknowledged: true}},
		{name: "missing owner confirmation", query: validPayPalPaymentExperienceProfileDetailReadQuery(), permission: PayPalPaymentExperienceProfileDetailReadPermission{Operation: PayPalPaymentExperienceProfileDetailOperation, ExactOAuthScope: PayPalPaymentExperienceProfileDetailScope, ReadOnly: true, ScopeAcknowledged: true}},
		{name: "missing write-capable scope acknowledgement", query: validPayPalPaymentExperienceProfileDetailReadQuery(), permission: PayPalPaymentExperienceProfileDetailReadPermission{Operation: PayPalPaymentExperienceProfileDetailOperation, ExactOAuthScope: PayPalPaymentExperienceProfileDetailScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "arbitrary profile ID", query: PayPalPaymentExperienceProfileDetailReadQuery{ProfileID: "REAL-PROFILE-ID"}, permission: valid},
		{name: "profile ID whitespace", query: PayPalPaymentExperienceProfileDetailReadQuery{ProfileID: " " + PayPalPaymentExperienceProfileDetailID}, permission: valid},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPaymentExperienceProfileDetailReadProvider{raw: syntheticPayPalPaymentExperienceProfileDetailRaw()}
			service := newTestPayPalPaymentExperienceProfileDetailReadService(provider)
			_, err := service.Show(context.Background(), testCase.query, testCase.permission)
			if testCase.name == "arbitrary profile ID" || testCase.name == "profile ID whitespace" {
				if !errors.Is(err, ErrPayPalPaymentExperienceProfileDetailQuery) {
					t.Fatalf("Show error = %v, want exact-ID rejection", err)
				}
			} else if !errors.Is(err, ErrPayPalPaymentExperienceProfileDetailPermission) {
				t.Fatalf("Show error = %v, want permission rejection", err)
			}
			if provider.calls != 0 {
				t.Fatalf("provider calls = %d, want no call after invalid permission/query", provider.calls)
			}
		})
	}
}

func TestPayPalPaymentExperienceProfileDetailReadRejectsMalformedOrExpandedProviderData(t *testing.T) {
	valid := syntheticPayPalPaymentExperienceProfileDetailRaw()
	longName := strings.Repeat("n", 51)
	longLogo := strings.Repeat("l", 128)
	longURL := strings.Repeat("u", 128)
	longLink := strings.Repeat("x", 2049)
	tests := []struct {
		name   string
		mutate func(*PayPalPaymentExperienceProfileRaw)
	}{
		{name: "wrong profile ID", mutate: func(raw *PayPalPaymentExperienceProfileRaw) { raw.ID = "REAL-PROFILE-ID" }},
		{name: "missing profile name", mutate: func(raw *PayPalPaymentExperienceProfileRaw) { raw.Name = "" }},
		{name: "oversized profile name", mutate: func(raw *PayPalPaymentExperienceProfileRaw) { raw.Name = longName }},
		{name: "oversized logo URL", mutate: func(raw *PayPalPaymentExperienceProfileRaw) { raw.LogoImage = longLogo }},
		{name: "oversized return URL", mutate: func(raw *PayPalPaymentExperienceProfileRaw) { raw.PendingURL = longURL }},
		{name: "oversized hidden mutation link", mutate: func(raw *PayPalPaymentExperienceProfileRaw) { raw.MutationLinks = []string{longLink} }},
		{name: "invalid profile settings", mutate: func(raw *PayPalPaymentExperienceProfileRaw) { raw.UserAction = "CAPTURE" }},
		{name: "too many hidden links", mutate: func(raw *PayPalPaymentExperienceProfileRaw) { raw.MutationLinks = make([]string, 11) }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			raw := valid
			testCase.mutate(&raw)
			service := newTestPayPalPaymentExperienceProfileDetailReadService(&fakePayPalPaymentExperienceProfileDetailReadProvider{raw: raw})
			_, err := service.Show(context.Background(), validPayPalPaymentExperienceProfileDetailReadQuery(), validPayPalPaymentExperienceProfileDetailReadPermission())
			if !errors.Is(err, ErrPayPalPaymentExperienceProfileDetailResult) {
				t.Fatalf("Show error = %v, want safe-result rejection", err)
			}
		})
	}
}

func TestPayPalPaymentExperienceProfileDetailReadFailsClosedOnProviderErrorAndCancellation(t *testing.T) {
	service := newTestPayPalPaymentExperienceProfileDetailReadService(&fakePayPalPaymentExperienceProfileDetailReadProvider{err: errors.New("private provider response")})
	_, err := service.Show(context.Background(), validPayPalPaymentExperienceProfileDetailReadQuery(), validPayPalPaymentExperienceProfileDetailReadPermission())
	if !errors.Is(err, ErrPayPalPaymentExperienceProfileDetailProvider) {
		t.Fatalf("provider error = %v, want unavailable", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &fakePayPalPaymentExperienceProfileDetailReadProvider{raw: syntheticPayPalPaymentExperienceProfileDetailRaw()}
	service = newTestPayPalPaymentExperienceProfileDetailReadService(provider)
	_, err = service.Show(ctx, validPayPalPaymentExperienceProfileDetailReadQuery(), validPayPalPaymentExperienceProfileDetailReadPermission())
	if !errors.Is(err, ErrPayPalPaymentExperienceProfileDetailProvider) || provider.calls != 0 {
		t.Fatalf("cancelled read error/calls = %v/%d, want unavailable with no provider call", err, provider.calls)
	}
}

func validPayPalPaymentExperienceProfileDetailReadPermission() PayPalPaymentExperienceProfileDetailReadPermission {
	return PayPalPaymentExperienceProfileDetailReadPermission{
		Operation:       PayPalPaymentExperienceProfileDetailOperation,
		ExactOAuthScope: PayPalPaymentExperienceProfileDetailScope,
		ReadOnly:        true, OwnerConfirmed: true, ScopeAcknowledged: true,
	}
}

func validPayPalPaymentExperienceProfileDetailReadQuery() PayPalPaymentExperienceProfileDetailReadQuery {
	return PayPalPaymentExperienceProfileDetailReadQuery{ProfileID: PayPalPaymentExperienceProfileDetailID}
}

func newTestPayPalPaymentExperienceProfileDetailReadService(provider paypalPaymentExperienceProfileDetailReadProvider) *PayPalPaymentExperienceProfileDetailReadService {
	return &PayPalPaymentExperienceProfileDetailReadService{
		provider: provider,
		now:      func() time.Time { return time.Date(2026, 11, 6, 14, 0, 0, 0, time.UTC) },
	}
}

func syntheticPayPalPaymentExperienceProfileDetailRaw() PayPalPaymentExperienceProfileRaw {
	showShipping := 0
	useRequestAddress := 1
	return PayPalPaymentExperienceProfileRaw{
		ID:        PayPalPaymentExperienceProfileDetailID,
		Name:      "Private synthetic profile name",
		Temporary: false, LandingPageType: "login", UserAction: "COMMIT",
		NoShipping: &showShipping, AddressOverride: &useRequestAddress, LocaleCode: "US",
		BrandName:     "Private synthetic brand",
		LogoImage:     "https://example.test/private-logo.png",
		PendingURL:    "https://example.test/private-return",
		MutationLinks: []string{"https://example.test/paypal/web-profiles/BHG-SYNTH-PROFILE-0001"},
	}
}

type fakePayPalPaymentExperienceProfileDetailReadProvider struct {
	raw   PayPalPaymentExperienceProfileRaw
	err   error
	calls int
	query PayPalPaymentExperienceProfileDetailProviderQuery
}

func (provider *fakePayPalPaymentExperienceProfileDetailReadProvider) ShowWebProfile(
	ctx context.Context,
	query PayPalPaymentExperienceProfileDetailProviderQuery,
) (PayPalPaymentExperienceProfileRaw, error) {
	provider.calls++
	provider.query = query
	if err := ctx.Err(); err != nil {
		return PayPalPaymentExperienceProfileRaw{}, err
	}
	if provider.err != nil {
		return PayPalPaymentExperienceProfileRaw{}, provider.err
	}
	return provider.raw, nil
}
