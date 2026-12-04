package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

const (
	PayPalPaymentExperienceProfileListOperation = "paypal.payment_experience.web_profiles.list.read"
	PayPalPaymentExperienceProfileListEndpoint  = "GET /v1/payment-experience/web-profiles"
	PayPalPaymentExperienceProfilePaymentScope  = "https://uri.paypal.com/services/payments/payment"
	PayPalPaymentExperienceProfileRealtimeScope = "https://uri.paypal.com/services/payments/realtimepayment"
	PayPalPaymentExperienceProfileMaxResults    = 20
	PayPalPaymentExperienceProfileReadTimeout   = 5 * time.Second
)

var (
	ErrPayPalPaymentExperienceProfilesPermission = errors.New("PayPal Payment Experience profile permission is invalid")
	ErrPayPalPaymentExperienceProfilesProvider   = errors.New("PayPal Payment Experience profile reader is unavailable")
	ErrPayPalPaymentExperienceProfilesResult     = errors.New("PayPal Payment Experience profile result is invalid")
	payPalPaymentExperienceProfileIDPattern      = regexp.MustCompile(`^BHG-SYNTH-PROFILE-[0-9]{4}$`)
	payPalPaymentExperienceProfileLocales        = map[string]struct{}{
		"AU": {}, "AT": {}, "BE": {}, "BR": {}, "CA": {}, "CH": {}, "CN": {}, "DE": {}, "ES": {},
		"GB": {}, "FR": {}, "IT": {}, "NL": {}, "PL": {}, "PT": {}, "RU": {}, "US": {},
		"da_DK": {}, "he_IL": {}, "id_ID": {}, "ja_JP": {}, "no_NO": {}, "pt_BR": {}, "ru_RU": {},
		"sv_SE": {}, "th_TH": {}, "zh_CN": {}, "zh_HK": {}, "zh_TW": {},
	}
)

// PayPalPaymentExperienceProfilesReadPermission is local review context. It is
// not provider permission evidence and cannot qualify a dispatch gate.
type PayPalPaymentExperienceProfilesReadPermission struct {
	Operation                     string
	ReadOnly                      bool
	OwnerConfirmed                bool
	ScopeAlternativesAcknowledged bool
}

type PayPalPaymentExperienceProfilesListQuery struct {
	MaximumResults int
}

type PayPalPaymentExperienceProfileProviderQuery struct {
	MaximumResults int
}

// PayPalPaymentExperienceProfileRaw models the provider-shaped fixture. Fields
// that may contain merchant labels, external URLs, links, or payment details
// are intentionally excluded from the public projection.
type PayPalPaymentExperienceProfileRaw struct {
	ID              string
	Name            string
	Temporary       bool
	LandingPageType string
	UserAction      string
	NoShipping      *int
	AddressOverride *int
	LocaleCode      string
	BrandName       string
	LogoImage       string
	PendingURL      string
	MutationLinks   []string
}

type paypalPaymentExperienceProfilesReadProvider interface {
	ListWebProfiles(context.Context, PayPalPaymentExperienceProfileProviderQuery) ([]PayPalPaymentExperienceProfileRaw, error)
}

type PayPalPaymentExperienceProfilesPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	OAuthScopeAlternatives  []string `json:"oauth_scope_alternatives"`
	ScopeDescription        string   `json:"scope_description"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	ScopeAcknowledged       bool     `json:"scope_alternatives_acknowledged"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalPaymentExperienceProfileProjection struct {
	ProfileID           string `json:"profile_id"`
	Temporary           bool   `json:"temporary"`
	LandingPageType     string `json:"landing_page_type"`
	PaymentAction       string `json:"payment_action"`
	ShippingAddressMode string `json:"shipping_address_mode"`
	AddressOverrideMode string `json:"address_override_mode"`
	LocaleCode          string `json:"locale_code"`
}

type PayPalPaymentExperienceProfilesReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	OAuthScopeAlternatives    []string  `json:"oauth_scope_alternatives"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	MaximumResults            int       `json:"maximum_results"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalPaymentExperienceProfilesListResponse struct {
	State         string                                           `json:"state"`
	SyntheticOnly bool                                             `json:"synthetic_only"`
	Profiles      []PayPalPaymentExperienceProfileProjection       `json:"profiles"`
	Permission    PayPalPaymentExperienceProfilesPermissionReceipt `json:"permission"`
	Receipt       PayPalPaymentExperienceProfilesReadReceipt       `json:"receipt"`
}

