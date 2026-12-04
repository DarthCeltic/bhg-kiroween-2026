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
	PayPalPaymentExperienceProfileDetailOperation = "paypal.payment_experience.web_profiles.show.read"
	PayPalPaymentExperienceProfileDetailEndpoint  = "GET /v1/payment-experience/web-profiles/{id}"
	PayPalPaymentExperienceProfileDetailScope     = "https://uri.paypal.com/services/payments/payment"
	PayPalPaymentExperienceProfileDetailID        = "BHG-SYNTH-PROFILE-0001"
	PayPalPaymentExperienceProfileDetailTimeout   = 5 * time.Second
)

var (
	ErrPayPalPaymentExperienceProfileDetailPermission = errors.New("PayPal Payment Experience profile detail permission is invalid")
	ErrPayPalPaymentExperienceProfileDetailQuery      = errors.New("PayPal Payment Experience profile detail query is invalid")
	ErrPayPalPaymentExperienceProfileDetailNotFound   = errors.New("synthetic PayPal Payment Experience profile was not found")
	ErrPayPalPaymentExperienceProfileDetailProvider   = errors.New("PayPal Payment Experience profile detail provider is unavailable")
	ErrPayPalPaymentExperienceProfileDetailResult     = errors.New("PayPal Payment Experience profile detail result is invalid")
)

// PayPalPaymentExperienceProfileDetailReadPermission is local owner-review
// context. It does not qualify connected-account permission.
type PayPalPaymentExperienceProfileDetailReadPermission struct {
	Operation         string
	ExactOAuthScope   string
	ReadOnly          bool
	OwnerConfirmed    bool
	ScopeAcknowledged bool
}

type PayPalPaymentExperienceProfileDetailReadQuery struct {
	ProfileID string
}

type PayPalPaymentExperienceProfileDetailProviderQuery struct {
	ProfileID string
}

type paypalPaymentExperienceProfileDetailReadProvider interface {
	ShowWebProfile(context.Context, PayPalPaymentExperienceProfileDetailProviderQuery) (PayPalPaymentExperienceProfileRaw, error)
}

type PayPalPaymentExperienceProfileDetailPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	OperationAccess         string `json:"operation_access"`
	ScopeWriteCapable       bool   `json:"scope_write_capable"`
	ScopeDescription        string `json:"scope_description"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	ScopeAcknowledged       bool   `json:"scope_acknowledged"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalPaymentExperienceProfileDetailReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	ProfileID                 string    `json:"profile_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ScopeWriteCapable         bool      `json:"scope_write_capable"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalPaymentExperienceProfileDetailReadResponse struct {
	State         string                                                `json:"state"`
	SyntheticOnly bool                                                  `json:"synthetic_only"`
	Disclosure    string                                                `json:"disclosure"`
	Permission    PayPalPaymentExperienceProfileDetailPermissionReceipt `json:"permission"`
	Profile       PayPalPaymentExperienceProfileProjection              `json:"profile"`
	Receipt       PayPalPaymentExperienceProfileDetailReadReceipt       `json:"receipt"`
}

