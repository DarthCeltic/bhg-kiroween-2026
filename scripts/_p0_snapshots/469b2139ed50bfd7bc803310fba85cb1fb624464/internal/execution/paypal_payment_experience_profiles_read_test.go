package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalPaymentExperienceProfilesReadReturnsBoundedRedactedSyntheticResult(t *testing.T) {
	service := NewSyntheticPayPalPaymentExperienceProfilesReadService()
	service.now = func() time.Time { return time.Date(2026, 11, 6, 12, 30, 0, 0, time.UTC) }
	result, err := service.List(context.Background(), PayPalPaymentExperienceProfilesListQuery{}, validPayPalPaymentExperienceProfilesReadPermission())
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "known" || !result.SyntheticOnly || len(result.Profiles) != 2 {
		t.Fatalf("result state/synthetic/count = %q/%v/%d", result.State, result.SyntheticOnly, len(result.Profiles))
	}
	if result.Permission.Operation != PayPalPaymentExperienceProfileListOperation ||
		result.Permission.ProviderOperation != PayPalPaymentExperienceProfileListEndpoint ||
		!equalStrings(result.Permission.OAuthScopeAlternatives, payPalPaymentExperienceProfileScopeAlternatives()) ||
		!strings.Contains(result.Permission.ScopeDescription, "internal clients only") ||
		!strings.Contains(result.Permission.ScopeDescription, "real-time payment intents") ||
		result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("permission receipt = %+v", result.Permission)
	}
	if result.Profiles[0].ProfileID != "BHG-SYNTH-PROFILE-0001" || result.Profiles[0].Temporary ||
		result.Profiles[0].LandingPageType != "login" || result.Profiles[0].PaymentAction != "commit" ||
		result.Profiles[0].ShippingAddressMode != "display" || result.Profiles[0].AddressOverrideMode != "request-address" || result.Profiles[0].LocaleCode != "US" {
		t.Errorf("first safe profile projection = %+v", result.Profiles[0])
	}
	if result.Profiles[1].ProfileID != "BHG-SYNTH-PROFILE-0002" || !result.Profiles[1].Temporary ||
		result.Profiles[1].LandingPageType != "billing" || result.Profiles[1].PaymentAction != "unspecified" ||
		result.Profiles[1].ShippingAddressMode != "hide" || result.Profiles[1].AddressOverrideMode != "account-address" || result.Profiles[1].LocaleCode != "DE" {
		t.Errorf("second safe profile projection = %+v", result.Profiles[1])
	}
	if result.Receipt.ReceiptID == "" || len(result.Receipt.ReceiptSHA256) != 64 || len(result.Receipt.QuerySHA256) != 64 ||
		len(result.Receipt.ResultSHA256) != 64 || result.Receipt.ResultCount != 2 ||
		result.Receipt.MaximumResults != PayPalPaymentExperienceProfileMaxResults || result.Receipt.ProviderAttempts != 1 ||
		result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Fatalf("receipt = %+v", result.Receipt)
	}

	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded)
	for _, forbidden := range []string{
		"Private synthetic profile name", "Private second synthetic profile", "Private synthetic brand", "private-logo",
		"private-return", "MutationLinks", "mutation_links", "https://api-m.sandbox.paypal.com",
	} {
		if strings.Contains(body, forbidden) {
			t.Errorf("serialized result leaked %q: %s", forbidden, body)
		}
	}
}

