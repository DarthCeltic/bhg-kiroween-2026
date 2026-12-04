package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSyntheticPayPalCaptureReadIsBoundedAndRedacted(t *testing.T) {
	service := NewSyntheticPayPalCaptureReadService()
	result, err := service.Show(context.Background(), PayPalCaptureShowQuery{CaptureID: PayPalCaptureSyntheticID}, validPayPalCapturePermission())
	if err != nil {
		t.Fatalf("Show(synthetic capture) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.Permission.Operation != PayPalCaptureShowOperation ||
		result.Permission.ProviderOperation != PayPalCaptureShowEndpoint ||
		result.Permission.ExactOAuthScope != PayPalPaymentAuthCaptureScope ||
		result.Permission.ScopeDescription != PayPalPaymentAuthCaptureScopeDescription ||
		result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("Show(synthetic capture) permission = %+v, want exact broad scope and unqualified merchant permission", result.Permission)
	}
	if result.Capture.CaptureID != PayPalCaptureSyntheticID || result.Capture.Status != "COMPLETED" ||
		!result.Capture.FinalCapture ||
		result.Capture.Amount != (PayPalCaptureMoneySummary{CurrencyCode: "USD", Value: "82.50"}) ||
		result.Capture.GrossAmount != (PayPalCaptureMoneySummary{CurrencyCode: "USD", Value: "82.50"}) ||
		result.Capture.PayPalFee != (PayPalCaptureMoneySummary{CurrencyCode: "USD", Value: "3.20"}) ||
		result.Capture.NetAmount != (PayPalCaptureMoneySummary{CurrencyCode: "USD", Value: "79.30"}) ||
		result.Capture.SellerProtectionStatus != "ELIGIBLE" {
		t.Fatalf("Show(synthetic capture) summary = %+v, want one allowlisted transaction summary", result.Capture)
	}
	if result.Receipt.MaximumResults != 1 || result.Receipt.ProviderAttempts != 1 ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.ExactOAuthScope != PayPalPaymentAuthCaptureScope {
		t.Fatalf("Show(synthetic capture) receipt = %+v, want one local read with no external side effects", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal capture response: %v", err)
	}
	body := string(encoded)
	for _, private := range []string{
		"merchant@example.test", "SYNTHETIC-MERCHANT", "SYNTHETIC-INVOICE", "SYNTHETIC-ORDER",
		"SYNTHETIC-AUTHORIZATION", "ITEM_NOT_RECEIVED", "UNAUTHORIZED_TRANSACTION",
		"example.test", "payee_email", "merchant_id", "invoice_id", "order_id", "links",
	} {
		if strings.Contains(body, private) {
			t.Errorf("capture response leaked %q: %s", private, body)
		}
	}
}

func TestSyntheticPayPalCaptureReadRejectsUnboundPermissionsAndIDs(t *testing.T) {
	service := NewSyntheticPayPalCaptureReadService()
	permissionCases := []struct {
		name       string
		permission PayPalCaptureReadPermission
	}{
		{name: "wrong operation", permission: PayPalCaptureReadPermission{Operation: "paypal.payments.captures.refund", ExactOAuthScope: PayPalPaymentAuthCaptureScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong scope", permission: PayPalCaptureReadPermission{Operation: PayPalCaptureShowOperation, ExactOAuthScope: "https://uri.paypal.com/services/invoicing", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read only", permission: PayPalCaptureReadPermission{Operation: PayPalCaptureShowOperation, ExactOAuthScope: PayPalPaymentAuthCaptureScope, OwnerConfirmed: true}},
		{name: "not owner confirmed", permission: PayPalCaptureReadPermission{Operation: PayPalCaptureShowOperation, ExactOAuthScope: PayPalPaymentAuthCaptureScope, ReadOnly: true}},
	}
	for _, testCase := range permissionCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Show(context.Background(), PayPalCaptureShowQuery{CaptureID: PayPalCaptureSyntheticID}, testCase.permission)
			if !errors.Is(err, ErrPayPalCapturePermission) {
				t.Fatalf("Show(permission=%+v) error = %v, want ErrPayPalCapturePermission", testCase.permission, err)
			}
		})
	}
	for _, captureID := range []string{"", "REAL-CAPTURE-001", PayPalCaptureSyntheticID + "/refund"} {
		t.Run("capture ID "+captureID, func(t *testing.T) {
			_, err := service.Show(context.Background(), PayPalCaptureShowQuery{CaptureID: captureID}, validPayPalCapturePermission())
			if !errors.Is(err, ErrPayPalCaptureQuery) {
				t.Fatalf("Show(capture_id=%q) error = %v, want ErrPayPalCaptureQuery", captureID, err)
			}
		})
	}
}

func TestPayPalCaptureReadFailsClosedOnMalformedProviderResult(t *testing.T) {
	base, err := (syntheticPayPalCaptureReadProvider{}).ShowCapture(context.Background(), PayPalCaptureShowProviderQuery{CaptureID: PayPalCaptureSyntheticID})
	if err != nil {
		t.Fatalf("load synthetic capture fixture: %v", err)
	}
	wrongID := base
	wrongID.CaptureID = "SYNTHETIC-CAPTURE-009"
	unknownStatus := base
	unknownStatus.Status = "PROCESSING_UNKNOWN"
	unknownProtection := base
	unknownProtection.SellerProtectionStatus = "MAYBE"
	badCurrency := base
	badCurrency.NetAmount.CurrencyCode = "EUR"
	badMoney := base
	badMoney.Amount.Value = "8.25e1"
	badTimes := base
	badTimes.UpdateTime = badTimes.CreateTime.Add(-time.Second)
	cases := []struct {
		name string
		raw  PayPalCaptureRaw
	}{
		{name: "provider ID mismatch", raw: wrongID},
		{name: "unknown capture status", raw: unknownStatus},
		{name: "unknown seller protection state", raw: unknownProtection},
		{name: "mixed currencies", raw: badCurrency},
		{name: "invalid amount syntax", raw: badMoney},
		{name: "update before creation", raw: badTimes},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &PayPalCaptureReadService{provider: staticPayPalCaptureReadProvider{raw: testCase.raw}, now: time.Now}
			_, err := service.Show(context.Background(), PayPalCaptureShowQuery{CaptureID: PayPalCaptureSyntheticID}, validPayPalCapturePermission())
			if !errors.Is(err, ErrPayPalCaptureResult) {
				t.Fatalf("Show(malformed result %q) error = %v, want ErrPayPalCaptureResult", testCase.name, err)
			}
		})
	}
}

