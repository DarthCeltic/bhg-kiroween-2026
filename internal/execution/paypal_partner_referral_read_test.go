package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakePayPalPartnerReferralReadProvider struct {
	result PayPalPartnerReferralRaw
	err    error
	calls  int
	query  PayPalPartnerReferralProviderQuery
}

func (provider *fakePayPalPartnerReferralReadProvider) ShowPartnerReferral(
	_ context.Context,
	query PayPalPartnerReferralProviderQuery,
) (PayPalPartnerReferralRaw, error) {
	provider.calls++
	provider.query = query
	return provider.result, provider.err
}

func partnerReferralPermission() PayPalPartnerReferralReadPermission {
	return PayPalPartnerReferralReadPermission{
		Operation: PayPalPartnerReferralShowOperation, ExactOAuthScope: PayPalPartnerReferralReadScope,
		ReadOnly: true, OwnerConfirmed: true, ScopeAcknowledged: true,
	}
}

func syntheticPartnerReferralRaw() PayPalPartnerReferralRaw {
	return PayPalPartnerReferralRaw{
		PartnerReferralID: PayPalPartnerReferralSyntheticID,
		SubmitterPayerID:  "PRIVATE-SYNTHETIC-PAYER-001",
		SubmitterClientID: "PRIVATE-SYNTHETIC-CLIENT-001",
		ReferralData: PayPalPartnerReferralRawData{
			BusinessEntityPresent: true,
			IndividualOwners:      []string{"PRIVATE-SYNTHETIC-OWNER-NAME-001"},
			BusinessNames:         []string{"PRIVATE-SYNTHETIC-BUSINESS-NAME-001"},
			Emails:                []string{"private-owner@example.test", "private-business@example.test"},
			Addresses:             []string{"PRIVATE-SYNTHETIC-ADDRESS-001"}, Phones: []string{"PRIVATE-SYNTHETIC-PHONE-001"},
			Documents:            []string{"PRIVATE-SYNTHETIC-DOCUMENT-001"},
			FinancialInstruments: []string{"PRIVATE-SYNTHETIC-BANK-001"},
			Operations:           []string{"PRIVATE-SYNTHETIC-PAYOUTS-OPERATION"},
			Products:             []string{"PRIVATE-SYNTHETIC-PPCP-PRODUCT"},
			Capabilities:         []string{"PRIVATE-SYNTHETIC-VAULTING-CAPABILITY"},
			LegalConsents:        []string{"PRIVATE-SYNTHETIC-SHARE-DATA-CONSENT"},
		},
		Links: []PayPalPartnerReferralRawLink{
			{Href: "https://api-m.sandbox.paypal.com/private/referral", Rel: "self", Method: "GET"},
			{Href: "https://www.sandbox.paypal.com/private/onboarding", Rel: "action_url", Method: "GET"},
			{Href: "https://api-m.sandbox.paypal.com/private/referral", Rel: "replace", Method: "PUT"},
		},
	}
}

func TestPayPalPartnerReferralReadProjectsRedactedShapeAndSeparatesScopeAuthority(t *testing.T) {
	provider := &fakePayPalPartnerReferralReadProvider{result: syntheticPartnerReferralRaw()}
	service := newPayPalPartnerReferralReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 6, 14, 0, 0, 0, time.UTC) }
	result, err := service.Show(context.Background(), partnerReferralPermission())
	if err != nil {
		t.Fatal(err)
	}
	if provider.calls != 1 || provider.query.PartnerReferralID != PayPalPartnerReferralSyntheticID {
		t.Fatalf("provider calls/query = %d/%+v", provider.calls, provider.query)
	}
	if result.State != "synthetic_fixture" || !result.SyntheticOnly || !strings.Contains(result.Disclosure, "not a live referral") ||
		result.Referral.ReferenceAlias != PayPalPartnerReferralSyntheticID ||
		!result.Referral.ReferralDataPresent || !result.Referral.BusinessEntityPresent || result.Referral.IndividualOwnerRecordCount != 1 ||
		result.Referral.BusinessNameRecordCount != 1 || result.Referral.ContactRecordCount != 2 || result.Referral.AddressRecordCount != 1 ||
		result.Referral.PhoneRecordCount != 1 || result.Referral.DocumentRecordCount != 1 || result.Referral.FinancialInstrumentCount != 1 ||
		result.Referral.OperationRecordCount != 1 || result.Referral.ProductRecordCount != 1 || result.Referral.CapabilityRecordCount != 1 ||
		result.Referral.LegalConsentRecordCount != 1 || result.Referral.LinkCount != 3 {
		t.Fatalf("projection does not preserve bounded shape metadata: %+v", result.Referral)
	}
	permission := result.Permission
	if permission.Operation != PayPalPartnerReferralShowOperation || permission.ProviderOperation != PayPalPartnerReferralShowEndpoint ||
		permission.ExactOAuthScope != PayPalPartnerReferralReadScope || permission.OperationAccess != "read_only" ||
		permission.ScopeAccess != "readwrite" || !permission.ScopeWriteCapable || !permission.OwnerConfirmed ||
		!permission.ScopeAcknowledged || permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("operation/scope authority was conflated: %+v", permission)
	}
	if result.Receipt.Operation != PayPalPartnerReferralShowOperation || result.Receipt.ExactOAuthScope != PayPalPartnerReferralReadScope ||
		!result.Receipt.ReadOnly || !result.Receipt.ScopeWriteCapable || !result.Receipt.SyntheticOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted || result.Receipt.QuerySHA256 == "" ||
		result.Receipt.ResultSHA256 == "" || result.Receipt.ReceiptSHA256 == "" {
		t.Fatalf("receipt does not retain safe operation boundary: %+v", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{
		"PRIVATE-SYNTHETIC-PAYER-001", "PRIVATE-SYNTHETIC-CLIENT-001", "PRIVATE-SYNTHETIC-OWNER-NAME-001",
		"PRIVATE-SYNTHETIC-BUSINESS-NAME-001", "private-owner@example.test", "PRIVATE-SYNTHETIC-ADDRESS-001",
		"PRIVATE-SYNTHETIC-PHONE-001", "PRIVATE-SYNTHETIC-DOCUMENT-001", "PRIVATE-SYNTHETIC-BANK-001",
		"PRIVATE-SYNTHETIC-PAYOUTS-OPERATION", "PRIVATE-SYNTHETIC-PPCP-PRODUCT", "PRIVATE-SYNTHETIC-VAULTING-CAPABILITY",
		"PRIVATE-SYNTHETIC-SHARE-DATA-CONSENT", "api-m.sandbox.paypal.com", "www.sandbox.paypal.com", "action_url", "replace",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("response leaked private fixture value %q", private)
		}
	}
}