func TestPayPalPaymentExperienceProfilesReadRequiresOwnerReadAndScopeAcknowledgement(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalPaymentExperienceProfilesReadPermission
	}{
		{name: "wrong operation", permission: PayPalPaymentExperienceProfilesReadPermission{Operation: "paypal.payment_experience.web_profiles.update", ReadOnly: true, OwnerConfirmed: true, ScopeAlternativesAcknowledged: true}},
		{name: "write operation", permission: PayPalPaymentExperienceProfilesReadPermission{Operation: PayPalPaymentExperienceProfileListOperation, OwnerConfirmed: true, ScopeAlternativesAcknowledged: true}},
		{name: "no owner confirmation", permission: PayPalPaymentExperienceProfilesReadPermission{Operation: PayPalPaymentExperienceProfileListOperation, ReadOnly: true, ScopeAlternativesAcknowledged: true}},
		{name: "no broad-scope acknowledgement", permission: PayPalPaymentExperienceProfilesReadPermission{Operation: PayPalPaymentExperienceProfileListOperation, ReadOnly: true, OwnerConfirmed: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPaymentExperienceProfilesReadProvider{profiles: syntheticPayPalPaymentExperienceProfileFixtures()}
			service := newTestPayPalPaymentExperienceProfilesReadService(provider)
			_, err := service.List(context.Background(), PayPalPaymentExperienceProfilesListQuery{}, testCase.permission)
			if !errors.Is(err, ErrPayPalPaymentExperienceProfilesPermission) {
				t.Fatalf("List error = %v, want permission denial", err)
			}
			if provider.calls != 0 {
				t.Fatalf("provider calls = %d, want none before permission passes", provider.calls)
			}
		})
	}
}

func TestPayPalPaymentExperienceProfilesReadRejectsMalformedOrUnboundedProviderResult(t *testing.T) {
	valid := syntheticPayPalPaymentExperienceProfileFixtures()
	tests := []struct {
		name     string
		profiles []PayPalPaymentExperienceProfileRaw
	}{
		{name: "empty response", profiles: nil},
		{name: "too many profiles", profiles: append(append([]PayPalPaymentExperienceProfileRaw{}, valid...), make([]PayPalPaymentExperienceProfileRaw, PayPalPaymentExperienceProfileMaxResults-len(valid)+1)...)},
		{name: "duplicate profile ID", profiles: []PayPalPaymentExperienceProfileRaw{valid[0], valid[0]}},
		{name: "unknown profile ID", profiles: []PayPalPaymentExperienceProfileRaw{{ID: "merchant-real-profile-123", LandingPageType: "login", NoShipping: payPalProfileIntPointer(0), AddressOverride: payPalProfileIntPointer(0), LocaleCode: "US"}}},
		{name: "unknown landing page", profiles: []PayPalPaymentExperienceProfileRaw{{ID: "BHG-SYNTH-PROFILE-0001", LandingPageType: "checkout", NoShipping: payPalProfileIntPointer(0), AddressOverride: payPalProfileIntPointer(0), LocaleCode: "US"}}},
		{name: "unsupported action", profiles: []PayPalPaymentExperienceProfileRaw{{ID: "BHG-SYNTH-PROFILE-0001", LandingPageType: "login", UserAction: "CAPTURE", NoShipping: payPalProfileIntPointer(0), AddressOverride: payPalProfileIntPointer(0), LocaleCode: "US"}}},
		{name: "invalid shipping mode", profiles: []PayPalPaymentExperienceProfileRaw{{ID: "BHG-SYNTH-PROFILE-0001", LandingPageType: "login", NoShipping: payPalProfileIntPointer(3), AddressOverride: payPalProfileIntPointer(0), LocaleCode: "US"}}},
		{name: "invalid address override", profiles: []PayPalPaymentExperienceProfileRaw{{ID: "BHG-SYNTH-PROFILE-0001", LandingPageType: "login", NoShipping: payPalProfileIntPointer(0), AddressOverride: payPalProfileIntPointer(2), LocaleCode: "US"}}},
		{name: "missing input scope state", profiles: []PayPalPaymentExperienceProfileRaw{{ID: "BHG-SYNTH-PROFILE-0001", LandingPageType: "login", AddressOverride: payPalProfileIntPointer(0), LocaleCode: "US"}}},
		{name: "unsupported locale", profiles: []PayPalPaymentExperienceProfileRaw{{ID: "BHG-SYNTH-PROFILE-0001", LandingPageType: "login", NoShipping: payPalProfileIntPointer(0), AddressOverride: payPalProfileIntPointer(0), LocaleCode: "zz_ZZ"}}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestPayPalPaymentExperienceProfilesReadService(&fakePayPalPaymentExperienceProfilesReadProvider{profiles: testCase.profiles})
			_, err := service.List(context.Background(), PayPalPaymentExperienceProfilesListQuery{}, validPayPalPaymentExperienceProfilesReadPermission())
			if !errors.Is(err, ErrPayPalPaymentExperienceProfilesResult) {
				t.Fatalf("List error = %v, want fail-closed result error", err)
			}
		})
	}
}