type PayPalPaymentExperienceProfilesReadService struct {
	provider paypalPaymentExperienceProfilesReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalPaymentExperienceProfilesReadService returns a fixed
// local reader. It does not load credentials or contact PayPal.
func NewSyntheticPayPalPaymentExperienceProfilesReadService() *PayPalPaymentExperienceProfilesReadService {
	return &PayPalPaymentExperienceProfilesReadService{
		provider: syntheticPayPalPaymentExperienceProfilesReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalPaymentExperienceProfilesReadService) List(
	ctx context.Context,
	query PayPalPaymentExperienceProfilesListQuery,
	permission PayPalPaymentExperienceProfilesReadPermission,
) (PayPalPaymentExperienceProfilesListResponse, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesProvider
	}
	if permission.Operation != PayPalPaymentExperienceProfileListOperation || !permission.ReadOnly ||
		!permission.OwnerConfirmed || !permission.ScopeAlternativesAcknowledged {
		return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesPermission
	}
	if query.MaximumResults != 0 && query.MaximumResults != PayPalPaymentExperienceProfileMaxResults {
		return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesResult
	}

	readContext, cancel := context.WithTimeout(ctx, PayPalPaymentExperienceProfileReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesProvider
	}
	providerQuery := PayPalPaymentExperienceProfileProviderQuery{MaximumResults: PayPalPaymentExperienceProfileMaxResults}
	rawProfiles, err := service.provider.ListWebProfiles(readContext, providerQuery)
	if err != nil || readContext.Err() != nil {
		return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesProvider
	}
	if len(rawProfiles) == 0 || len(rawProfiles) > PayPalPaymentExperienceProfileMaxResults {
		return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesResult
	}

	profiles := make([]PayPalPaymentExperienceProfileProjection, 0, len(rawProfiles))
	seen := make(map[string]struct{}, len(rawProfiles))
	for _, raw := range rawProfiles {
		profile, ok := projectPayPalPaymentExperienceProfile(raw)
		if !ok {
			return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesResult
		}
		if _, exists := seen[profile.ProfileID]; exists {
			return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesResult
		}
		seen[profile.ProfileID] = struct{}{}
		profiles = append(profiles, profile)
	}

	now := service.now().UTC()
	if now.IsZero() {
		return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesProvider
	}
	resultBytes, err := json.Marshal(profiles)
	if err != nil {
		return PayPalPaymentExperienceProfilesListResponse{}, ErrPayPalPaymentExperienceProfilesResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	querySHA256 := payPalPaymentExperienceProfilesQueryDigest()
	receipt := newPayPalPaymentExperienceProfilesReadReceipt(querySHA256, resultSHA256, len(profiles), now)

	return PayPalPaymentExperienceProfilesListResponse{
		State: "known", SyntheticOnly: true, Profiles: profiles,
		Permission: PayPalPaymentExperienceProfilesPermissionReceipt{
			Operation:              PayPalPaymentExperienceProfileListOperation,
			ProviderOperation:      PayPalPaymentExperienceProfileListEndpoint,
			OAuthScopeAlternatives: payPalPaymentExperienceProfileScopeAlternatives(),
			ScopeDescription:       "Either alternative is broader than this fixed read: the special payments/payment scope is available to internal clients only; payments/realtimepayment also permits real-time payment intents and profile management.",
			Access:                 "read_only", OwnerConfirmed: true, ScopeAcknowledged: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Receipt: receipt,
	}, nil
}

func projectPayPalPaymentExperienceProfile(raw PayPalPaymentExperienceProfileRaw) (PayPalPaymentExperienceProfileProjection, bool) {
	if !payPalPaymentExperienceProfileIDPattern.MatchString(raw.ID) ||
		(raw.LandingPageType != "login" && raw.LandingPageType != "billing") ||
		(raw.UserAction != "" && raw.UserAction != "COMMIT") ||
		raw.NoShipping == nil || *raw.NoShipping < 0 || *raw.NoShipping > 2 ||
		raw.AddressOverride == nil || *raw.AddressOverride < 0 || *raw.AddressOverride > 1 {
		return PayPalPaymentExperienceProfileProjection{}, false
	}
	if _, ok := payPalPaymentExperienceProfileLocales[raw.LocaleCode]; !ok {
		return PayPalPaymentExperienceProfileProjection{}, false
	}

	shippingMode := "display"
	switch *raw.NoShipping {
	case 1:
		shippingMode = "hide"
	case 2:
		shippingMode = "account-default"
	}

	addressOverrideMode := "account-address"
	if *raw.AddressOverride == 1 {
		addressOverrideMode = "request-address"
	}

	paymentAction := "unspecified"
	if raw.UserAction == "COMMIT" {
		paymentAction = "commit"
	}

	return PayPalPaymentExperienceProfileProjection{
		ProfileID: raw.ID, Temporary: raw.Temporary, LandingPageType: raw.LandingPageType,
		PaymentAction: paymentAction, ShippingAddressMode: shippingMode,
		AddressOverrideMode: addressOverrideMode, LocaleCode: raw.LocaleCode,
	}, true
}

func payPalPaymentExperienceProfileScopeAlternatives() []string {
	return []string{PayPalPaymentExperienceProfilePaymentScope, PayPalPaymentExperienceProfileRealtimeScope}
}

func payPalPaymentExperienceProfilesQueryDigest() string {
	canonical := fmt.Sprintf("bhg/paypal-payment-experience-profile-list-query/v1\n%s\nlimit=%d\n%s\n%s",
		PayPalPaymentExperienceProfileListEndpoint, PayPalPaymentExperienceProfileMaxResults,
		PayPalPaymentExperienceProfilePaymentScope, PayPalPaymentExperienceProfileRealtimeScope)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalPaymentExperienceProfilesReadReceipt(querySHA256, resultSHA256 string, resultCount int, now time.Time) PayPalPaymentExperienceProfilesReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-payment-experience-profile-list-receipt/v1\n%s\n%s\n%s\n%s\n%s\ncount=%d\nlimit=%d\n%s",
		PayPalPaymentExperienceProfileListOperation, PayPalPaymentExperienceProfileListEndpoint,
		PayPalPaymentExperienceProfilePaymentScope, PayPalPaymentExperienceProfileRealtimeScope,
		querySHA256, resultCount, PayPalPaymentExperienceProfileMaxResults,
		resultSHA256+"\n"+now.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalPaymentExperienceProfilesReadReceipt{
		ReceiptID: "ppepr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: now.UTC(),
		Operation:              PayPalPaymentExperienceProfileListOperation,
		ProviderOperation:      PayPalPaymentExperienceProfileListEndpoint,
		OAuthScopeAlternatives: payPalPaymentExperienceProfileScopeAlternatives(),
		QuerySHA256:            querySHA256, ResultSHA256: resultSHA256,
		ResultCount: resultCount, MaximumResults: PayPalPaymentExperienceProfileMaxResults,
		ProviderAttempts: 1, Provider: "deterministic_synthetic_fake", SyntheticOnly: true,
		ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalPaymentExperienceProfilesReadProvider struct{}

func (syntheticPayPalPaymentExperienceProfilesReadProvider) ListWebProfiles(
	ctx context.Context,
	query PayPalPaymentExperienceProfileProviderQuery,
) ([]PayPalPaymentExperienceProfileRaw, error) {
	if ctx == nil || ctx.Err() != nil || query.MaximumResults != PayPalPaymentExperienceProfileMaxResults {
		return nil, ErrPayPalPaymentExperienceProfilesProvider
	}
	showShipping := 0
	useRequestAddress := 1
	hideShipping := 1
	useAccountAddress := 0
	return []PayPalPaymentExperienceProfileRaw{
		{
			ID: "BHG-SYNTH-PROFILE-0001", Name: "Private synthetic profile name", Temporary: false,
			LandingPageType: "login", UserAction: "COMMIT", NoShipping: &showShipping,
			AddressOverride: &useRequestAddress, LocaleCode: "US", BrandName: "Private synthetic brand",
			LogoImage: "https://example.test/private-logo.png", PendingURL: "https://example.test/private-return",
			MutationLinks: []string{"https://example.test/paypal/web-profiles/BHG-SYNTH-PROFILE-0001"},
		},
		{
			ID: "BHG-SYNTH-PROFILE-0002", Name: "Private second synthetic profile", Temporary: true,
			LandingPageType: "billing", UserAction: "", NoShipping: &hideShipping,
			AddressOverride: &useAccountAddress, LocaleCode: "DE", BrandName: "Private second brand",
			LogoImage: "https://example.test/private-logo-2.png", PendingURL: "https://example.test/private-return-2",
			MutationLinks: []string{"https://example.test/paypal/web-profiles/BHG-SYNTH-PROFILE-0002"},
		},
	}, nil
}
