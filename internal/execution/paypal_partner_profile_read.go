package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	PayPalPartnerProfileReadOperation  = "paypal.partner_referrals.partner_profile.read"
	PayPalPartnerProfileReadEndpoint   = "GET /v1/customer/partners/{id}"
	PayPalPartnerProfileReadScope      = "https://uri.paypal.com/services/customer/partner"
	PayPalPartnerProfileScopeName      = "Manage seller resources"
	PayPalPartnerProfileSyntheticID    = "BHG-SYNTHETIC-PARTNER-ACCOUNT-001"
	PayPalPartnerProfileReferenceAlias = "BHG-SYNTHETIC-PARTNER-PROFILE-001"
	PayPalPartnerProfileReadTimeout    = 5 * time.Second
	PayPalPartnerProfileMaxRecords     = 32
	PayPalPartnerProfileMaxText        = 2048
)

var (
	ErrPayPalPartnerProfilePermission = errors.New("PayPal partner profile read permission is invalid")
	ErrPayPalPartnerProfileProvider   = errors.New("PayPal partner profile reader is unavailable")
	ErrPayPalPartnerProfileResult     = errors.New("PayPal partner profile result is invalid")
)

// PayPalPartnerProfileReadPermission records the exact local confirmations.
// It is not evidence of PayPal account permission or merchant authority.
type PayPalPartnerProfileReadPermission struct {
	Operation              string
	ExactOAuthScope        string
	ReadOnly               bool
	OwnerConfirmed         bool
	BroadScopeAcknowledged bool
}

// PayPalPartnerProfileProviderQuery contains only the fixed synthetic alias.
type PayPalPartnerProfileProviderQuery struct {
	PartnerID string
}

// PayPalPartnerProfileRaw represents the sensitive shape returned by the
// deprecated partner profile endpoint. Values are consumed only by the local
// synthetic fixture and are reduced to bounded counts and presence flags.
type PayPalPartnerProfileRaw struct {
	PartnerID              string
	LaunchType             string
	ReceivesCredential     bool
	ProductSelection       string
	LogoURL                string
	NotificationURL        string
	IntegrationPreferences []PayPalPartnerIntegrationPreference
	RegionPreferences      []PayPalPartnerRegionPreference
	AgreementTypes         []string
	DisplayName            string
}

type PayPalPartnerIntegrationPreference struct {
	Product         string
	IntegrationType string
	CredentialType  string
	Permissions     []string
}

type PayPalPartnerRegionPreference struct {
	CountryCode        string
	ProductPreferences []PayPalPartnerProductPreference
}

type PayPalPartnerProductPreference struct {
	Product       string
	URL           string
	ReturnMessage []PayPalPartnerReturnMessage
}

type PayPalPartnerReturnMessage struct {
	Message      string
	LanguageCode string
}

type paypalPartnerProfileReadProvider interface {
	ShowPartnerProfile(context.Context, PayPalPartnerProfileProviderQuery) (PayPalPartnerProfileRaw, error)
}