func TestPayPalPartnerReferralReadPermissionMustBeExactBeforeProviderRead(t *testing.T) {
	tests := []struct {
		name   string
		change func(*PayPalPartnerReferralReadPermission)
	}{
		{name: "wrong operation", change: func(permission *PayPalPartnerReferralReadPermission) {
			permission.Operation = "paypal.partner_referrals.create"
		}},
		{name: "wrong scope", change: func(permission *PayPalPartnerReferralReadPermission) {
			permission.ExactOAuthScope = "https://uri.paypal.com/services/payments/payment"
		}},
		{name: "not a read", change: func(permission *PayPalPartnerReferralReadPermission) { permission.ReadOnly = false }},
		{name: "no owner confirmation", change: func(permission *PayPalPartnerReferralReadPermission) { permission.OwnerConfirmed = false }},
		{name: "scope risk not acknowledged", change: func(permission *PayPalPartnerReferralReadPermission) { permission.ScopeAcknowledged = false }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPartnerReferralReadProvider{result: syntheticPartnerReferralRaw()}
			service := newPayPalPartnerReferralReadService(provider)
			permission := partnerReferralPermission()
			testCase.change(&permission)
			if _, err := service.Show(context.Background(), permission); !errors.Is(err, ErrPayPalPartnerReferralPermission) {
				t.Fatalf("Show error = %v, want permission denial", err)
			}
			if provider.calls != 0 {
				t.Fatalf("provider calls = %d, want no call before exact consent", provider.calls)
			}
		})
	}
}

func TestPayPalPartnerReferralReadFailsClosedOnMalformedOrUnavailableResults(t *testing.T) {
	tests := []struct {
		name   string
		result PayPalPartnerReferralRaw
		err    error
		want   error
	}{
		{name: "mismatched referral ID", result: func() PayPalPartnerReferralRaw {
			raw := syntheticPartnerReferralRaw()
			raw.PartnerReferralID = "REAL-REFERRAL-ID"
			return raw
		}(), want: ErrPayPalPartnerReferralResult},
		{name: "empty referral shape", result: PayPalPartnerReferralRaw{PartnerReferralID: PayPalPartnerReferralSyntheticID}, want: ErrPayPalPartnerReferralResult},
		{name: "empty record marker", result: func() PayPalPartnerReferralRaw {
			raw := syntheticPartnerReferralRaw()
			raw.ReferralData.Documents[0] = " "
			return raw
		}(), want: ErrPayPalPartnerReferralResult},
		{name: "too many detail records", result: func() PayPalPartnerReferralRaw {
			raw := syntheticPartnerReferralRaw()
			raw.ReferralData.Documents = make([]string, PayPalPartnerReferralMaxRecords+1)
			return raw
		}(), want: ErrPayPalPartnerReferralResult},
		{name: "too many links", result: func() PayPalPartnerReferralRaw {
			raw := syntheticPartnerReferralRaw()
			raw.Links = make([]PayPalPartnerReferralRawLink, PayPalPartnerReferralMaxLinks+1)
			return raw
		}(), want: ErrPayPalPartnerReferralResult},
		{name: "malformed link", result: func() PayPalPartnerReferralRaw {
			raw := syntheticPartnerReferralRaw()
			raw.Links[0].Href = ""
			return raw
		}(), want: ErrPayPalPartnerReferralResult},
		{name: "provider error", result: syntheticPartnerReferralRaw(), err: errors.New("private provider detail"), want: ErrPayPalPartnerReferralProvider},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPartnerReferralReadProvider{result: testCase.result, err: testCase.err}
			service := newPayPalPartnerReferralReadService(provider)
			if _, err := service.Show(context.Background(), partnerReferralPermission()); !errors.Is(err, testCase.want) {
				t.Fatalf("Show error = %v, want %v", err, testCase.want)
			}
		})
	}

	provider := &fakePayPalPartnerReferralReadProvider{result: syntheticPartnerReferralRaw()}
	service := newPayPalPartnerReferralReadService(provider)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.Show(canceled, partnerReferralPermission()); !errors.Is(err, ErrPayPalPartnerReferralProvider) {
		t.Fatalf("canceled read error = %v, want unavailable", err)
	}
	if provider.calls != 0 {
		t.Fatalf("canceled read reached provider %d times", provider.calls)
	}
}
