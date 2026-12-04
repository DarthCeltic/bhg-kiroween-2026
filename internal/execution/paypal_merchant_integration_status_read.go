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
	PayPalMerchantIntegrationStatusReadOperation = "paypal.partner_referrals.merchant_status.read"
	PayPalMerchantIntegrationStatusReadEndpoint  = "GET /v1/customer/partners/{partner_id}/merchant-integrations/{merchant_id}"
	PayPalMerchantIntegrationStatusReadScope     = "https://uri.paypal.com/services/customer/partner"
	PayPalMerchantIntegrationStatusReadScopeName = "Manage seller resources"
	PayPalMerchantIntegrationStatusReadTimeout   = 5 * time.Second
	PayPalMerchantIntegrationPartnerAlias        = "SYNTHETIC-PARTNER-001"
	PayPalMerchantIntegrationSellerAlias         = "SYNTHETIC-SELLER-001"
	PayPalMerchantIntegrationMaxRecords          = 32
)

var (
	ErrPayPalMerchantIntegrationStatusPermission = errors.New("merchant integration status permission is invalid")
	ErrPayPalMerchantIntegrationStatusQuery      = errors.New("merchant integration status query is invalid")
	ErrPayPalMerchantIntegrationStatusProvider   = errors.New("merchant integration status is unavailable")
	ErrPayPalMerchantIntegrationStatusResult     = errors.New("merchant integration status result is invalid")
)

type PayPalMerchantIntegrationStatusReadPermission struct {
	Operation              string
	ExactOAuthScope        string
	ReadOnly               bool
	OwnerConfirmed         bool
	BroadScopeAcknowledged bool
}

type PayPalMerchantIntegrationStatusReadQuery struct {
	PartnerAlias string
	SellerAlias  string
}

type PayPalMerchantIntegrationStatusProviderQuery struct {
	PartnerID  string
	MerchantID string
}

// PayPalMerchantIntegrationProviderStatus mirrors only the fields needed to
// validate and redact PayPal's seller-status response. Credential and identity
// values are accepted only from the local synthetic adapter in this slice.
type PayPalMerchantIntegrationProviderStatus struct {
	PartnerID             string
	MerchantID            string
	TrackingID            string
	GivenName             string
	Surname               string
	LegalName             string
	PrimaryEmail          string
	DateCreated           string
	PaymentsReceivable    bool
	PrimaryEmailConfirmed bool
	Products              []PayPalMerchantIntegrationProviderProduct
	GrantedPermissions    []string
	APICredentials        *PayPalMerchantIntegrationProviderCredentials
	OAuthIntegrations     []PayPalMerchantIntegrationProviderOAuth
	Limitations           []PayPalMerchantIntegrationProviderLimitation
	Capabilities          []PayPalMerchantIntegrationProviderCapability
}

type PayPalMerchantIntegrationProviderProduct struct {
	Name          string
	Status        string
	VettingStatus string
	Capabilities  []string
}

type PayPalMerchantIntegrationProviderCredentials struct {
	Signature   *PayPalMerchantIntegrationProviderSignature
	Certificate *PayPalMerchantIntegrationProviderCertificate
}

type PayPalMerchantIntegrationProviderSignature struct {
	APIUserName string
	APIPassword string
	Signature   string
}

type PayPalMerchantIntegrationProviderCertificate struct {
	APIUserName  string
	APIPassword  string
	Fingerprint  string
	DownloadLink string
}

type PayPalMerchantIntegrationProviderOAuth struct {
	IntegrationType   string
	IntegrationMethod string
	Status            string
	ThirdParty        []PayPalMerchantIntegrationProviderThirdParty
}

type PayPalMerchantIntegrationProviderThirdParty struct {
	PartnerClientID  string
	MerchantClientID string
	Scopes           []string
	AccessToken      string
	RefreshToken     string
}

type PayPalMerchantIntegrationProviderLimitation struct {
	Name         string
	Restrictions []string
}

type PayPalMerchantIntegrationProviderCapability struct {
	Name   string
	Status string
	Limits []PayPalMerchantIntegrationProviderLimit
}

