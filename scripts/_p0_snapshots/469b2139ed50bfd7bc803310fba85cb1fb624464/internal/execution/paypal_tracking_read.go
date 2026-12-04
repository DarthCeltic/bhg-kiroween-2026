package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	PayPalTrackingShowOperation    = "paypal.shipping.trackers.show.read"
	PayPalTrackingShowEndpoint     = "GET /v1/shipping/trackers/{id}"
	PayPalTrackingReadScope        = "https://uri.paypal.com/services/shipping/trackers/read"
	PayPalTrackingScopeDescription = "Retrieve tracking information"
	PayPalTrackingReadTimeout      = 10 * time.Second
)

// PayPalTrackingSyntheticID is the only tracker accepted by this local preview.
// PayPal's tracker path combines a transaction ID and tracking number.
const PayPalTrackingSyntheticID = "SYNTHETICTXN001-SYNTHETICTRACK001"

// PayPalTrackingSyntheticLabel is the non-sensitive display name for the fixed
// composite tracker ID.
const PayPalTrackingSyntheticLabel = "SYNTHETIC-TRACKER-001"

var (
	ErrPayPalTrackingPermission = errors.New("PayPal tracking permission is invalid")
	ErrPayPalTrackingQuery      = errors.New("PayPal tracking query is invalid")
	ErrPayPalTrackingNotFound   = errors.New("synthetic PayPal tracking fixture was not found")
	ErrPayPalTrackingProvider   = errors.New("PayPal tracking provider is unavailable")
	ErrPayPalTrackingResult     = errors.New("PayPal tracking result is invalid")
)

type PayPalTrackingReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalTrackingShowQuery struct{ TrackerID string }
type PayPalTrackingShowProviderQuery struct{ TrackerID string }

// PayPalTrackingRaw is provider-shaped data kept inside the execution boundary.
// Fields that may identify a buyer, tracking number, or provider URL do not
// cross into the public summary.
type PayPalTrackingRaw struct {
	TransactionID           string
	TrackingNumber          string
	TrackingNumberType      string
	Status                  string
	ShipmentDate            string
	Carrier                 string
	CarrierNameOther        string
	PostagePaymentID        string
	NotifyBuyer             bool
	Quantity                int
	TrackingNumberValidated bool
	LastUpdatedTime         time.Time
	ShipmentDirection       string
	ShipmentUploader        string
	AccountID               string
	TrackingURL             string
	FulfillmentProvider     string
	Links                   []string
}

type paypalTrackingReadProvider interface {
	ShowTracking(context.Context, PayPalTrackingShowProviderQuery) (PayPalTrackingRaw, error)
}

// PayPalTrackingPermissionReceipt records the exact read operation and local
// synthetic execution state.
type PayPalTrackingPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalTrackingSummary contains an allowlist of synthetic shipment metadata.
// It omits the tracking number, account identity, free text, and links.
type PayPalTrackingSummary struct {
	TrackerID               string    `json:"tracker_id"`
	Status                  string    `json:"status"`
	TrackingNumberType      string    `json:"tracking_number_type"`
	ShipmentDate            string    `json:"shipment_date"`
	Carrier                 string    `json:"carrier"`
	Quantity                int       `json:"quantity"`
	TrackingNumberValidated bool      `json:"tracking_number_validated"`
	LastUpdatedTime         time.Time `json:"last_updated_time"`
	ShipmentDirection       string    `json:"shipment_direction"`
}