type PayPalPartnerProfilePermissionReceipt struct {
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

// PayPalPartnerProfileProjection intentionally excludes partner identifiers,
// names, URLs, agreement names, credential details, and permission values.
type PayPalPartnerProfileProjection struct {
	ReferenceAlias             string `json:"reference_alias"`
	ReceivesCredential         bool   `json:"receives_credential"`
	ProductSelectionPresent    bool   `json:"product_selection_present"`
	LogoURLPresent             bool   `json:"logo_url_present"`
	NotificationURLPresent     bool   `json:"notification_url_present"`
	DisplayNamePresent         bool   `json:"display_name_present"`
	IntegrationPreferenceCount int    `json:"integration_preference_count"`
	CredentialTypeEntryCount   int    `json:"credential_type_entry_count"`
	PermissionEntryCount       int    `json:"permission_entry_count"`
	RegionPreferenceCount      int    `json:"region_preference_count"`
	ProductPreferenceCount     int    `json:"product_preference_count"`
	ReturnMessageCount         int    `json:"return_message_count"`
	AgreementTypeCount         int    `json:"agreement_type_count"`
}

type PayPalPartnerProfileReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	ReferenceAlias            string    `json:"reference_alias"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ScopeWriteCapable         bool      `json:"scope_write_capable"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalPartnerProfileReadResult struct {
	State         string                                `json:"state"`
	SyntheticOnly bool                                  `json:"synthetic_only"`
	Disclosure    string                                `json:"disclosure"`
	Permission    PayPalPartnerProfilePermissionReceipt `json:"permission"`
	Profile       PayPalPartnerProfileProjection        `json:"profile"`
	Receipt       PayPalPartnerProfileReadReceipt       `json:"receipt"`
}

type PayPalPartnerProfileReadService struct {
	provider paypalPartnerProfileReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalPartnerProfileReadService returns a local deterministic
// fixture. It has no credential source, network client, or provider transport.
func NewSyntheticPayPalPartnerProfileReadService() *PayPalPartnerProfileReadService {
	return &PayPalPartnerProfileReadService{
		provider: syntheticPayPalPartnerProfileReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalPartnerProfileReadService) Show(
	ctx context.Context,
	permission PayPalPartnerProfileReadPermission,
) (PayPalPartnerProfileReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalPartnerProfileReadResult{}, ErrPayPalPartnerProfileProvider
	}
	if permission.Operation != PayPalPartnerProfileReadOperation ||
		permission.ExactOAuthScope != PayPalPartnerProfileReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed || !permission.BroadScopeAcknowledged {
		return PayPalPartnerProfileReadResult{}, ErrPayPalPartnerProfilePermission
	}

	readContext, cancel := context.WithTimeout(ctx, PayPalPartnerProfileReadTimeout)
	defer cancel()
	if err := readContext.Err(); err != nil {
		return PayPalPartnerProfileReadResult{}, ErrPayPalPartnerProfileProvider
	}
	raw, err := service.provider.ShowPartnerProfile(readContext, PayPalPartnerProfileProviderQuery{
		PartnerID: PayPalPartnerProfileSyntheticID,
	})
	if err != nil || readContext.Err() != nil {
		return PayPalPartnerProfileReadResult{}, ErrPayPalPartnerProfileProvider
	}
	projection, err := projectPayPalPartnerProfile(raw)
	if err != nil {
		return PayPalPartnerProfileReadResult{}, err
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return PayPalPartnerProfileReadResult{}, ErrPayPalPartnerProfileProvider
	}
	resultBytes, err := json.Marshal(projection)
	if err != nil {
		return PayPalPartnerProfileReadResult{}, ErrPayPalPartnerProfileResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	queryDigest := payPalPartnerProfileQueryDigest()
	return PayPalPartnerProfileReadResult{
		State: "synthetic_fixture", SyntheticOnly: true,
		Disclosure: "Synthetic fixture only. Partner Referrals v1 is deprecated and partner-only. Names, partner IDs, URLs, agreement terms, regions, credential values, and permission values are omitted; only bounded counts and presence flags are shown.",
		Permission: PayPalPartnerProfilePermissionReceipt{
			Operation: PayPalPartnerProfileReadOperation, ProviderOperation: PayPalPartnerProfileReadEndpoint,
			ExactOAuthScope: PayPalPartnerProfileReadScope, ScopeName: PayPalPartnerProfileScopeName,
			OperationAccess: "read_only", ScopeCapability: "broad_seller_management", ScopeWriteCapable: true,
			APIVersionStatus: "deprecated_partner_only", OwnerConfirmed: true, BroadScopeAcknowledged: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Profile: projection,
		Receipt: newPayPalPartnerProfileReadReceipt(queryDigest, resultDigest, createdAt),
	}, nil
}

func projectPayPalPartnerProfile(raw PayPalPartnerProfileRaw) (PayPalPartnerProfileProjection, error) {
	if raw.PartnerID != PayPalPartnerProfileSyntheticID ||
		!boundedPartnerProfileText(raw.LaunchType, 128) ||
		!boundedPartnerProfileText(raw.ProductSelection, 128) ||
		!boundedPartnerProfileText(raw.LogoURL, PayPalPartnerProfileMaxText) ||
		!boundedPartnerProfileText(raw.NotificationURL, PayPalPartnerProfileMaxText) ||
		!boundedPartnerProfileText(raw.DisplayName, 256) ||
		len(raw.IntegrationPreferences) > PayPalPartnerProfileMaxRecords ||
		len(raw.RegionPreferences) > PayPalPartnerProfileMaxRecords ||
		len(raw.AgreementTypes) > PayPalPartnerProfileMaxRecords {
		return PayPalPartnerProfileProjection{}, ErrPayPalPartnerProfileResult
	}

	projection := PayPalPartnerProfileProjection{
		ReferenceAlias:             PayPalPartnerProfileReferenceAlias,
		ReceivesCredential:         raw.ReceivesCredential,
		ProductSelectionPresent:    strings.TrimSpace(raw.ProductSelection) != "",
		LogoURLPresent:             strings.TrimSpace(raw.LogoURL) != "",
		NotificationURLPresent:     strings.TrimSpace(raw.NotificationURL) != "",
		DisplayNamePresent:         strings.TrimSpace(raw.DisplayName) != "",
		IntegrationPreferenceCount: len(raw.IntegrationPreferences),
		RegionPreferenceCount:      len(raw.RegionPreferences),
		AgreementTypeCount:         len(raw.AgreementTypes),
	}
	for _, preference := range raw.IntegrationPreferences {
		if !boundedPartnerProfileText(preference.Product, 128) ||
			!boundedPartnerProfileText(preference.IntegrationType, 128) ||
			!boundedPartnerProfileText(preference.CredentialType, 128) ||
			len(preference.Permissions) > PayPalPartnerProfileMaxRecords {
			return PayPalPartnerProfileProjection{}, ErrPayPalPartnerProfileResult
		}
		if preference.CredentialType != "" {
			projection.CredentialTypeEntryCount++
		}
		projection.PermissionEntryCount += len(preference.Permissions)
		for _, permission := range preference.Permissions {
			if !boundedPartnerProfileText(permission, 128) {
				return PayPalPartnerProfileProjection{}, ErrPayPalPartnerProfileResult
			}
		}
	}
	for _, region := range raw.RegionPreferences {
		if !boundedPartnerProfileText(region.CountryCode, 8) || len(region.ProductPreferences) > PayPalPartnerProfileMaxRecords {
			return PayPalPartnerProfileProjection{}, ErrPayPalPartnerProfileResult
		}
		projection.ProductPreferenceCount += len(region.ProductPreferences)
		for _, product := range region.ProductPreferences {
			if !boundedPartnerProfileText(product.Product, 128) ||
				!boundedPartnerProfileText(product.URL, PayPalPartnerProfileMaxText) ||
				len(product.ReturnMessage) > PayPalPartnerProfileMaxRecords {
				return PayPalPartnerProfileProjection{}, ErrPayPalPartnerProfileResult
			}
			projection.ReturnMessageCount += len(product.ReturnMessage)
			for _, message := range product.ReturnMessage {
				if !boundedPartnerProfileText(message.Message, 255) || !boundedPartnerProfileText(message.LanguageCode, 32) {
					return PayPalPartnerProfileProjection{}, ErrPayPalPartnerProfileResult
				}
			}
		}
	}
	for _, agreement := range raw.AgreementTypes {
		if !boundedPartnerProfileText(agreement, 128) {
			return PayPalPartnerProfileProjection{}, ErrPayPalPartnerProfileResult
		}
	}
	if projection.PermissionEntryCount > PayPalPartnerProfileMaxRecords*PayPalPartnerProfileMaxRecords ||
		projection.ProductPreferenceCount > PayPalPartnerProfileMaxRecords*PayPalPartnerProfileMaxRecords ||
		projection.ReturnMessageCount > PayPalPartnerProfileMaxRecords*PayPalPartnerProfileMaxRecords {
		return PayPalPartnerProfileProjection{}, ErrPayPalPartnerProfileResult
	}
	return projection, nil
}

func boundedPartnerProfileText(value string, maximum int) bool {
	return len(value) <= maximum && (value == "" || strings.TrimSpace(value) != "")
}

func payPalPartnerProfileQueryDigest() string {
	canonical := fmt.Sprintf("bhg/paypal-partner-profile-show/v1\n%s\n%s", PayPalPartnerProfileReadEndpoint, PayPalPartnerProfileSyntheticID)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalPartnerProfileReadReceipt(queryDigest, resultDigest string, createdAt time.Time) PayPalPartnerProfileReadReceipt {
	canonical, _ := json.Marshal(struct {
		Operation    string    `json:"operation"`
		Partner      string    `json:"reference_alias"`
		QueryDigest  string    `json:"query_sha256"`
		ResultDigest string    `json:"result_sha256"`
		CreatedAt    time.Time `json:"created_at"`
	}{PayPalPartnerProfileReadOperation, PayPalPartnerProfileReferenceAlias, queryDigest, resultDigest, createdAt})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalPartnerProfileReadReceipt{
		ReceiptID: "pppf_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: createdAt,
		Operation: PayPalPartnerProfileReadOperation, ProviderOperation: PayPalPartnerProfileReadEndpoint,
		ExactOAuthScope: PayPalPartnerProfileReadScope, ReferenceAlias: PayPalPartnerProfileReferenceAlias,
		QuerySHA256: queryDigest, ResultSHA256: resultDigest, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ScopeWriteCapable: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalPartnerProfileReadProvider struct{}

func (syntheticPayPalPartnerProfileReadProvider) ShowPartnerProfile(
	_ context.Context,
	query PayPalPartnerProfileProviderQuery,
) (PayPalPartnerProfileRaw, error) {
	if query.PartnerID != PayPalPartnerProfileSyntheticID {
		return PayPalPartnerProfileRaw{}, ErrPayPalPartnerProfileResult
	}
	return PayPalPartnerProfileRaw{
		PartnerID: PayPalPartnerProfileSyntheticID, LaunchType: "FULL_BROWSER", ReceivesCredential: true,
		ProductSelection: "SYNTHETIC-SELECTION-PRIVATE", LogoURL: "https://example.invalid/private/logo",
		NotificationURL: "https://example.invalid/private/notification", DisplayName: "Synthetic Partner Private Name",
		IntegrationPreferences: []PayPalPartnerIntegrationPreference{{
			Product: "SYNTHETIC-PRODUCT-PRIVATE", IntegrationType: "SYNTHETIC-INTEGRATION-PRIVATE",
			CredentialType: "SYNTHETIC-CREDENTIAL-TYPE-PRIVATE", Permissions: []string{"SYNTHETIC-PERMISSION-PRIVATE"},
		}},
		RegionPreferences: []PayPalPartnerRegionPreference{{
			CountryCode: "ZZ", ProductPreferences: []PayPalPartnerProductPreference{{
				Product: "SYNTHETIC-REGION-PRODUCT-PRIVATE", URL: "https://example.invalid/private/return",
				ReturnMessage: []PayPalPartnerReturnMessage{{Message: "Synthetic private seller-facing text", LanguageCode: "en_US"}},
			}},
		}},
		AgreementTypes: []string{"SYNTHETIC-AGREEMENT-PRIVATE"},
	}, nil
}
