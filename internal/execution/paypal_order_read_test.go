package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalOrderReadReturnsBoundedRedactedSummaryAndReceipt(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	provider := &recordingPayPalOrderReadProvider{order: syntheticPayPalOrderReadSample(now)}
	service := NewPayPalOrderReadService(provider)
	service.now = func() time.Time { return now }
	got, err := service.Read(context.Background(), PayPalOrderReadQuery{OrderID: "SYNTHETICORDER001"}, permittedPayPalOrderRead())
	if err != nil {
		t.Fatalf("PayPalOrderReadService.Read(synthetic order ID) error = %v, want nil", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].OrderID != "SYNTHETICORDER001" {
		t.Fatalf("ShowOrder queries = %+v, want one exact, validated order ID", provider.queries)
	}
	if !got.SyntheticOnly || got.Permission.Operation != PayPalOrderReadOperation ||
		got.Permission.ProviderOperation != PayPalOrderReadEndpoint || got.Permission.ExactOAuthScope != PayPalOrderReadScope ||
		got.Permission.ScopeDescription == "" || got.Permission.Access != "read_only" || !got.Permission.OwnerConfirmed ||
		got.Permission.ProviderPermissionState != "not_qualified" || got.Permission.LocalExecution != "deterministic_synthetic_fake" {
		t.Fatalf("PayPal order read permission = %+v, want exact synthetic-only lookup and unqualified broader scope", got.Permission)
	}
	if got.Order.OrderReference == "" || got.Order.OrderReference == "SYNTHETICORDER001" || got.Order.Intent != "CAPTURE" ||
		got.Order.Status != "APPROVED" || !got.Order.CreateTime.Equal(now.Add(-72*time.Hour)) ||
		got.Order.UpdateTime == nil || !got.Order.UpdateTime.Equal(now.Add(-24*time.Hour)) ||
		got.Order.PurchaseUnitCount != 1 || len(got.Order.PurchaseUnits) != 1 ||
		got.Order.PurchaseUnits[0] != (PayPalOrderPurchaseUnitSummary{CurrencyCode: "USD", Amount: "42.50"}) {
		t.Fatalf("redacted order summary = %+v, want status, intent, times, count and bounded amount only", got.Order)
	}
	if got.Receipt.ReceiptID == "" || got.Receipt.ReceiptSHA256 == "" || got.Receipt.QuerySHA256 == "" || got.Receipt.ResultSHA256 == "" ||
		got.Receipt.ResultCount != 1 || got.Receipt.MaximumPurchaseUnits != PayPalOrderReadMaxUnits || got.Receipt.ProviderAttempts != 1 ||
		got.Receipt.Provider != "deterministic_synthetic_fake" || !got.Receipt.SyntheticOnly || !got.Receipt.ReadOnly ||
		got.Receipt.ExternalProviderContacted || got.Receipt.ProviderWritesAttempted ||
		got.Receipt.ProviderOperation != PayPalOrderReadEndpoint || got.Receipt.ExactOAuthScope != PayPalOrderReadScope {
		t.Fatalf("PayPal order read receipt = %+v, want response-only metadata for a no-contact, no-write read", got.Receipt)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal(PayPal order read response) error = %v, want nil", err)
	}
	for _, private := range []string{
		"SYNTHETICORDER001", "SYNTHETIC-PAYER-ID-001", "payer@example.test", "Synthetic Payer Name", "1 Fictional Way",
		"SYNTHETIC-MERCHANT-ID-001", "merchant@example.test", "synthetic-cart-reference-001", "synthetic-internal-order-001",
		"synthetic-invoice-001", "private synthetic order description", "private synthetic item name", "100 Synthetic Road",
		"private synthetic capture token", "api-m.paypal.com/v2/checkout/orders/SYNTHETICORDER001/capture", "payment_source", "payer_id",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized PayPal order summary exposed %q, want order/payer/payment details and links redacted", private)
		}
	}
}