type PayPalMerchantIntegrationProviderLimit struct {
	Type string
}

type paypalMerchantIntegrationStatusReadProvider interface {
	ShowSellerStatus(context.Context, PayPalMerchantIntegrationStatusProviderQuery) (PayPalMerchantIntegrationProviderStatus, error)
}

type PayPalMerchantIntegrationStatusPermissionReceipt struct {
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

type PayPalMerchantIntegrationStatusProjection struct {
	PartnerAlias                string `json:"partner_alias"`
	SellerAlias                 string `json:"seller_alias"`
	PaymentsReceivable          bool   `json:"payments_receivable"`
	PrimaryEmailConfirmed       bool   `json:"primary_email_confirmed"`
	ProductCount                int    `json:"product_count"`
	ActiveProductCount          int    `json:"active_product_count"`
	ProductCapabilityCount      int    `json:"product_capability_count"`
	GrantedPermissionCount      int    `json:"granted_permission_count"`
	APICredentialMethodCount    int    `json:"api_credential_method_count"`
	OAuthIntegrationCount       int    `json:"oauth_integration_count"`
	ActiveOAuthIntegrationCount int    `json:"active_oauth_integration_count"`
	OAuthScopeCount             int    `json:"oauth_scope_count"`
	CapabilityCount             int    `json:"capability_count"`
	ActiveCapabilityCount       int    `json:"active_capability_count"`
	LimitationCount             int    `json:"limitation_count"`
}

type PayPalMerchantIntegrationStatusReadReceipt struct {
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

type PayPalMerchantIntegrationStatusReadResult struct {
	State         string                                           `json:"state"`
	SyntheticOnly bool                                             `json:"synthetic_only"`
	Disclosure    string                                           `json:"disclosure"`
	Permission    PayPalMerchantIntegrationStatusPermissionReceipt `json:"permission"`
	Seller        PayPalMerchantIntegrationStatusProjection        `json:"seller"`
	Receipt       PayPalMerchantIntegrationStatusReadReceipt       `json:"receipt"`
}

type PayPalMerchantIntegrationStatusReadService struct {
	provider paypalMerchantIntegrationStatusReadProvider
	now      func() time.Time
}

func NewSyntheticPayPalMerchantIntegrationStatusReadService() *PayPalMerchantIntegrationStatusReadService {
	return &PayPalMerchantIntegrationStatusReadService{
		provider: syntheticPayPalMerchantIntegrationStatusReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalMerchantIntegrationStatusReadService) Show(
	ctx context.Context,
	query PayPalMerchantIntegrationStatusReadQuery,
	permission PayPalMerchantIntegrationStatusReadPermission,
) (PayPalMerchantIntegrationStatusReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalMerchantIntegrationStatusReadResult{}, ErrPayPalMerchantIntegrationStatusProvider
	}
	if permission.Operation != PayPalMerchantIntegrationStatusReadOperation ||
		permission.ExactOAuthScope != PayPalMerchantIntegrationStatusReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed || !permission.BroadScopeAcknowledged {
		return PayPalMerchantIntegrationStatusReadResult{}, ErrPayPalMerchantIntegrationStatusPermission
	}
	if query.PartnerAlias != PayPalMerchantIntegrationPartnerAlias ||
		query.SellerAlias != PayPalMerchantIntegrationSellerAlias {
		return PayPalMerchantIntegrationStatusReadResult{}, ErrPayPalMerchantIntegrationStatusQuery
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalMerchantIntegrationStatusReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalMerchantIntegrationStatusReadResult{}, ErrPayPalMerchantIntegrationStatusProvider
	}
	raw, err := service.provider.ShowSellerStatus(readContext, PayPalMerchantIntegrationStatusProviderQuery{
		PartnerID:  "BHG-PARTNER-MERCHANT-SYNTHETIC",
		MerchantID: "BHG-SELLER-MERCHANT-SYNTHETIC",
	})
	if err != nil || readContext.Err() != nil {
		return PayPalMerchantIntegrationStatusReadResult{}, ErrPayPalMerchantIntegrationStatusProvider
	}
	projection, err := projectPayPalMerchantIntegrationStatus(raw)
	if err != nil {
		return PayPalMerchantIntegrationStatusReadResult{}, err
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return PayPalMerchantIntegrationStatusReadResult{}, ErrPayPalMerchantIntegrationStatusProvider
	}
	resultBytes, err := json.Marshal(projection)
	if err != nil {
		return PayPalMerchantIntegrationStatusReadResult{}, ErrPayPalMerchantIntegrationStatusResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	queryDigest := payPalMerchantIntegrationStatusQueryDigest(query)
	return PayPalMerchantIntegrationStatusReadResult{
		State:         "synthetic_fixture",
		SyntheticOnly: true,
		Disclosure:    "Synthetic fixture only. The Partner Referrals v1 seller-status API is deprecated and partner-only. Its response can contain seller identity, API credentials, OAuth tokens, scopes, and action links; this projection omits those fields. Status values do not establish seller eligibility. No provider account was contacted.",
		Permission: PayPalMerchantIntegrationStatusPermissionReceipt{
			Operation:               PayPalMerchantIntegrationStatusReadOperation,
			ProviderOperation:       PayPalMerchantIntegrationStatusReadEndpoint,
			ExactOAuthScope:         PayPalMerchantIntegrationStatusReadScope,
			ScopeName:               PayPalMerchantIntegrationStatusReadScopeName,
			OperationAccess:         "read_only",
			ScopeCapability:         "broad_seller_management",
			ScopeWriteCapable:       true,
			APIVersionStatus:        "deprecated_partner_only",
			OwnerConfirmed:          true,
			BroadScopeAcknowledged:  true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Seller:  projection,
		Receipt: newPayPalMerchantIntegrationStatusReadReceipt(queryDigest, resultDigest, createdAt),
	}, nil
}

func projectPayPalMerchantIntegrationStatus(raw PayPalMerchantIntegrationProviderStatus) (PayPalMerchantIntegrationStatusProjection, error) {
	if raw.PartnerID != "BHG-PARTNER-MERCHANT-SYNTHETIC" ||
		raw.MerchantID != "BHG-SELLER-MERCHANT-SYNTHETIC" ||
		raw.TrackingID == "" || len(raw.TrackingID) > 128 ||
		len(raw.GivenName) > 128 || len(raw.Surname) > 128 || len(raw.LegalName) > 256 ||
		len(raw.PrimaryEmail) > 256 || len(raw.DateCreated) > 64 ||
		len(raw.Products) > PayPalMerchantIntegrationMaxRecords ||
		len(raw.GrantedPermissions) > PayPalMerchantIntegrationMaxRecords ||
		len(raw.OAuthIntegrations) > PayPalMerchantIntegrationMaxRecords ||
		len(raw.Limitations) > PayPalMerchantIntegrationMaxRecords ||
		len(raw.Capabilities) > PayPalMerchantIntegrationMaxRecords {
		return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
	}
	projection := PayPalMerchantIntegrationStatusProjection{
		PartnerAlias:           PayPalMerchantIntegrationPartnerAlias,
		SellerAlias:            PayPalMerchantIntegrationSellerAlias,
		PaymentsReceivable:     raw.PaymentsReceivable,
		PrimaryEmailConfirmed:  raw.PrimaryEmailConfirmed,
		ProductCount:           len(raw.Products),
		GrantedPermissionCount: len(raw.GrantedPermissions),
		OAuthIntegrationCount:  len(raw.OAuthIntegrations),
		CapabilityCount:        len(raw.Capabilities),
		LimitationCount:        len(raw.Limitations),
	}
	for _, product := range raw.Products {
		if product.Name == "" || len(product.Name) > 128 || len(product.Status) > 64 ||
			len(product.VettingStatus) > 64 || len(product.Capabilities) > PayPalMerchantIntegrationMaxRecords {
			return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
		}
		if product.Status == "ACTIVE" || product.VettingStatus == "APPROVED" || product.VettingStatus == "SUBSCRIBED" {
			projection.ActiveProductCount++
		}
		projection.ProductCapabilityCount += len(product.Capabilities)
		for _, capability := range product.Capabilities {
			if capability == "" || len(capability) > 128 {
				return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
			}
		}
	}
	for _, permission := range raw.GrantedPermissions {
		if permission == "" || len(permission) > 128 {
			return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
		}
	}
	if raw.APICredentials != nil {
		if raw.APICredentials.Signature != nil {
			if len(raw.APICredentials.Signature.APIUserName) > 256 ||
				len(raw.APICredentials.Signature.APIPassword) > 512 ||
				len(raw.APICredentials.Signature.Signature) > 512 {
				return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
			}
			projection.APICredentialMethodCount++
		}
		if raw.APICredentials.Certificate != nil {
			if len(raw.APICredentials.Certificate.APIUserName) > 256 ||
				len(raw.APICredentials.Certificate.APIPassword) > 512 ||
				len(raw.APICredentials.Certificate.Fingerprint) > 256 ||
				len(raw.APICredentials.Certificate.DownloadLink) > 2048 {
				return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
			}
			projection.APICredentialMethodCount++
		}
	}
	for _, integration := range raw.OAuthIntegrations {
		if integration.IntegrationType == "" || len(integration.IntegrationType) > 64 ||
			integration.IntegrationMethod == "" || len(integration.IntegrationMethod) > 64 ||
			(integration.Status != "A" && integration.Status != "I") ||
			len(integration.ThirdParty) > PayPalMerchantIntegrationMaxRecords {
			return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
		}
		if integration.Status == "A" {
			projection.ActiveOAuthIntegrationCount++
		}
		for _, thirdParty := range integration.ThirdParty {
			if len(thirdParty.PartnerClientID) > 256 || len(thirdParty.MerchantClientID) > 256 ||
				len(thirdParty.AccessToken) > 4096 || len(thirdParty.RefreshToken) > 4096 ||
				len(thirdParty.Scopes) > PayPalMerchantIntegrationMaxRecords {
				return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
			}
			projection.OAuthScopeCount += len(thirdParty.Scopes)
			for _, scope := range thirdParty.Scopes {
				if scope == "" || len(scope) > 512 {
					return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
				}
			}
		}
	}
	for _, limitation := range raw.Limitations {
		if limitation.Name == "" || len(limitation.Name) > 128 || len(limitation.Restrictions) > PayPalMerchantIntegrationMaxRecords {
			return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
		}
		for _, restriction := range limitation.Restrictions {
			if restriction == "" || len(restriction) > 512 {
				return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
			}
		}
	}
	for _, capability := range raw.Capabilities {
		if capability.Name == "" || len(capability.Name) > 128 || len(capability.Status) > 64 ||
			len(capability.Limits) > PayPalMerchantIntegrationMaxRecords {
			return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
		}
		if capability.Status == "ACTIVE" || capability.Status == "SUBSCRIBED" {
			projection.ActiveCapabilityCount++
		}
		for _, limit := range capability.Limits {
			if limit.Type == "" || len(limit.Type) > 64 {
				return PayPalMerchantIntegrationStatusProjection{}, ErrPayPalMerchantIntegrationStatusResult
			}
		}
	}
	return projection, nil
}

func payPalMerchantIntegrationStatusQueryDigest(query PayPalMerchantIntegrationStatusReadQuery) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("bhg/paypal-merchant-integration-status-query/v1\n%s\n%s\n%s\n%s\n%s",
		PayPalMerchantIntegrationStatusReadOperation,
		PayPalMerchantIntegrationStatusReadEndpoint,
		PayPalMerchantIntegrationStatusReadScope,
		query.PartnerAlias,
		query.SellerAlias,
	)))
	return hex.EncodeToString(digest[:])
}

func newPayPalMerchantIntegrationStatusReadReceipt(
	queryDigest string,
	resultDigest string,
	createdAt time.Time,
) PayPalMerchantIntegrationStatusReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-merchant-integration-status-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalMerchantIntegrationStatusReadOperation,
		PayPalMerchantIntegrationStatusReadEndpoint,
		PayPalMerchantIntegrationStatusReadScope,
		queryDigest,
		resultDigest,
		createdAt.UTC().Format(time.RFC3339Nano),
	)
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalMerchantIntegrationStatusReadReceipt{
		ReceiptID:                 "pmsr_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalMerchantIntegrationStatusReadOperation,
		ProviderOperation:         PayPalMerchantIntegrationStatusReadEndpoint,
		ExactOAuthScope:           PayPalMerchantIntegrationStatusReadScope,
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

type syntheticPayPalMerchantIntegrationStatusReadProvider struct{}

func (syntheticPayPalMerchantIntegrationStatusReadProvider) ShowSellerStatus(
	_ context.Context,
	query PayPalMerchantIntegrationStatusProviderQuery,
) (PayPalMerchantIntegrationProviderStatus, error) {
	if query.PartnerID != "BHG-PARTNER-MERCHANT-SYNTHETIC" ||
		query.MerchantID != "BHG-SELLER-MERCHANT-SYNTHETIC" {
		return PayPalMerchantIntegrationProviderStatus{}, ErrPayPalMerchantIntegrationStatusProvider
	}
	return PayPalMerchantIntegrationProviderStatus{
		PartnerID:             "BHG-PARTNER-MERCHANT-SYNTHETIC",
		MerchantID:            "BHG-SELLER-MERCHANT-SYNTHETIC",
		TrackingID:            "LOCAL-SYNTHETIC-TRACKING-001",
		GivenName:             "Synthetic",
		Surname:               "Seller",
		LegalName:             "Synthetic Seller LLC",
		PrimaryEmail:          "seller@example.invalid",
		DateCreated:           "2026-01-01T00:00:00Z",
		PaymentsReceivable:    true,
		PrimaryEmailConfirmed: true,
		Products: []PayPalMerchantIntegrationProviderProduct{
			{Name: "EXPRESS_CHECKOUT", Status: "ACTIVE", VettingStatus: "APPROVED", Capabilities: []string{"PAYMENT", "REFUND"}},
			{Name: "PPCP", Status: "PENDING", VettingStatus: "PENDING"},
		},
		GrantedPermissions: []string{"EXPRESS_CHECKOUT"},
		APICredentials: &PayPalMerchantIntegrationProviderCredentials{
			Signature: &PayPalMerchantIntegrationProviderSignature{
				APIUserName: "synthetic-api-user-must-not-escape",
				APIPassword: "synthetic-api-password-must-not-escape",
				Signature:   "synthetic-signature-must-not-escape",
			},
			Certificate: &PayPalMerchantIntegrationProviderCertificate{
				APIUserName:  "synthetic-cert-user-must-not-escape",
				APIPassword:  "synthetic-cert-password-must-not-escape",
				Fingerprint:  "synthetic-fingerprint-must-not-escape",
				DownloadLink: "https://www.sandbox.paypal.com/synthetic-certificate-must-not-escape",
			},
		},
		OAuthIntegrations: []PayPalMerchantIntegrationProviderOAuth{
			{
				IntegrationType:   "FIRST_PARTY_INTEGRATED",
				IntegrationMethod: "PAYPAL",
				Status:            "A",
				ThirdParty: []PayPalMerchantIntegrationProviderThirdParty{
					{
						PartnerClientID:  "synthetic-partner-client-id-must-not-escape",
						MerchantClientID: "synthetic-merchant-client-id-must-not-escape",
						Scopes:           []string{"https://uri.paypal.com/services/payments/payment"},
						AccessToken:      "synthetic-access-token-must-not-escape",
						RefreshToken:     "synthetic-refresh-token-must-not-escape",
					},
				},
			},
		},
		Limitations: []PayPalMerchantIntegrationProviderLimitation{
			{Name: "SYNTHETIC-LIMITATION", Restrictions: []string{"SYNTHETIC-RESTRICTION"}},
		},
		Capabilities: []PayPalMerchantIntegrationProviderCapability{
			{Name: "APPLE_PAY", Status: "ACTIVE", Limits: []PayPalMerchantIntegrationProviderLimit{{Type: "GENERAL"}}},
		},
	}, nil
}