func TestPayPalCaptureReadContextAndProviderFailuresAreUnavailable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := NewSyntheticPayPalCaptureReadService()
	_, err := service.Show(ctx, PayPalCaptureShowQuery{CaptureID: PayPalCaptureSyntheticID}, validPayPalCapturePermission())
	if !errors.Is(err, ErrPayPalCaptureProvider) {
		t.Fatalf("Show(canceled context) error = %v, want ErrPayPalCaptureProvider", err)
	}
	service = &PayPalCaptureReadService{provider: staticPayPalCaptureReadProvider{err: errors.New("synthetic read failure")}, now: time.Now}
	_, err = service.Show(context.Background(), PayPalCaptureShowQuery{CaptureID: PayPalCaptureSyntheticID}, validPayPalCapturePermission())
	if !errors.Is(err, ErrPayPalCaptureProvider) {
		t.Fatalf("Show(provider failure) error = %v, want ErrPayPalCaptureProvider", err)
	}
}

func validPayPalCapturePermission() PayPalCaptureReadPermission {
	return PayPalCaptureReadPermission{
		Operation: PayPalCaptureShowOperation, ExactOAuthScope: PayPalPaymentAuthCaptureScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
}

type staticPayPalCaptureReadProvider struct {
	raw PayPalCaptureRaw
	err error
}

func (provider staticPayPalCaptureReadProvider) ShowCapture(
	_ context.Context,
	_ PayPalCaptureShowProviderQuery,
) (PayPalCaptureRaw, error) {
	return provider.raw, provider.err
}
