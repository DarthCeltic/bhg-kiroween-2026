package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSyntheticPayPalTrackingReadIsBoundedAndRedacted(t *testing.T) {
	service := NewSyntheticPayPalTrackingReadService()
	result, err := service.Show(context.Background(), PayPalTrackingShowQuery{TrackerID: PayPalTrackingSyntheticID}, validPayPalTrackingPermission())
	if err != nil {
		t.Fatalf("Show(synthetic tracker) error = %v", err)
	}
	if !result.SyntheticOnly || result.Permission.Operation != PayPalTrackingShowOperation ||
		result.Permission.ProviderOperation != PayPalTrackingShowEndpoint ||
		result.Permission.ExactOAuthScope != PayPalTrackingReadScope ||
		result.Permission.ScopeDescription != PayPalTrackingScopeDescription ||
		result.Permission.Access != "read_only" || !result.Permission.OwnerConfirmed ||
		result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("tracking permission receipt = %+v, want exact read-only synthetic contract", result.Permission)
	}
	if result.Tracking.TrackerID != PayPalTrackingSyntheticLabel || result.Tracking.Status != "IN_TRANSIT" ||
		result.Tracking.Carrier != "UPS" || result.Tracking.Quantity != 2 || !result.Tracking.TrackingNumberValidated ||
		result.Tracking.ShipmentDate != "2026-11-03" || result.Tracking.ShipmentDirection != "FORWARD" {
		t.Fatalf("tracking summary = %+v, want bounded synthetic tracker fields", result.Tracking)
	}
	if result.Receipt.MaximumResults != 1 || result.Receipt.ProviderAttempts != 1 ||
		result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly ||
		!result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.ExactOAuthScope != PayPalTrackingReadScope {
		t.Fatalf("tracking receipt = %+v, want one local synthetic read and no provider contact", result.Receipt)
	}
	body, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	for _, private := range []string{
		"SYNTHETICTXN001", "SYNTHETICTRACK001", "synthetic private free text", "SYNTHETIC-POSTAGE-PRIVATE", "SYNTHETIC-ACCOUNT-PRIVATE",
		"tracking.example.test", "synthetic provider metadata", "example.test/private-tracker", "notify_buyer",
	} {
		if strings.Contains(string(body), private) {
			t.Errorf("tracking summary exposed %q", private)
		}
	}
	if !strings.Contains(string(body), PayPalTrackingSyntheticLabel) {
		t.Error("tracking summary omitted the synthetic display label")
	}
}

func TestSyntheticPayPalTrackingReadRejectsUnboundPermissionsAndIDs(t *testing.T) {
	service := NewSyntheticPayPalTrackingReadService()
	permissions := []PayPalTrackingReadPermission{
		{Operation: "paypal.shipping.trackers.create", ExactOAuthScope: PayPalTrackingReadScope, ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalTrackingShowOperation, ExactOAuthScope: "https://uri.paypal.com/services/shipping/trackers/readwrite", ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalTrackingShowOperation, ExactOAuthScope: PayPalTrackingReadScope, OwnerConfirmed: true},
		{Operation: PayPalTrackingShowOperation, ExactOAuthScope: PayPalTrackingReadScope, ReadOnly: true},
	}
	for _, permission := range permissions {
		if _, err := service.Show(context.Background(), PayPalTrackingShowQuery{TrackerID: PayPalTrackingSyntheticID}, permission); !errors.Is(err, ErrPayPalTrackingPermission) {
			t.Errorf("Show(permission=%+v) error = %v, want ErrPayPalTrackingPermission", permission, err)
		}
	}
	for _, trackerID := range []string{"", "REALTXN001-REALTRACK001", PayPalTrackingSyntheticID + "/tracker", "SYNTHETICTXN001-OTHERTRACK"} {
		_, err := service.Show(context.Background(), PayPalTrackingShowQuery{TrackerID: trackerID}, validPayPalTrackingPermission())
		if !errors.Is(err, ErrPayPalTrackingQuery) {
			t.Errorf("Show(tracker_id=%q) error = %v, want ErrPayPalTrackingQuery", trackerID, err)
		}
	}
}