// PayPalTrackingReadReceipt is response-only evidence for one local fixture
// read. It is not a durable provider receipt.
type PayPalTrackingReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	MaximumResults            int       `json:"maximum_results"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

// PayPalTrackingShowResponse contains a synthetic-only summary and a redacted
// local receipt for the tracker read.
type PayPalTrackingShowResponse struct {
	SyntheticOnly bool                            `json:"synthetic_only"`
	Permission    PayPalTrackingPermissionReceipt `json:"permission"`
	Tracking      PayPalTrackingSummary           `json:"tracking"`
	Receipt       PayPalTrackingReadReceipt       `json:"receipt"`
}

// PayPalTrackingReadService exposes the fixed synthetic tracker through a
// narrow provider interface.
type PayPalTrackingReadService struct {
	provider paypalTrackingReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalTrackingReadService exposes one deterministic local
// fixture. It does not read credentials, create a network client, or contact
// PayPal.
func NewSyntheticPayPalTrackingReadService() *PayPalTrackingReadService {
	return &PayPalTrackingReadService{
		provider: syntheticPayPalTrackingReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// Show reads one fixed tracker after validating the exact owner-confirmed read
// operation and projects only allowlisted fields.
func (service *PayPalTrackingReadService) Show(
	ctx context.Context,
	query PayPalTrackingShowQuery,
	permission PayPalTrackingReadPermission,
) (PayPalTrackingShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalTrackingShowResponse{}, ErrPayPalTrackingProvider
	}
	if permission.Operation != PayPalTrackingShowOperation || permission.ExactOAuthScope != PayPalTrackingReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalTrackingShowResponse{}, ErrPayPalTrackingPermission
	}
	if query.TrackerID != PayPalTrackingSyntheticID {
		return PayPalTrackingShowResponse{}, ErrPayPalTrackingQuery
	}
	readCtx, cancel := context.WithTimeout(ctx, PayPalTrackingReadTimeout)
	defer cancel()
	if err := readCtx.Err(); err != nil {
		return PayPalTrackingShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalTrackingProvider, err)
	}
	raw, err := service.provider.ShowTracking(readCtx, PayPalTrackingShowProviderQuery{TrackerID: query.TrackerID})
	if err != nil {
		if errors.Is(err, ErrPayPalTrackingNotFound) {
			return PayPalTrackingShowResponse{}, err
		}
		return PayPalTrackingShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalTrackingProvider, err)
	}
	if err := readCtx.Err(); err != nil {
		return PayPalTrackingShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalTrackingProvider, err)
	}
	tracking, err := summarizePayPalTracking(raw, query.TrackerID)
	if err != nil {
		return PayPalTrackingShowResponse{}, err
	}
	resultBytes, err := json.Marshal(tracking)
	if err != nil {
		return PayPalTrackingShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalTrackingResult, err)
	}
	resultDigest := sha256.Sum256(resultBytes)
	queryHash := payPalTrackingQueryDigest(query)
	createdAt := service.now().UTC()
	return PayPalTrackingShowResponse{
		SyntheticOnly: true,
		Permission: PayPalTrackingPermissionReceipt{
			Operation: PayPalTrackingShowOperation, ProviderOperation: PayPalTrackingShowEndpoint,
			ExactOAuthScope: PayPalTrackingReadScope, ScopeDescription: PayPalTrackingScopeDescription,
			Access: "read_only", OwnerConfirmed: true, LocalExecution: "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Tracking: tracking,
		Receipt:  newPayPalTrackingReadReceipt(queryHash, hex.EncodeToString(resultDigest[:]), createdAt),
	}, nil
}

func summarizePayPalTracking(raw PayPalTrackingRaw, requestedID string) (PayPalTrackingSummary, error) {
	if requestedID != PayPalTrackingSyntheticID || raw.TransactionID != "SYNTHETICTXN001" ||
		raw.TrackingNumber != "SYNTHETICTRACK001" || raw.TrackingNumberType != "CARRIER_PROVIDED" || raw.Carrier != "UPS" {
		return PayPalTrackingSummary{}, ErrPayPalTrackingResult
	}
	if !validPayPalTrackingStatus(raw.Status) || raw.Quantity < 1 || raw.Quantity > 20 ||
		(raw.ShipmentDirection != "FORWARD" && raw.ShipmentDirection != "RETURN") {
		return PayPalTrackingSummary{}, ErrPayPalTrackingResult
	}
	shipmentDate, err := time.Parse("2006-01-02", raw.ShipmentDate)
	if err != nil || raw.LastUpdatedTime.IsZero() || raw.LastUpdatedTime.Before(shipmentDate) {
		return PayPalTrackingSummary{}, ErrPayPalTrackingResult
	}
	return PayPalTrackingSummary{
		TrackerID: PayPalTrackingSyntheticLabel, Status: raw.Status, TrackingNumberType: raw.TrackingNumberType,
		ShipmentDate: shipmentDate.Format("2006-01-02"), Carrier: raw.Carrier,
		Quantity: raw.Quantity, TrackingNumberValidated: raw.TrackingNumberValidated,
		LastUpdatedTime: raw.LastUpdatedTime.UTC(), ShipmentDirection: raw.ShipmentDirection,
	}, nil
}

func validPayPalTrackingStatus(status string) bool {
	switch status {
	case "CANCELLED", "DELIVERED", "LOCAL_PICKUP", "ON_HOLD", "SHIPPED", "SHIPMENT_CREATED",
		"DROPPED_OFF", "IN_TRANSIT", "RETURNED", "LABEL_PRINTED", "ERROR", "UNCONFIRMED",
		"PICKUP_FAILED", "DELIVERY_DELAYED", "DELIVERY_SCHEDULED", "DELIVERY_FAILED", "INRETURN",
		"IN_PROCESS", "NEW", "VOID", "PROCESSED", "NOT_SHIPPED", "COMPLETED":
		return true
	default:
		return false
	}
}

func payPalTrackingQueryDigest(query PayPalTrackingShowQuery) string {
	idDigest := sha256.Sum256([]byte("bhg/paypal-tracking-query-id/v1\n" + query.TrackerID))
	canonical := fmt.Sprintf("bhg/paypal-tracking-show-query/v1\n%s\n%s", PayPalTrackingShowEndpoint, hex.EncodeToString(idDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalTrackingReadReceipt(queryHash, resultHash string, createdAt time.Time) PayPalTrackingReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-tracking-read-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalTrackingShowOperation, PayPalTrackingShowEndpoint, PayPalTrackingReadScope,
		queryHash, resultHash, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalTrackingReadReceipt{
		ReceiptID: "ptr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalTrackingShowOperation, ProviderOperation: PayPalTrackingShowEndpoint,
		ExactOAuthScope: PayPalTrackingReadScope, QuerySHA256: queryHash, ResultSHA256: resultHash,
		MaximumResults: 1, ProviderAttempts: 1, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalTrackingReadProvider struct{}

func (syntheticPayPalTrackingReadProvider) ShowTracking(
	_ context.Context,
	query PayPalTrackingShowProviderQuery,
) (PayPalTrackingRaw, error) {
	if query.TrackerID != PayPalTrackingSyntheticID {
		return PayPalTrackingRaw{}, ErrPayPalTrackingNotFound
	}
	return PayPalTrackingRaw{
		TransactionID: "SYNTHETICTXN001", TrackingNumber: "SYNTHETICTRACK001",
		TrackingNumberType: "CARRIER_PROVIDED", Status: "IN_TRANSIT", ShipmentDate: "2026-11-03",
		Carrier: "UPS", CarrierNameOther: "synthetic private free text", PostagePaymentID: "SYNTHETIC-POSTAGE-PRIVATE",
		NotifyBuyer: false, Quantity: 2, TrackingNumberValidated: true,
		LastUpdatedTime:   time.Date(2026, time.November, 3, 14, 15, 0, 0, time.UTC),
		ShipmentDirection: "FORWARD", ShipmentUploader: "MERCHANT", AccountID: "SYNTHETIC-ACCOUNT-PRIVATE",
		TrackingURL: "https://tracking.example.test/private", FulfillmentProvider: "synthetic provider metadata",
		Links: []string{"https://example.test/private-tracker"},
	}, nil
}
