package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSyntheticPayPalAuthorizationReadIsBoundedAndRedacted(t *testing.T) {
	created := time.Date(2026, time.November, 2, 10, 30, 0, 0, time.UTC)
	service := &PayPalAuthorizationReadService{
		provider: syntheticPayPalAuthorizationReadProvider{},
		now:      func() time.Time { return created.Add(time.Hour) },
	}
	result, err := service.Show(context.Background(), PayPalAuthorizationShowQuery{AuthorizationID: PayPalAuthorizationSyntheticID}, validPayPalAuthorizationPermission())
	if err != nil {
		t.Fatalf("PayPalAuthorizationReadService.Show(synthetic authorization) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.Permission.Operation != PayPalAuthorizationShowOperation ||
		result.Permission.ProviderOperation != PayPalAuthorizationShowEndpoint ||
		result.Permission.ExactOAuthScope != PayPalPaymentAuthCaptureScope || result.Permission.Access != "read_only" ||
		!result.Permission.OwnerConfirmed || result.Permission.LocalExecution != "deterministic_synthetic_fake" ||
		result.Permission.ProviderPermissionState != "not_qualified" {
		t.Errorf("PayPalAuthorizationReadService.Show(...).Permission = %+v, want exact synthetic read-only contract and unqualified provider permission", result.Permission)
	}
	if got := result.Authorization; got.AuthorizationID != PayPalAuthorizationSyntheticID || got.Status != "CREATED" ||
		got.Amount.CurrencyCode != "USD" || got.Amount.Value != "82.50" || !got.ExpirationTime.Equal(created.Add(24*time.Hour)) ||
		!got.CreateTime.Equal(created) || !got.UpdateTime.Equal(created.Add(2*time.Minute)) {
		t.Errorf("PayPalAuthorizationReadService.Show(...).Authorization = %+v, want exact fixture fields", got)
	}
	if receipt := result.Receipt; !receipt.SyntheticOnly || !receipt.ReadOnly || receipt.ExternalProviderContacted ||
		receipt.ProviderWritesAttempted || receipt.MaximumResults != 1 || receipt.ProviderAttempts != 1 ||
		receipt.Provider != "deterministic_synthetic_fake" || receipt.Operation != PayPalAuthorizationShowOperation ||
		receipt.ProviderOperation != PayPalAuthorizationShowEndpoint || receipt.ExactOAuthScope != PayPalPaymentAuthCaptureScope ||
		receipt.QuerySHA256 == "" || receipt.ResultSHA256 == "" || receipt.ReceiptSHA256 == "" {
		t.Errorf("PayPalAuthorizationReadService.Show(...).Receipt = %+v, want bounded redacted synthetic receipt", receipt)
	}
}

func TestPayPalAuthorizationReadRejectsUnboundPermissionsAndIDs(t *testing.T) {
	provider := &recordingPayPalAuthorizationReadProvider{raw: syntheticPayPalAuthorization(t)}
	service := &PayPalAuthorizationReadService{provider: provider, now: time.Now}
	for _, testCase := range []struct {
		name       string
		query      PayPalAuthorizationShowQuery
		permission PayPalAuthorizationReadPermission
		want       error
	}{
		{name: "wrong operation", query: PayPalAuthorizationShowQuery{AuthorizationID: PayPalAuthorizationSyntheticID}, permission: PayPalAuthorizationReadPermission{Operation: "paypal.payments.authorizations.capture", ExactOAuthScope: PayPalPaymentAuthCaptureScope, ReadOnly: true, OwnerConfirmed: true}, want: ErrPayPalAuthorizationPermission},
		{name: "wrong scope", query: PayPalAuthorizationShowQuery{AuthorizationID: PayPalAuthorizationSyntheticID}, permission: PayPalAuthorizationReadPermission{Operation: PayPalAuthorizationShowOperation, ExactOAuthScope: "https://uri.paypal.com/services/payments/payment", ReadOnly: true, OwnerConfirmed: true}, want: ErrPayPalAuthorizationPermission},
		{name: "not read only", query: PayPalAuthorizationShowQuery{AuthorizationID: PayPalAuthorizationSyntheticID}, permission: PayPalAuthorizationReadPermission{Operation: PayPalAuthorizationShowOperation, ExactOAuthScope: PayPalPaymentAuthCaptureScope, OwnerConfirmed: true}, want: ErrPayPalAuthorizationPermission},
		{name: "not owner confirmed", query: PayPalAuthorizationShowQuery{AuthorizationID: PayPalAuthorizationSyntheticID}, permission: PayPalAuthorizationReadPermission{Operation: PayPalAuthorizationShowOperation, ExactOAuthScope: PayPalPaymentAuthCaptureScope, ReadOnly: true}, want: ErrPayPalAuthorizationPermission},
		{name: "arbitrary ID", query: PayPalAuthorizationShowQuery{AuthorizationID: "REAL-AUTH-123"}, permission: validPayPalAuthorizationPermission(), want: ErrPayPalAuthorizationQuery},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Show(context.Background(), testCase.query, testCase.permission)
			if !errors.Is(err, testCase.want) {
				t.Errorf("PayPalAuthorizationReadService.Show(query=%+v, permission=%+v) error = %v, want %v", testCase.query, testCase.permission, err, testCase.want)
			}
		})
	}
	if provider.calls != 0 {
		t.Errorf("PayPalAuthorizationReadService.Show(invalid query or permission) provider calls = %d, want 0", provider.calls)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.Show(canceled, PayPalAuthorizationShowQuery{AuthorizationID: PayPalAuthorizationSyntheticID}, validPayPalAuthorizationPermission()); !errors.Is(err, ErrPayPalAuthorizationProvider) {
		t.Errorf("PayPalAuthorizationReadService.Show(canceled context) error = %v, want ErrPayPalAuthorizationProvider", err)
	}
	if provider.calls != 0 {
		t.Errorf("PayPalAuthorizationReadService.Show(canceled context) provider calls = %d, want 0", provider.calls)
	}
}

func TestPayPalAuthorizationReadRejectsMalformedProviderFields(t *testing.T) {
	valid := syntheticPayPalAuthorization(t)
	for _, testCase := range []struct {
		name   string
		mutate func(*PayPalAuthorizationRaw)
	}{
		{name: "wrong ID", mutate: func(raw *PayPalAuthorizationRaw) { raw.AuthorizationID = "SYNTHETIC-AUTHORIZATION-002" }},
		{name: "unsupported status", mutate: func(raw *PayPalAuthorizationRaw) { raw.Status = "CAPTURE_NOW" }},
		{name: "invalid amount", mutate: func(raw *PayPalAuthorizationRaw) { raw.Amount.Value = "1e9" }},
		{name: "invalid currency", mutate: func(raw *PayPalAuthorizationRaw) { raw.Amount.CurrencyCode = "usd" }},
		{name: "missing expiry", mutate: func(raw *PayPalAuthorizationRaw) { raw.ExpirationTime = time.Time{} }},
		{name: "expiry before create", mutate: func(raw *PayPalAuthorizationRaw) { raw.ExpirationTime = raw.CreateTime.Add(-time.Second) }},
		{name: "update before create", mutate: func(raw *PayPalAuthorizationRaw) { raw.UpdateTime = raw.CreateTime.Add(-time.Second) }},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			raw := valid
			testCase.mutate(&raw)
			service := &PayPalAuthorizationReadService{provider: &recordingPayPalAuthorizationReadProvider{raw: raw}, now: time.Now}
			_, err := service.Show(context.Background(), PayPalAuthorizationShowQuery{AuthorizationID: PayPalAuthorizationSyntheticID}, validPayPalAuthorizationPermission())
			if !errors.Is(err, ErrPayPalAuthorizationResult) {
				t.Errorf("PayPalAuthorizationReadService.Show(malformed %s) error = %v, want ErrPayPalAuthorizationResult", testCase.name, err)
			}
		})
	}
}