func TestPayPalPaymentExperienceProfilesReadFailsClosedOnProviderErrorAndCancelledContext(t *testing.T) {
	service := newTestPayPalPaymentExperienceProfilesReadService(&fakePayPalPaymentExperienceProfilesReadProvider{err: errors.New("private provider response")})
	_, err := service.List(context.Background(), PayPalPaymentExperienceProfilesListQuery{}, validPayPalPaymentExperienceProfilesReadPermission())
	if !errors.Is(err, ErrPayPalPaymentExperienceProfilesProvider) {
		t.Fatalf("provider error = %v, want provider unavailable", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service = newTestPayPalPaymentExperienceProfilesReadService(&fakePayPalPaymentExperienceProfilesReadProvider{profiles: syntheticPayPalPaymentExperienceProfileFixtures()})
	_, err = service.List(ctx, PayPalPaymentExperienceProfilesListQuery{}, validPayPalPaymentExperienceProfilesReadPermission())
	if !errors.Is(err, ErrPayPalPaymentExperienceProfilesProvider) {
		t.Fatalf("cancelled-context error = %v, want provider unavailable", err)
	}
}

func TestPayPalPaymentExperienceProfilesReadRejectsCallerLimitChanges(t *testing.T) {
	service := NewSyntheticPayPalPaymentExperienceProfilesReadService()
	_, err := service.List(context.Background(), PayPalPaymentExperienceProfilesListQuery{MaximumResults: 21}, validPayPalPaymentExperienceProfilesReadPermission())
	if !errors.Is(err, ErrPayPalPaymentExperienceProfilesResult) {
		t.Fatalf("oversized query error = %v, want result rejection", err)
	}
}

func validPayPalPaymentExperienceProfilesReadPermission() PayPalPaymentExperienceProfilesReadPermission {
	return PayPalPaymentExperienceProfilesReadPermission{
		Operation: PayPalPaymentExperienceProfileListOperation, ReadOnly: true,
		OwnerConfirmed: true, ScopeAlternativesAcknowledged: true,
	}
}

func newTestPayPalPaymentExperienceProfilesReadService(provider paypalPaymentExperienceProfilesReadProvider) *PayPalPaymentExperienceProfilesReadService {
	return &PayPalPaymentExperienceProfilesReadService{
		provider: provider,
		now:      func() time.Time { return time.Date(2026, 11, 6, 12, 30, 0, 0, time.UTC) },
	}
}

type fakePayPalPaymentExperienceProfilesReadProvider struct {
	profiles []PayPalPaymentExperienceProfileRaw
	err      error
	calls    int
	query    PayPalPaymentExperienceProfileProviderQuery
}

func (provider *fakePayPalPaymentExperienceProfilesReadProvider) ListWebProfiles(
	ctx context.Context,
	query PayPalPaymentExperienceProfileProviderQuery,
) ([]PayPalPaymentExperienceProfileRaw, error) {
	provider.calls++
	provider.query = query
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if provider.err != nil {
		return nil, provider.err
	}
	return provider.profiles, nil
}

func syntheticPayPalPaymentExperienceProfileFixtures() []PayPalPaymentExperienceProfileRaw {
	showShipping := 0
	useRequestAddress := 1
	return []PayPalPaymentExperienceProfileRaw{{
		ID: "BHG-SYNTH-PROFILE-0001", Name: "private synthetic name", Temporary: false,
		LandingPageType: "login", UserAction: "COMMIT", NoShipping: &showShipping,
		AddressOverride: &useRequestAddress, LocaleCode: "US", BrandName: "private synthetic brand",
		LogoImage: "https://example.test/private-logo.png", PendingURL: "https://example.test/private-return",
		MutationLinks: []string{"https://api-m.sandbox.paypal.com/v1/payment-experience/web-profiles/BHG-SYNTH-PROFILE-0001"},
	}}
}

func payPalProfileIntPointer(value int) *int { return &value }

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