func TestPayPalOrderReadRequiresExactOperationPermission(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalOrderReadPermission
	}{
		{name: "wrong operation", permission: PayPalOrderReadPermission{Operation: "paypal.order.capture", ExactOAuthScope: PayPalOrderReadScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong scope", permission: PayPalOrderReadPermission{Operation: PayPalOrderReadOperation, ExactOAuthScope: "https://uri.paypal.com/services/payments/orders/deprecating-jssdk-migration-for-limited-merchants", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read-only", permission: PayPalOrderReadPermission{Operation: PayPalOrderReadOperation, ExactOAuthScope: PayPalOrderReadScope, OwnerConfirmed: true}},
		{name: "not owner-confirmed", permission: PayPalOrderReadPermission{Operation: PayPalOrderReadOperation, ExactOAuthScope: PayPalOrderReadScope, ReadOnly: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingPayPalOrderReadProvider{order: syntheticPayPalOrderReadSample(time.Now().UTC())}
			service := NewPayPalOrderReadService(provider)
			_, err := service.Read(context.Background(), PayPalOrderReadQuery{OrderID: "SYNTHETICORDER001"}, testCase.permission)
			if !errors.Is(err, ErrPayPalOrderReadPermission) {
				t.Fatalf("PayPalOrderReadService.Read(permission=%+v) error = %v, want ErrPayPalOrderReadPermission", testCase.permission, err)
			}
			if len(provider.queries) != 0 {
				t.Errorf("ShowOrder calls with invalid permission = %d, want zero", len(provider.queries))
			}
		})
	}
}

func TestPayPalOrderReadRejectsMalformedOrderIDBeforeProviderCall(t *testing.T) {
	for _, orderID := range []string{"", "lowercaseorder", "ID/../../../capture", "1234567890123456789012345678901234567", "SYNTHETIC ORDER"} {
		provider := &recordingPayPalOrderReadProvider{}
		service := NewPayPalOrderReadService(provider)
		_, err := service.Read(context.Background(), PayPalOrderReadQuery{OrderID: orderID}, permittedPayPalOrderRead())
		if !errors.Is(err, ErrPayPalOrderReadQuery) {
			t.Errorf("PayPalOrderReadService.Read(orderID=%q) error = %v, want ErrPayPalOrderReadQuery", orderID, err)
		}
		if len(provider.queries) != 0 {
			t.Errorf("ShowOrder calls for malformed orderID %q = %d, want zero", orderID, len(provider.queries))
		}
	}
}

func TestPayPalOrderReadRetriesOnlyTransientReads(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	t.Run("transient lookup retries once", func(t *testing.T) {
		provider := &recordingPayPalOrderReadProvider{
			errors: []error{payPalOrderReadError{retryable: true}},
			order:  syntheticPayPalOrderReadSample(now),
		}
		service := NewPayPalOrderReadService(provider)
		service.now = func() time.Time { return now }
		got, err := service.Read(context.Background(), PayPalOrderReadQuery{OrderID: "SYNTHETICORDER001"}, permittedPayPalOrderRead())
		if err != nil {
			t.Fatalf("PayPalOrderReadService.Read(transient failure) error = %v, want successful read retry", err)
		}
		if len(provider.queries) != 2 || got.Receipt.ProviderAttempts != 2 {
			t.Fatalf("ShowOrder calls/receipt attempts = %d/%d, want exactly two read attempts", len(provider.queries), got.Receipt.ProviderAttempts)
		}
	})
	t.Run("non-retryable failure stops", func(t *testing.T) {
		provider := &recordingPayPalOrderReadProvider{errors: []error{payPalOrderReadError{retryable: false}}}
		service := NewPayPalOrderReadService(provider)
		service.now = func() time.Time { return now }
		_, err := service.Read(context.Background(), PayPalOrderReadQuery{OrderID: "SYNTHETICORDER001"}, permittedPayPalOrderRead())
		if !errors.Is(err, ErrPayPalOrderReadProvider) {
			t.Fatalf("PayPalOrderReadService.Read(non-retryable failure) error = %v, want ErrPayPalOrderReadProvider", err)
		}
		if len(provider.queries) != 1 {
			t.Errorf("ShowOrder calls after non-retryable failure = %d, want one", len(provider.queries))
		}
	})
}

func TestPayPalOrderReadRejectsMalformedOrOverLimitProviderResults(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	valid := syntheticPayPalOrderReadSample(now)
	wrongID := syntheticPayPalOrderReadSample(now)
	wrongID.ID = "SYNTHETICORDER999"
	badStatus := syntheticPayPalOrderReadSample(now)
	badStatus.Status = "UNKNOWN"
	badAmount := syntheticPayPalOrderReadSample(now)
	badAmount.PurchaseUnits[0].Amount.Value = "not-an-amount"
	tooManyUnits := syntheticPayPalOrderReadSample(now)
	tooManyUnits.PurchaseUnits = make([]PayPalOrderRawPurchaseUnit, PayPalOrderReadMaxUnits+1)
	tests := []struct {
		name  string
		order PayPalOrderRaw
	}{
		{name: "provider returned another order", order: wrongID},
		{name: "unrecognized status", order: badStatus},
		{name: "malformed amount", order: badAmount},
		{name: "more than ten purchase units", order: tooManyUnits},
		{name: "missing purchase units", order: PayPalOrderRaw{ID: valid.ID, Intent: valid.Intent, Status: valid.Status, CreateTime: valid.CreateTime}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingPayPalOrderReadProvider{order: testCase.order}
			service := NewPayPalOrderReadService(provider)
			service.now = func() time.Time { return now }
			_, err := service.Read(context.Background(), PayPalOrderReadQuery{OrderID: "SYNTHETICORDER001"}, permittedPayPalOrderRead())
			if !errors.Is(err, ErrPayPalOrderReadResult) {
				t.Fatalf("PayPalOrderReadService.Read(provider response=%s) error = %v, want ErrPayPalOrderReadResult", testCase.name, err)
			}
		})
	}
}

