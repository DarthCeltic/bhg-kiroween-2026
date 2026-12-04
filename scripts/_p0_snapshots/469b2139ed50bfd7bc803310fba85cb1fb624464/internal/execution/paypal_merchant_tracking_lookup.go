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
	PayPalMerchantTrackingLookupOperation = "paypal.partner_referrals.merchant_tracking.find"
	PayPalMerchantTrackingLookupEndpoint  = "GET /v1/customer/partners/{partner_id}/merchant-integrations?tracking_id={tracking_id}"
	PayPalMerchantTrackingLookupScope     = "https://uri.paypal.com/services/customer/partner"
	PayPalMerchantTrackingLookupScopeName = "Manage seller resources"
	PayPalMerchantTrackingLookupTimeout   = 5 * time.Second
	PayPalMerchantTrackingPartnerAlias    = "SYNTHETIC-PARTNER-001"
	PayPalMerchantTrackingAlias           = "SYNTHETIC-TRACKING-001"
	PayPalMerchantTrackingMaxRecords      = 32
	PayPalMerchantTrackingMaxLinks        = 10
)

var (
	ErrPayPalMerchantTrackingPermission = errors.New("merchant tracking lookup permission is invalid")
	ErrPayPalMerchantTrackingQuery      = errors.New("merchant tracking lookup query is invalid")
	ErrPayPalMerchantTrackingProvider   = errors.New("merchant tracking lookup is unavailable")
	ErrPayPalMerchantTrackingResult     = errors.New("merchant tracking lookup result is invalid")
)

type PayPalMerchantTrackingLookupPermission struct {
	Operation              string
	ExactOAuthScope        string
	ReadOnly               bool
	OwnerConfirmed         bool
	BroadScopeAcknowledged bool
}

type PayPalMerchantTrackingLookupQuery struct {
	PartnerAlias  string
	TrackingAlias string
}

type PayPalMerchantTrackingProviderQuery struct {
	PartnerID  string
	TrackingID string
}

type PayPalMerchantTrackingProviderSeller struct {
	MerchantID string
	TrackingID string
	Links      []PayPalMerchantTrackingProviderLink
}

type PayPalMerchantTrackingProviderLink struct {
	Href   string
	Rel    string
	Method string
}

type paypalMerchantTrackingLookupProvider interface {
	FindSellerTracking(context.Context, PayPalMerchantTrackingProviderQuery) ([]PayPalMerchantTrackingProviderSeller, error)
}

type PayPalMerchantTrackingLookupPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeName               string `json:"scope_name"`
	OperationAccess         string `json:"operation_access"`
	ScopeCapability         string `json:"scope_capability"`
	ScopeWriteCapable       bool   `json:"scope_write_capable"`
	APIVersionStatus        string `json:"api_version_status"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	BroadScopeAcknowledged  bool   `json:"broad_scope_acknowledged"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalMerchantTrackingLookupProjection struct {
	PartnerAlias  string `json:"partner_alias"`
	TrackingAlias string `json:"tracking_alias"`
	MatchCount    int    `json:"match_count"`
	MatchState    string `json:"match_state"`
}

type PayPalMerchantTrackingLookupReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ScopeWriteCapable         bool      `json:"scope_write_capable"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalMerchantTrackingLookupResult struct {
	State         string                                        `json:"state"`
	SyntheticOnly bool                                          `json:"synthetic_only"`
	Disclosure    string                                        `json:"disclosure"`
	Permission    PayPalMerchantTrackingLookupPermissionReceipt `json:"permission"`
	Sellers       PayPalMerchantTrackingLookupProjection        `json:"sellers"`
	Receipt       PayPalMerchantTrackingLookupReceipt           `json:"receipt"`
}

type PayPalMerchantTrackingLookupService struct {
	provider paypalMerchantTrackingLookupProvider
	now      func() time.Time
}

func NewSyntheticPayPalMerchantTrackingLookupService() *PayPalMerchantTrackingLookupService {
	return &PayPalMerchantTrackingLookupService{
		provider: syntheticPayPalMerchantTrackingLookupProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalMerchantTrackingLookupService) Find(
	ctx context.Context,
	query PayPalMerchantTrackingLookupQuery,
	permission PayPalMerchantTrackingLookupPermission,
) (PayPalMerchantTrackingLookupResult, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalMerchantTrackingLookupResult{}, ErrPayPalMerchantTrackingProvider
	}
	if permission.Operation != PayPalMerchantTrackingLookupOperation ||
		permission.ExactOAuthScope != PayPalMerchantTrackingLookupScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed || !permission.BroadScopeAcknowledged {
		return PayPalMerchantTrackingLookupResult{}, ErrPayPalMerchantTrackingPermission
	}
	if query.PartnerAlias != PayPalMerchantTrackingPartnerAlias ||
		query.TrackingAlias != PayPalMerchantTrackingAlias {
		return PayPalMerchantTrackingLookupResult{}, ErrPayPalMerchantTrackingQuery
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalMerchantTrackingLookupTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalMerchantTrackingLookupResult{}, ErrPayPalMerchantTrackingProvider
	}
	records, err := service.provider.FindSellerTracking(readContext, PayPalMerchantTrackingProviderQuery{
		PartnerID:  "BHG-PARTNER-MERCHANT-SYNTHETIC",
		TrackingID: "BHG-SELLER-TRACKING-SYNTHETIC-001",
	})
	if err != nil || readContext.Err() != nil {
		return PayPalMerchantTrackingLookupResult{}, ErrPayPalMerchantTrackingProvider
	}
	projection, err := projectPayPalMerchantTrackingLookup(records)
	if err != nil {
		return PayPalMerchantTrackingLookupResult{}, err
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return PayPalMerchantTrackingLookupResult{}, ErrPayPalMerchantTrackingProvider
	}
	resultBytes, err := json.Marshal(projection)
	if err != nil {
		return PayPalMerchantTrackingLookupResult{}, ErrPayPalMerchantTrackingResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	queryDigest := payPalMerchantTrackingLookupQueryDigest(query)
	return PayPalMerchantTrackingLookupResult{
		State:         "synthetic_fixture",
		SyntheticOnly: true,
		Disclosure:    "Synthetic fixture only. The Partner Referrals v1 seller-tracking list is deprecated and partner-only. It can return merchant IDs, tracking IDs, and HATEOAS links; this result hides those values. No provider account was contacted and no live seller status or eligibility is established.",
		Permission: PayPalMerchantTrackingLookupPermissionReceipt{
			Operation:               PayPalMerchantTrackingLookupOperation,
			ProviderOperation:       PayPalMerchantTrackingLookupEndpoint,
			ExactOAuthScope:         PayPalMerchantTrackingLookupScope,
			ScopeName:               PayPalMerchantTrackingLookupScopeName,
			OperationAccess:         "read_only",
			ScopeCapability:         "broad_seller_management",
			ScopeWriteCapable:       true,
			APIVersionStatus:        "deprecated_partner_only",
			OwnerConfirmed:          true,
			BroadScopeAcknowledged:  true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Sellers: projection,
		Receipt: newPayPalMerchantTrackingLookupReceipt(queryDigest, resultDigest, createdAt),
	}, nil
}

func projectPayPalMerchantTrackingLookup(
	records []PayPalMerchantTrackingProviderSeller,
) (PayPalMerchantTrackingLookupProjection, error) {
	if len(records) > PayPalMerchantTrackingMaxRecords {
		return PayPalMerchantTrackingLookupProjection{}, ErrPayPalMerchantTrackingResult
	}
	projection := PayPalMerchantTrackingLookupProjection{
		PartnerAlias:  PayPalMerchantTrackingPartnerAlias,
		TrackingAlias: PayPalMerchantTrackingAlias,
		MatchCount:    len(records),
		MatchState:    "no_match",
	}
	switch len(records) {
	case 1:
		projection.MatchState = "matched"
	default:
		if len(records) > 1 {
			projection.MatchState = "multiple_matches"
		}
	}
	for _, seller := range records {
		if seller.MerchantID == "" || len(seller.MerchantID) > 128 ||
			seller.TrackingID != "BHG-SELLER-TRACKING-SYNTHETIC-001" ||
			len(seller.Links) > PayPalMerchantTrackingMaxLinks {
			return PayPalMerchantTrackingLookupProjection{}, ErrPayPalMerchantTrackingResult
		}
		for _, link := range seller.Links {
			if link.Href == "" || len(link.Href) > 2048 ||
				link.Rel == "" || len(link.Rel) > 128 ||
				link.Method == "" || len(link.Method) > 16 {
				return PayPalMerchantTrackingLookupProjection{}, ErrPayPalMerchantTrackingResult
			}
		}
	}
	return projection, nil
}

func payPalMerchantTrackingLookupQueryDigest(query PayPalMerchantTrackingLookupQuery) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("bhg/paypal-merchant-tracking-lookup/v1|%s|%s|%s|%s|%s",
		PayPalMerchantTrackingLookupOperation,
		PayPalMerchantTrackingLookupEndpoint,
		PayPalMerchantTrackingLookupScope,
		query.PartnerAlias,
		query.TrackingAlias,
	)))
	return hex.EncodeToString(digest[:])
}

func newPayPalMerchantTrackingLookupReceipt(queryDigest, resultDigest string, createdAt time.Time) PayPalMerchantTrackingLookupReceipt {
	canonical := fmt.Sprintf("bhg/paypal-merchant-tracking-lookup-receipt/v1|%s|%s|%s|%s|%s|%s",
		PayPalMerchantTrackingLookupOperation,
		PayPalMerchantTrackingLookupEndpoint,
		PayPalMerchantTrackingLookupScope,
		queryDigest,
		resultDigest,
		createdAt.UTC().Format(time.RFC3339Nano),
	)
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalMerchantTrackingLookupReceipt{
		ReceiptID:                 "pmtf_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalMerchantTrackingLookupOperation,
		ProviderOperation:         PayPalMerchantTrackingLookupEndpoint,
		ExactOAuthScope:           PayPalMerchantTrackingLookupScope,
		QuerySHA256:               queryDigest,
		ResultSHA256:              resultDigest,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ScopeWriteCapable:         true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
	}
}

type syntheticPayPalMerchantTrackingLookupProvider struct{}

func (syntheticPayPalMerchantTrackingLookupProvider) FindSellerTracking(
	_ context.Context,
	query PayPalMerchantTrackingProviderQuery,
) ([]PayPalMerchantTrackingProviderSeller, error) {
	if query.PartnerID != "BHG-PARTNER-MERCHANT-SYNTHETIC" ||
		query.TrackingID != "BHG-SELLER-TRACKING-SYNTHETIC-001" {
		return nil, ErrPayPalMerchantTrackingProvider
	}
	return []PayPalMerchantTrackingProviderSeller{{
		MerchantID: "SYNTHETIC-MERCHANT-ID-MUST-NOT-ESCAPE",
		TrackingID: "BHG-SELLER-TRACKING-SYNTHETIC-001",
		Links: []PayPalMerchantTrackingProviderLink{
			{Href: "https://api-m.sandbox.paypal.com/v1/customer/partners/synthetic/merchant-integrations/synthetic", Rel: "self", Method: "GET"},
			{Href: "https://example.invalid/seller-details-must-not-escape", Rel: "status", Method: "GET"},
		},
	}}, nil
}