func TestPayPalAuthorizationReadProjectionExcludesSensitiveAndActionFields(t *testing.T) {
	result, err := NewSyntheticPayPalAuthorizationReadService().Show(context.Background(), PayPalAuthorizationShowQuery{AuthorizationID: PayPalAuthorizationSyntheticID}, validPayPalAuthorizationPermission())
	if err != nil {
		t.Fatalf("PayPalAuthorizationReadService.Show(synthetic authorization) error = %v, want nil", err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("jsonMarshalAuthorization(result) error = %v, want nil", err)
	}
	for _, forbidden := range []string{"merchant@example.test", "SYNTHETIC-MERCHANT-001", "SYNTHETIC-INVOICE-001", "SYNTHETIC-ORDER-001", "/capture", "/void", "links", "payee_email", "merchant_id"} {
		if strings.Contains(strings.ToLower(string(encoded)), strings.ToLower(forbidden)) {
			t.Errorf("PayPalAuthorizationReadService.Show(...).JSON contains forbidden field or value %q: %s", forbidden, encoded)
		}
	}
}

func validPayPalAuthorizationPermission() PayPalAuthorizationReadPermission {
	return PayPalAuthorizationReadPermission{
		Operation: PayPalAuthorizationShowOperation, ExactOAuthScope: PayPalPaymentAuthCaptureScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
}

func syntheticPayPalAuthorization(t *testing.T) PayPalAuthorizationRaw {
	t.Helper()
	created := time.Date(2026, time.November, 2, 10, 30, 0, 0, time.UTC)
	return PayPalAuthorizationRaw{
		AuthorizationID: PayPalAuthorizationSyntheticID, Status: "CREATED",
		Amount:         PayPalAuthorizationRawMoney{CurrencyCode: "USD", Value: "82.50"},
		ExpirationTime: created.Add(24 * time.Hour), CreateTime: created, UpdateTime: created.Add(2 * time.Minute),
		InvoiceID: "SYNTHETIC-INVOICE-001", OrderID: "SYNTHETIC-ORDER-001", PayeeEmail: "merchant@example.test",
		MerchantID: "SYNTHETIC-MERCHANT-001", Links: []string{"capture", "void"},
	}
}

type recordingPayPalAuthorizationReadProvider struct {
	raw   PayPalAuthorizationRaw
	err   error
	calls int
}

func (provider *recordingPayPalAuthorizationReadProvider) ShowAuthorization(
	_ context.Context,
	query PayPalAuthorizationShowProviderQuery,
) (PayPalAuthorizationRaw, error) {
	provider.calls++
	if query.AuthorizationID != PayPalAuthorizationSyntheticID {
		return PayPalAuthorizationRaw{}, ErrPayPalAuthorizationNotFound
	}
	return provider.raw, provider.err
}