func TestPayPalOrderReadSyntheticProviderOnlyReturnsKnownFixture(t *testing.T) {
	service := NewSyntheticPayPalOrderReadService()
	_, err := service.Read(context.Background(), PayPalOrderReadQuery{OrderID: PayPalOrderSyntheticFixtureID}, permittedPayPalOrderRead())
	if err != nil {
		t.Fatalf("Read(known synthetic fixture) error = %v, want nil", err)
	}
	_, err = service.Read(context.Background(), PayPalOrderReadQuery{OrderID: "OTHERORDER001"}, permittedPayPalOrderRead())
	if !errors.Is(err, ErrPayPalOrderReadNotFound) {
		t.Fatalf("Read(unknown local order ID) error = %v, want ErrPayPalOrderReadNotFound", err)
	}
}

func permittedPayPalOrderRead() PayPalOrderReadPermission {
	return PayPalOrderReadPermission{Operation: PayPalOrderReadOperation, ExactOAuthScope: PayPalOrderReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func syntheticPayPalOrderReadSample(now time.Time) PayPalOrderRaw {
	created := now.Add(-72 * time.Hour)
	updated := now.Add(-24 * time.Hour)
	return PayPalOrderRaw{
		ID: PayPalOrderSyntheticFixtureID, Intent: "CAPTURE", Status: "APPROVED", CreateTime: created, UpdateTime: &updated,
		PurchaseUnits: []PayPalOrderRawPurchaseUnit{{
			Amount:      PayPalOrderRawAmount{CurrencyCode: "USD", Value: "42.50"},
			ReferenceID: "synthetic-cart-reference-001", CustomID: "synthetic-internal-order-001", InvoiceID: "synthetic-invoice-001",
			PayeeID: "SYNTHETIC-MERCHANT-ID-001", PayeeEmail: "merchant@example.test", Description: "private synthetic order description",
			ItemDescriptions: []string{"private synthetic item name"}, ShippingAddress: "100 Synthetic Road, Example City",
			PaymentDetails: "private synthetic capture token",
		}},
		PayerID: "SYNTHETIC-PAYER-ID-001", PayerEmail: "payer@example.test", PayerName: "Synthetic Payer Name",
		PayerAddress: "1 Fictional Way, Example City", PaymentSource: "private synthetic payment source",
		ApprovalURL: "https://example.test/approve/SYNTHETICORDER001", HATEOASLinks: []string{"private action link"},
	}
}

type recordingPayPalOrderReadProvider struct {
	queries []PayPalOrderProviderQuery
	errors  []error
	order   PayPalOrderRaw
}

func (provider *recordingPayPalOrderReadProvider) ShowOrder(_ context.Context, query PayPalOrderProviderQuery) (PayPalOrderRaw, error) {
	provider.queries = append(provider.queries, query)
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalOrderRaw{}, err
		}
	}
	return provider.order, nil
}

type payPalOrderReadError struct {
	retryable bool
}

func (err payPalOrderReadError) Error() string {
	return "synthetic order read error"
}

func (err payPalOrderReadError) ReadRetryable() bool {
	return err.retryable
}