func TestPayPalTrackingReadFailsClosedOnMalformedProviderResult(t *testing.T) {
	base := syntheticTrackingFixture()
	cases := []struct {
		name   string
		mutate func(*PayPalTrackingRaw)
	}{
		{name: "wrong transaction ID", mutate: func(raw *PayPalTrackingRaw) { raw.TransactionID = "REALTOKEN001" }},
		{name: "wrong tracking number", mutate: func(raw *PayPalTrackingRaw) { raw.TrackingNumber = "REALTRACK001" }},
		{name: "unsupported tracking number type", mutate: func(raw *PayPalTrackingRaw) { raw.TrackingNumberType = "UNKNOWN" }},
		{name: "unsupported status", mutate: func(raw *PayPalTrackingRaw) { raw.Status = "PRIVATE_NOTE" }},
		{name: "unsupported carrier", mutate: func(raw *PayPalTrackingRaw) { raw.Carrier = "OTHER" }},
		{name: "invalid shipment date", mutate: func(raw *PayPalTrackingRaw) { raw.ShipmentDate = "yesterday" }},
		{name: "update before shipment date", mutate: func(raw *PayPalTrackingRaw) {
			raw.LastUpdatedTime = time.Date(2026, time.November, 2, 23, 0, 0, 0, time.UTC)
		}},
		{name: "out of bounds quantity", mutate: func(raw *PayPalTrackingRaw) { raw.Quantity = 21 }},
		{name: "unsupported direction", mutate: func(raw *PayPalTrackingRaw) { raw.ShipmentDirection = "PRIVATE_NOTE" }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			raw := base
			testCase.mutate(&raw)
			service := &PayPalTrackingReadService{provider: staticPayPalTrackingReadProvider{raw: raw}, now: time.Now}
			_, err := service.Show(context.Background(), PayPalTrackingShowQuery{TrackerID: PayPalTrackingSyntheticID}, validPayPalTrackingPermission())
			if !errors.Is(err, ErrPayPalTrackingResult) {
				t.Fatalf("Show(malformed result) error = %v, want ErrPayPalTrackingResult", err)
			}
		})
	}
}

func TestPayPalTrackingReadContextAndProviderFailuresAreUnavailable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewSyntheticPayPalTrackingReadService().Show(ctx,
		PayPalTrackingShowQuery{TrackerID: PayPalTrackingSyntheticID}, validPayPalTrackingPermission())
	if !errors.Is(err, ErrPayPalTrackingProvider) {
		t.Fatalf("Show(canceled context) error = %v, want ErrPayPalTrackingProvider", err)
	}
	service := &PayPalTrackingReadService{provider: staticPayPalTrackingReadProvider{err: errors.New("private provider failure")}, now: time.Now}
	_, err = service.Show(context.Background(), PayPalTrackingShowQuery{TrackerID: PayPalTrackingSyntheticID}, validPayPalTrackingPermission())
	if !errors.Is(err, ErrPayPalTrackingProvider) {
		t.Fatalf("Show(provider failure) error = %v, want ErrPayPalTrackingProvider", err)
	}
}

func validPayPalTrackingPermission() PayPalTrackingReadPermission {
	return PayPalTrackingReadPermission{
		Operation: PayPalTrackingShowOperation, ExactOAuthScope: PayPalTrackingReadScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
}

func syntheticTrackingFixture() PayPalTrackingRaw {
	return PayPalTrackingRaw{
		TransactionID: "SYNTHETICTXN001", TrackingNumber: "SYNTHETICTRACK001",
		TrackingNumberType: "CARRIER_PROVIDED", Status: "IN_TRANSIT", ShipmentDate: "2026-11-03",
		Carrier: "UPS", Quantity: 2, TrackingNumberValidated: true,
		LastUpdatedTime: time.Date(2026, time.November, 3, 14, 15, 0, 0, time.UTC), ShipmentDirection: "FORWARD",
	}
}

type staticPayPalTrackingReadProvider struct {
	raw PayPalTrackingRaw
	err error
}

func (provider staticPayPalTrackingReadProvider) ShowTracking(
	_ context.Context,
	_ PayPalTrackingShowProviderQuery,
) (PayPalTrackingRaw, error) {
	return provider.raw, provider.err
}
