package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSyntheticPayPalPayoutBatchReadIsBoundedAndRedacted(t *testing.T) {
	service := NewSyntheticPayPalPayoutBatchReadService()
	result, err := service.Show(context.Background(), PayPalPayoutBatchShowQuery{BatchID: PayPalPayoutBatchSyntheticID}, validPayPalPayoutPermission())
	if err != nil {
		t.Fatalf("Show(synthetic payout batch) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.Permission.Operation != PayPalPayoutBatchShowOperation ||
		result.Permission.ProviderOperation != PayPalPayoutBatchShowEndpoint ||
		result.Permission.ExactOAuthScope != PayPalPayoutsReadScope ||
		result.Permission.ScopeDescription != PayPalPayoutsScopeDescription ||
		result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("Show(synthetic payout batch) permission = %+v, want exact synthetic read scope and unqualified provider permission", result.Permission)
	}
	if result.Batch.BatchID != PayPalPayoutBatchSyntheticID || result.Batch.Status != "PROCESSING" ||
		result.Batch.ItemCount != 3 || len(result.Batch.StatusCounts) != 3 ||
		result.Batch.Amount != (PayPalPayoutAmountSummary{Currency: "USD", Value: "135.00"}) ||
		result.Batch.Fees != (PayPalPayoutAmountSummary{Currency: "USD", Value: "2.40"}) {
		t.Fatalf("Show(synthetic payout batch) summary = %+v, want bounded batch and item-status aggregates", result.Batch)
	}
	if result.Receipt.ItemCount != 3 || result.Receipt.MaximumItems != PayPalPayoutBatchMaxItems ||
		result.Receipt.ProviderAttempts != 1 || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.ExactOAuthScope != PayPalPayoutsReadScope {
		t.Fatalf("Show(synthetic payout batch) receipt = %+v, want one local read with no external side effects", result.Receipt)
	}
	for index, expected := range []PayPalPayoutItemStatusCount{
		{Status: "FAILED", Count: 1}, {Status: "PENDING", Count: 1}, {Status: "SUCCESS", Count: 1},
	} {
		if result.Batch.StatusCounts[index] != expected {
			t.Errorf("Show(synthetic payout batch) status_counts[%d] = %+v, want %+v", index, result.Batch.StatusCounts[index], expected)
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal payout batch response: %v", err)
	}
	body := string(encoded)
	for _, private := range []string{
		"recipient-one@example.test", "Synthetic Recipient", "private note", "SYNTHETIC-TXN-",
		"synthetic internal error", "synthetic private payout message", "SYNTHETIC-SENDER-BATCH",
		"example.test", "sender_item_id", "transaction_id", "recipient_name", "email_message", "links",
	} {
		if strings.Contains(body, private) {
			t.Errorf("payout batch response leaked %q: %s", private, body)
		}
	}
}

func TestSyntheticPayPalPayoutBatchReadRejectsUnboundPermissionAndQueries(t *testing.T) {
	service := NewSyntheticPayPalPayoutBatchReadService()
	permission := validPayPalPayoutPermission()
	permissionCases := []struct {
		name       string
		permission PayPalPayoutBatchReadPermission
	}{
		{name: "wrong operation", permission: PayPalPayoutBatchReadPermission{Operation: "paypal.payouts.create", ExactOAuthScope: PayPalPayoutsReadScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong scope", permission: PayPalPayoutBatchReadPermission{Operation: PayPalPayoutBatchShowOperation, ExactOAuthScope: "https://uri.paypal.com/services/invoicing", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read only", permission: PayPalPayoutBatchReadPermission{Operation: PayPalPayoutBatchShowOperation, ExactOAuthScope: PayPalPayoutsReadScope, OwnerConfirmed: true}},
		{name: "not owner confirmed", permission: PayPalPayoutBatchReadPermission{Operation: PayPalPayoutBatchShowOperation, ExactOAuthScope: PayPalPayoutsReadScope, ReadOnly: true}},
	}
	for _, testCase := range permissionCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Show(context.Background(), PayPalPayoutBatchShowQuery{BatchID: PayPalPayoutBatchSyntheticID}, testCase.permission)
			if !errors.Is(err, ErrPayPalPayoutBatchPermission) {
				t.Fatalf("Show(permission=%+v) error = %v, want ErrPayPalPayoutBatchPermission", testCase.permission, err)
			}
		})
	}

	for _, batchID := range []string{"", "PAYOUT-REAL-001", PayPalPayoutBatchSyntheticID + "/cancel", "SYNTHETIC-PAYOUT-BATCH-002"} {
		t.Run("query "+batchID, func(t *testing.T) {
			_, err := service.Show(context.Background(), PayPalPayoutBatchShowQuery{BatchID: batchID}, permission)
			if !errors.Is(err, ErrPayPalPayoutBatchQuery) {
				t.Fatalf("Show(batch_id=%q) error = %v, want ErrPayPalPayoutBatchQuery", batchID, err)
			}
		})
	}
}

func TestPayPalPayoutBatchReadAcceptsTheFullTenItemBound(t *testing.T) {
	raw, err := syntheticPayPalPayoutBatchReadProvider{}.ShowPayoutBatch(context.Background(), PayPalPayoutBatchShowProviderQuery{BatchID: PayPalPayoutBatchSyntheticID})
	if err != nil {
		t.Fatalf("load deterministic synthetic payout fixture: %v", err)
	}
	for itemNumber := 4; itemNumber <= PayPalPayoutBatchMaxItems; itemNumber++ {
		raw.Items = append(raw.Items, PayPalPayoutItemRaw{
			ItemID: fmt.Sprintf("SYNTHETIC-PAYOUT-ITEM-%03d", itemNumber), Status: "PENDING",
		})
	}
	service := &PayPalPayoutBatchReadService{
		provider: staticPayPalPayoutBatchReadProvider{raw: raw},
		now:      func() time.Time { return time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC) },
	}
	result, err := service.Show(context.Background(), PayPalPayoutBatchShowQuery{BatchID: PayPalPayoutBatchSyntheticID}, validPayPalPayoutPermission())
	if err != nil || result.Batch.ItemCount != PayPalPayoutBatchMaxItems {
		t.Fatalf("Show(ten synthetic payout items) = count %d, error %v; want the full configured item bound", result.Batch.ItemCount, err)
	}
}