type PayPalPaymentExperienceProfileDetailReadService struct {
	provider paypalPaymentExperienceProfileDetailReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalPaymentExperienceProfileDetailReadService returns a
// deterministic local fixture reader with no credentials or network transport.
func NewSyntheticPayPalPaymentExperienceProfileDetailReadService() *PayPalPaymentExperienceProfileDetailReadService {
	return &PayPalPaymentExperienceProfileDetailReadService{
		provider: syntheticPayPalPaymentExperienceProfileDetailReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalPaymentExperienceProfileDetailReadService) Show(
	ctx context.Context,
	query PayPalPaymentExperienceProfileDetailReadQuery,
	permission PayPalPaymentExperienceProfileDetailReadPermission,
) (PayPalPaymentExperienceProfileDetailReadResponse, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailProvider
	}
	if permission.Operation != PayPalPaymentExperienceProfileDetailOperation ||
		permission.ExactOAuthScope != PayPalPaymentExperienceProfileDetailScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed || !permission.ScopeAcknowledged {
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailPermission
	}
	if query.ProfileID != PayPalPaymentExperienceProfileDetailID {
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailQuery
	}

	readContext, cancel := context.WithTimeout(ctx, PayPalPaymentExperienceProfileDetailTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailProvider
	}
	raw, err := service.provider.ShowWebProfile(readContext, PayPalPaymentExperienceProfileDetailProviderQuery{ProfileID: query.ProfileID})
	if err != nil {
		if errors.Is(err, ErrPayPalPaymentExperienceProfileDetailNotFound) {
			return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailNotFound
		}
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailProvider
	}
	if readContext.Err() != nil {
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailProvider
	}
	profile, ok := redactPayPalPaymentExperienceProfileDetail(raw)
	if !ok {
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailResult
	}

	now := service.now().UTC()
	if now.IsZero() {
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailProvider
	}
	resultBytes, err := json.Marshal(profile)
	if err != nil {
		return PayPalPaymentExperienceProfileDetailReadResponse{}, ErrPayPalPaymentExperienceProfileDetailResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultHash[:])
	querySHA256 := payPalPaymentExperienceProfileDetailQueryDigest(query.ProfileID)
	return PayPalPaymentExperienceProfileDetailReadResponse{
		State: "synthetic_fixture", SyntheticOnly: true,
		Disclosure: "Synthetic fixture only. This redacted profile-settings preview is not a real merchant profile or provider-permission proof. Profile names, brand text, logo and return URLs, mutation links, and account identifiers are omitted. No provider was contacted.",
		Permission: PayPalPaymentExperienceProfileDetailPermissionReceipt{
			Operation:         PayPalPaymentExperienceProfileDetailOperation,
			ProviderOperation: PayPalPaymentExperienceProfileDetailEndpoint,
			ExactOAuthScope:   PayPalPaymentExperienceProfileDetailScope,
			OperationAccess:   "read_only", ScopeWriteCapable: true,
			ScopeDescription: "The payments/payment OAuth scope is documented for internal clients and is also used by profile create and update operations; this local read path has no mutation transport.",
			OwnerConfirmed:   true, ScopeAcknowledged: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Profile: profile,
		Receipt: newPayPalPaymentExperienceProfileDetailReadReceipt(querySHA256, resultSHA256, now),
	}, nil
}

func redactPayPalPaymentExperienceProfileDetail(raw PayPalPaymentExperienceProfileRaw) (PayPalPaymentExperienceProfileProjection, bool) {
	if raw.ID != PayPalPaymentExperienceProfileDetailID || strings.TrimSpace(raw.Name) == "" || len(raw.Name) > 50 ||
		len(raw.BrandName) > 127 || len(raw.LogoImage) > 127 || len(raw.PendingURL) > 127 ||
		len(raw.MutationLinks) > 10 {
		return PayPalPaymentExperienceProfileProjection{}, false
	}
	for _, link := range raw.MutationLinks {
		if strings.TrimSpace(link) == "" || len(link) > 2048 {
			return PayPalPaymentExperienceProfileProjection{}, false
		}
	}
	return projectPayPalPaymentExperienceProfile(raw)
}

func payPalPaymentExperienceProfileDetailQueryDigest(profileID string) string {
	canonical := fmt.Sprintf("bhg/paypal-payment-experience-profile-detail/v1\n%s\n%s\n%s",
		PayPalPaymentExperienceProfileDetailEndpoint, profileID, PayPalPaymentExperienceProfileDetailScope)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalPaymentExperienceProfileDetailReadReceipt(querySHA256, resultSHA256 string, now time.Time) PayPalPaymentExperienceProfileDetailReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-payment-experience-profile-detail-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalPaymentExperienceProfileDetailOperation, PayPalPaymentExperienceProfileDetailEndpoint,
		PayPalPaymentExperienceProfileDetailScope, PayPalPaymentExperienceProfileDetailID,
		querySHA256, resultSHA256+"\n"+now.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalPaymentExperienceProfileDetailReadReceipt{
		ReceiptID: "ppepd_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: now.UTC(),
		Operation:         PayPalPaymentExperienceProfileDetailOperation,
		ProviderOperation: PayPalPaymentExperienceProfileDetailEndpoint,
		ExactOAuthScope:   PayPalPaymentExperienceProfileDetailScope,
		ProfileID:         PayPalPaymentExperienceProfileDetailID,
		QuerySHA256:       querySHA256, ResultSHA256: resultSHA256,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ScopeWriteCapable: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalPaymentExperienceProfileDetailReadProvider struct{}

func (syntheticPayPalPaymentExperienceProfileDetailReadProvider) ShowWebProfile(
	ctx context.Context,
	query PayPalPaymentExperienceProfileDetailProviderQuery,
) (PayPalPaymentExperienceProfileRaw, error) {
	if ctx == nil || ctx.Err() != nil {
		return PayPalPaymentExperienceProfileRaw{}, ErrPayPalPaymentExperienceProfileDetailProvider
	}
	if query.ProfileID != PayPalPaymentExperienceProfileDetailID {
		return PayPalPaymentExperienceProfileRaw{}, ErrPayPalPaymentExperienceProfileDetailNotFound
	}
	showShipping := 0
	useRequestAddress := 1
	return PayPalPaymentExperienceProfileRaw{
		ID: PayPalPaymentExperienceProfileDetailID, Name: "Private synthetic profile name",
		Temporary: false, LandingPageType: "login", UserAction: "COMMIT",
		NoShipping: &showShipping, AddressOverride: &useRequestAddress, LocaleCode: "US",
		BrandName: "Private synthetic brand", LogoImage: "https://example.test/private-logo.png",
		PendingURL:    "https://example.test/private-return",
		MutationLinks: []string{"https://example.test/paypal/web-profiles/BHG-SYNTH-PROFILE-0001"},
	}, nil
}
