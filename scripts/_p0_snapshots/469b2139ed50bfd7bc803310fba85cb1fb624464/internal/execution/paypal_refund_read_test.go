package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSyntheticPayPalRefundReadIsBoundedAndRedacted(t *testing.T) {
	service := NewSyntheticPayPalRefundReadService()
	result, err := service.Show(context.Background(), PayPalRefundShowQuery{RefundID: PayPalRefundSyntheticID}, validPayPalRefundPermission())
	if err != nil {
		t.Fatalf("Show(synthetic refund) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.Permission.Operation != PayPalRefundShowOperation ||
		result.Permission.ProviderOperation != PayPalRefundShowEndpoint ||
		result.Permission.ExactOAuthScope != PayPalRefundScope ||
		result.Permission.ScopeDescription != PayPalRefundScopeDescription ||
		result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("Show(synthetic refund) permission = %+v, want exact refund-capable scope and unqualified permission", result.Permission)
	}
	if result.Refund.RefundID != PayPalRefundSyntheticID || result.Refund.Status != "COMPLETED" ||
		result.Refund.Amount != (PayPalRefundMoneySummary{CurrencyCode: "USD", Value: "12.50"}) ||
		result.Refund.GrossAmount != (PayPalRefundMoneySummary{CurrencyCode: "USD", Value: "12.50"}) ||
		result.Refund.PayPalFee != (PayPalRefundMoneySummary{CurrencyCode: "USD", Value: "0.48"}) ||
		result.Refund.NetAmount != (PayPalRefundMoneySummary{CurrencyCode: "USD", Value: "12.02"}) ||
		result.Refund.TotalRefundedAmount != (PayPalRefundMoneySummary{CurrencyCode: "USD", Value: "12.50"}) {
		t.Fatalf("Show(synthetic refund) summary = %+v, want one bounded refund summary", result.Refund)
	}
	if result.Receipt.MaximumResults != 1 || result.Receipt.ProviderAttempts != 1 ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Fatalf("Show(synthetic refund) receipt = %+v, want local-only read and no external side effects", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal refund response: %v", err)
	}
	body := string(encoded)
	for _, private := range []string{
		"synthetic private refund reason", "SYNTHETIC-INVOICE", "SYNTHETIC-CUSTOM-REFUND",
		"SYNTHETIC-CAPTURE", "merchant@example.test", "example.test", "invoice_id", "custom_id",
		"capture_id", "payee_email", "links",
	} {
		if strings.Contains(body, private) {
			t.Errorf("refund response leaked %q: %s", private, body)
		}
	}
}

func TestSyntheticPayPalRefundReadRejectsUnboundPermissionsAndIDs(t *testing.T) {
	service := NewSyntheticPayPalRefundReadService()
	permissionCases := []struct {
		name       string
		permission PayPalRefundReadPermission
	}{
		{name: "wrong operation", permission: PayPalRefundReadPermission{Operation: "paypal.payments.refunds.create", ExactOAuthScope: PayPalRefundScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong scope", permission: PayPalRefundReadPermission{Operation: PayPalRefundShowOperation, ExactOAuthScope: "https://uri.paypal.com/payments/payouts", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read only", permission: PayPalRefundReadPermission{Operation: PayPalRefundShowOperation, ExactOAuthScope: PayPalRefundScope, OwnerConfirmed: true}},
		{name: "not owner confirmed", permission: PayPalRefundReadPermission{Operation: PayPalRefundShowOperation, ExactOAuthScope: PayPalRefundScope, ReadOnly: true}},
	}
	for _, testCase := range permissionCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Show(context.Background(), PayPalRefundShowQuery{RefundID: PayPalRefundSyntheticID}, testCase.permission)
			if !errors.Is(err, ErrPayPalRefundPermission) {
				t.Fatalf("Show(permission=%+v) error = %v, want ErrPayPalRefundPermission", testCase.permission, err)
			}
		})
	}
	for _, refundID := range []string{"", "REAL-REFUND-001", PayPalRefundSyntheticID + "/refund"} {
		t.Run("refund ID "+refundID, func(t *testing.T) {
			_, err := service.Show(context.Background(), PayPalRefundShowQuery{RefundID: refundID}, validPayPalRefundPermission())
			if !errors.Is(err, ErrPayPalRefundQuery) {
				t.Fatalf("Show(refund_id=%q) error = %v, want ErrPayPalRefundQuery", refundID, err)
			}
		})
	}
}

func TestPayPalRefundReadFailsClosedOnMalformedProviderResult(t *testing.T) {
	base, err := (syntheticPayPalRefundReadProvider{}).ShowRefund(context.Background(), PayPalRefundShowProviderQuery{RefundID: PayPalRefundSyntheticID})
	if err != nil {
		t.Fatalf("load synthetic refund fixture: %v", err)
	}
	wrongID := base
	wrongID.RefundID = "SYNTHETIC-REFUND-009"
	unknownStatus := base
	unknownStatus.Status = "UNKNOWN"
	wrongCurrency := base
	wrongCurrency.NetAmount.CurrencyCode = "EUR"
	badAmount := base
	badAmount.Amount.Value = "12.50USD"
	badTime := base
	badTime.UpdateTime = badTime.CreateTime.Add(-time.Second)
	cases := []struct {
		name string
		raw  PayPalRefundRaw
	}{
		{name: "provider ID mismatch", raw: wrongID},
		{name: "unknown status", raw: unknownStatus},
		{name: "currency mismatch", raw: wrongCurrency},
		{name: "invalid amount syntax", raw: badAmount},
		{name: "update before creation", raw: badTime},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &PayPalRefundReadService{provider: staticPayPalRefundReadProvider{raw: testCase.raw}, now: time.Now}
			_, err := service.Show(context.Background(), PayPalRefundShowQuery{RefundID: PayPalRefundSyntheticID}, validPayPalRefundPermission())
			if !errors.Is(err, ErrPayPalRefundResult) {
				t.Fatalf("Show(malformed result %q) error = %v, want ErrPayPalRefundResult", testCase.name, err)
			}
		})
	}
}

func TestPayPalRefundReadContextAndProviderFailuresAreUnavailable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := NewSyntheticPayPalRefundReadService()
	_, err := service.Show(ctx, PayPalRefundShowQuery{RefundID: PayPalRefundSyntheticID}, validPayPalRefundPermission())
	if !errors.Is(err, ErrPayPalRefundProvider) {
		t.Fatalf("Show(canceled context) error = %v, want ErrPayPalRefundProvider", err)
	}
	service = &PayPalRefundReadService{provider: staticPayPalRefundReadProvider{err: errors.New("synthetic read failure")}, now: time.Now}
	_, err = service.Show(context.Background(), PayPalRefundShowQuery{RefundID: PayPalRefundSyntheticID}, validPayPalRefundPermission())
	if !errors.Is(err, ErrPayPalRefundProvider) {
		t.Fatalf("Show(provider failure) error = %v, want ErrPayPalRefundProvider", err)
	}
}

func validPayPalRefundPermission() PayPalRefundReadPermission {
	return PayPalRefundReadPermission{
		Operation: PayPalRefundShowOperation, ExactOAuthScope: PayPalRefundScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
}

type staticPayPalRefundReadProvider struct {
	raw PayPalRefundRaw
	err error
}

func (provider staticPayPalRefundReadProvider) ShowRefund(
	_ context.Context,
	_ PayPalRefundShowProviderQuery,
) (PayPalRefundRaw, error) {
	return provider.raw, provider.err
}