func TestPayPalPayoutBatchReadFailsClosedOnMalformedProviderData(t *testing.T) {
	valid := syntheticPayPalPayoutBatchReadProvider{}
	base, err := valid.ShowPayoutBatch(context.Background(), PayPalPayoutBatchShowProviderQuery{BatchID: PayPalPayoutBatchSyntheticID})
	if err != nil {
		t.Fatalf("load deterministic synthetic payout fixture: %v", err)
	}
	tooManyItems := base
	tooManyItems.Items = append(append([]PayPalPayoutItemRaw{}, base.Items...), PayPalPayoutItemRaw{ItemID: "SYNTHETIC-PAYOUT-ITEM-004", Status: "SUCCESS"})
	for index := len(tooManyItems.Items); index < PayPalPayoutBatchMaxItems+1; index++ {
		tooManyItems.Items = append(tooManyItems.Items, PayPalPayoutItemRaw{
			ItemID: "SYNTHETIC-PAYOUT-ITEM-009", Status: "SUCCESS",
		})
	}
	duplicateItems := base
	duplicateItems.Items = append([]PayPalPayoutItemRaw{}, base.Items...)
	duplicateItems.Items[1].ItemID = duplicateItems.Items[0].ItemID
	unknownStatus := base
	unknownStatus.Items = append([]PayPalPayoutItemRaw{}, base.Items...)
	unknownStatus.Items[0].Status = "NEW_UNREVIEWED_STATE"
	invalidAmount := base
	invalidAmount.Amount.Value = "1e99"
	wrongID := base
	wrongID.BatchID = "SYNTHETIC-PAYOUT-BATCH-009"
	completedTooEarly := base
	early := completedTooEarly.TimeCreated.Add(-time.Minute)
	completedTooEarly.TimeCompleted = &early
	cases := []struct {
		name string
		raw  PayPalPayoutBatchRaw
	}{
		{name: "item limit exceeded", raw: tooManyItems},
		{name: "duplicate item ID", raw: duplicateItems},
		{name: "unknown item status", raw: unknownStatus},
		{name: "invalid amount", raw: invalidAmount},
		{name: "provider batch ID mismatch", raw: wrongID},
		{name: "completion precedes creation", raw: completedTooEarly},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &PayPalPayoutBatchReadService{
				provider: staticPayPalPayoutBatchReadProvider{raw: testCase.raw},
				now:      func() time.Time { return time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC) },
			}
			_, err := service.Show(context.Background(), PayPalPayoutBatchShowQuery{BatchID: PayPalPayoutBatchSyntheticID}, validPayPalPayoutPermission())
			if !errors.Is(err, ErrPayPalPayoutBatchResult) {
				t.Fatalf("Show(malformed provider result %q) error = %v, want ErrPayPalPayoutBatchResult", testCase.name, err)
			}
		})
	}
}

func TestPayPalPayoutBatchReadContextAndProviderFailuresAreUnavailable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := NewSyntheticPayPalPayoutBatchReadService()
	_, err := service.Show(ctx, PayPalPayoutBatchShowQuery{BatchID: PayPalPayoutBatchSyntheticID}, validPayPalPayoutPermission())
	if !errors.Is(err, ErrPayPalPayoutBatchProvider) {
		t.Fatalf("Show(canceled context) error = %v, want ErrPayPalPayoutBatchProvider", err)
	}

	service = &PayPalPayoutBatchReadService{
		provider: staticPayPalPayoutBatchReadProvider{err: errors.New("synthetic read failure")},
		now:      time.Now,
	}
	_, err = service.Show(context.Background(), PayPalPayoutBatchShowQuery{BatchID: PayPalPayoutBatchSyntheticID}, validPayPalPayoutPermission())
	if !errors.Is(err, ErrPayPalPayoutBatchProvider) {
		t.Fatalf("Show(provider failure) error = %v, want ErrPayPalPayoutBatchProvider", err)
	}
}

func validPayPalPayoutPermission() PayPalPayoutBatchReadPermission {
	return PayPalPayoutBatchReadPermission{
		Operation: PayPalPayoutBatchShowOperation, ExactOAuthScope: PayPalPayoutsReadScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
}

type staticPayPalPayoutBatchReadProvider struct {
	raw PayPalPayoutBatchRaw
	err error
}

func (provider staticPayPalPayoutBatchReadProvider) ShowPayoutBatch(
	_ context.Context,
	_ PayPalPayoutBatchShowProviderQuery,
) (PayPalPayoutBatchRaw, error) {
	return provider.raw, provider.err
}
