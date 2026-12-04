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
	PayPalPartnerReferralShowOperation = "paypal.partner_referrals.show.read"
	PayPalPartnerReferralShowEndpoint  = "GET /v2/customer/partner-referrals/{partner_referral_id}"
	PayPalPartnerReferralReadScope     = "https://uri.paypal.com/services/customer/partner-referrals/readwrite"
	PayPalPartnerReferralSyntheticID   = "BHG-SYNTHETIC-PARTNER-REFERRAL-0001"
	PayPalPartnerReferralReadTimeout   = 5 * time.Second
	PayPalPartnerReferralMaxRecords    = 100
	PayPalPartnerReferralMaxLinks      = 10
)

var (
	ErrPayPalPartnerReferralPermission = errors.New("PayPal partner referral read permission is invalid")
	ErrPayPalPartnerReferralProvider   = errors.New("PayPal partner referral reader is unavailable")
	ErrPayPalPartnerReferralResult     = errors.New("PayPal partner referral result is invalid")
)

// PayPalPartnerReferralReadPermission is local review context. The exact GET
// operation is read-only, while its documented OAuth scope is named readwrite.
// Neither this permission nor the resulting receipt qualifies provider access.
type PayPalPartnerReferralReadPermission struct {
	Operation         string
	ExactOAuthScope   string
	ReadOnly          bool
	OwnerConfirmed    bool
	ScopeAcknowledged bool
}

// PayPalPartnerReferralProviderQuery contains only the fixed synthetic alias.
type PayPalPartnerReferralProviderQuery struct {
	PartnerReferralID string
}

// PayPalPartnerReferralRaw is a bounded synthetic provider-shaped fixture.
// All personal/business values and HATEOAS links are deliberately projected
// only to counts; none can enter an API response or receipt.
type PayPalPartnerReferralRaw struct {
	PartnerReferralID string
	SubmitterPayerID  string
	SubmitterClientID string
	ReferralData      PayPalPartnerReferralRawData
	Links             []PayPalPartnerReferralRawLink
}

type PayPalPartnerReferralRawData struct {
	BusinessEntityPresent bool
	IndividualOwners      []string
	BusinessNames         []string
	Emails                []string
	Addresses             []string
	Phones                []string
	Documents             []string
	FinancialInstruments  []string
	Operations            []string
	Products              []string
	Capabilities          []string
	LegalConsents         []string
}

type PayPalPartnerReferralRawLink struct {
	Href   string
	Rel    string
	Method string
}

type paypalPartnerReferralReadProvider interface {
	ShowPartnerReferral(context.Context, PayPalPartnerReferralProviderQuery) (PayPalPartnerReferralRaw, error)
}

// PayPalPartnerReferralPermissionReceipt distinguishes this exact GET from
// the broader, write-capable OAuth scope required by PayPal.
type PayPalPartnerReferralPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	OperationAccess         string `json:"operation_access"`
	ScopeAccess             string `json:"scope_access"`
	ScopeWriteCapable       bool   `json:"scope_write_capable"`
	ScopeDescription        string `json:"scope_description"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	ScopeAcknowledged       bool   `json:"scope_acknowledged"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalPartnerReferralProjection exposes only presence/count metadata. It
// makes no claim about seller eligibility, consent, or onboarding state.
type PayPalPartnerReferralProjection struct {
	ReferenceAlias             string `json:"reference_alias"`
	ReferralDataPresent        bool   `json:"referral_data_present"`
	BusinessEntityPresent      bool   `json:"business_entity_present"`
	IndividualOwnerRecordCount int    `json:"individual_owner_record_count"`
	BusinessNameRecordCount    int    `json:"business_name_record_count"`
	ContactRecordCount         int    `json:"contact_record_count"`
	AddressRecordCount         int    `json:"address_record_count"`
	PhoneRecordCount           int    `json:"phone_record_count"`
	DocumentRecordCount        int    `json:"document_record_count"`
	FinancialInstrumentCount   int    `json:"financial_instrument_record_count"`
	OperationRecordCount       int    `json:"operation_record_count"`
	ProductRecordCount         int    `json:"product_record_count"`
	CapabilityRecordCount      int    `json:"capability_record_count"`
	LegalConsentRecordCount    int    `json:"legal_consent_record_count"`
	LinkCount                  int    `json:"link_count"`
}

type PayPalPartnerReferralReadReceipt struct {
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

type PayPalPartnerReferralShowResponse struct {
	State         string                                 `json:"state"`
	SyntheticOnly bool                                   `json:"synthetic_only"`
	Disclosure    string                                 `json:"disclosure"`
	Permission    PayPalPartnerReferralPermissionReceipt `json:"permission"`
	Referral      PayPalPartnerReferralProjection        `json:"referral"`
	Receipt       PayPalPartnerReferralReadReceipt       `json:"receipt"`
}

type PayPalPartnerReferralReadService struct {
	provider paypalPartnerReferralReadProvider
	now      func() time.Time
}

func newPayPalPartnerReferralReadService(provider paypalPartnerReferralReadProvider) *PayPalPartnerReferralReadService {
	return &PayPalPartnerReferralReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalPartnerReferralReadService returns a deterministic local
// fixture. It loads no credentials and has no network or write transport.
func NewSyntheticPayPalPartnerReferralReadService() *PayPalPartnerReferralReadService {
	return newPayPalPartnerReferralReadService(syntheticPayPalPartnerReferralReadProvider{})
}

func (service *PayPalPartnerReferralReadService) Show(
	ctx context.Context,
	permission PayPalPartnerReferralReadPermission,
) (PayPalPartnerReferralShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalPartnerReferralShowResponse{}, ErrPayPalPartnerReferralProvider
	}
	if permission.Operation != PayPalPartnerReferralShowOperation || permission.ExactOAuthScope != PayPalPartnerReferralReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed || !permission.ScopeAcknowledged {
		return PayPalPartnerReferralShowResponse{}, ErrPayPalPartnerReferralPermission
	}

	readContext, cancel := context.WithTimeout(ctx, PayPalPartnerReferralReadTimeout)
	defer cancel()
	if err := readContext.Err(); err != nil {
		return PayPalPartnerReferralShowResponse{}, ErrPayPalPartnerReferralProvider
	}
	raw, err := service.provider.ShowPartnerReferral(readContext, PayPalPartnerReferralProviderQuery{
		PartnerReferralID: PayPalPartnerReferralSyntheticID,
	})
	if err != nil || readContext.Err() != nil {
		return PayPalPartnerReferralShowResponse{}, ErrPayPalPartnerReferralProvider
	}
	projection, err := projectPayPalPartnerReferral(raw)
	if err != nil {
		return PayPalPartnerReferralShowResponse{}, err
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return PayPalPartnerReferralShowResponse{}, ErrPayPalPartnerReferralProvider
	}
	resultBytes, err := json.Marshal(projection)
	if err != nil {
		return PayPalPartnerReferralShowResponse{}, ErrPayPalPartnerReferralResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	queryDigest := payPalPartnerReferralQueryDigest()
	return PayPalPartnerReferralShowResponse{
		State: "synthetic_fixture", SyntheticOnly: true,
		Disclosure: "Synthetic example only. This is a redacted record-shape preview, not a live referral, merchant eligibility result, or account permission proof. Names, contact values, owner identifiers, documents, financial-instrument values, consent details, and provider links are omitted.",
		Permission: PayPalPartnerReferralPermissionReceipt{
			Operation: PayPalPartnerReferralShowOperation, ProviderOperation: PayPalPartnerReferralShowEndpoint,
			ExactOAuthScope: PayPalPartnerReferralReadScope, OperationAccess: "read_only",
			ScopeAccess: "readwrite", ScopeWriteCapable: true,
			ScopeDescription: "PayPal requires a scope named readwrite for this GET; this local operation makes one read only and never uses write methods.",
			OwnerConfirmed:   true, ScopeAcknowledged: true, LocalExecution: "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Referral: projection,
		Receipt:  newPayPalPartnerReferralReadReceipt(queryDigest, resultDigest, createdAt),
	}, nil
}

func projectPayPalPartnerReferral(raw PayPalPartnerReferralRaw) (PayPalPartnerReferralProjection, error) {
	if raw.PartnerReferralID != PayPalPartnerReferralSyntheticID || len(raw.SubmitterPayerID) > 256 || len(raw.SubmitterClientID) > 256 ||
		len(raw.Links) > PayPalPartnerReferralMaxLinks {
		return PayPalPartnerReferralProjection{}, ErrPayPalPartnerReferralResult
	}
	data := raw.ReferralData
	if !data.BusinessEntityPresent && len(data.IndividualOwners)+len(data.BusinessNames)+len(data.Emails)+len(data.Addresses)+
		len(data.Phones)+len(data.Documents)+len(data.FinancialInstruments)+len(data.Operations)+len(data.Products)+
		len(data.Capabilities)+len(data.LegalConsents) == 0 {
		return PayPalPartnerReferralProjection{}, ErrPayPalPartnerReferralResult
	}
	groups := [][]string{data.IndividualOwners, data.BusinessNames, data.Emails, data.Addresses, data.Phones,
		data.Documents, data.FinancialInstruments, data.Operations, data.Products, data.Capabilities, data.LegalConsents}
	for _, group := range groups {
		if len(group) > PayPalPartnerReferralMaxRecords {
			return PayPalPartnerReferralProjection{}, ErrPayPalPartnerReferralResult
		}
		for _, item := range group {
			if strings.TrimSpace(item) == "" || len(item) > 4096 {
				return PayPalPartnerReferralProjection{}, ErrPayPalPartnerReferralResult
			}
		}
	}
	for _, link := range raw.Links {
		if strings.TrimSpace(link.Href) == "" || strings.TrimSpace(link.Rel) == "" || len(link.Href) > 2048 ||
			len(link.Rel) > 128 || len(link.Method) > 16 {
			return PayPalPartnerReferralProjection{}, ErrPayPalPartnerReferralResult
		}
	}
	return PayPalPartnerReferralProjection{
		ReferenceAlias: PayPalPartnerReferralSyntheticID, ReferralDataPresent: true,
		BusinessEntityPresent:      data.BusinessEntityPresent,
		IndividualOwnerRecordCount: len(data.IndividualOwners), BusinessNameRecordCount: len(data.BusinessNames),
		ContactRecordCount: len(data.Emails), AddressRecordCount: len(data.Addresses), PhoneRecordCount: len(data.Phones),
		DocumentRecordCount: len(data.Documents), FinancialInstrumentCount: len(data.FinancialInstruments),
		OperationRecordCount: len(data.Operations), ProductRecordCount: len(data.Products),
		CapabilityRecordCount: len(data.Capabilities), LegalConsentRecordCount: len(data.LegalConsents), LinkCount: len(raw.Links),
	}, nil
}

func payPalPartnerReferralQueryDigest() string {
	canonical := fmt.Sprintf("bhg/paypal-partner-referral-show/v1\n%s\n%s", PayPalPartnerReferralShowEndpoint, PayPalPartnerReferralSyntheticID)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalPartnerReferralReadReceipt(queryDigest, resultDigest string, createdAt time.Time) PayPalPartnerReferralReadReceipt {
	canonical, _ := json.Marshal(struct {
		Operation    string    `json:"operation"`
		Reference    string    `json:"reference_alias"`
		QueryDigest  string    `json:"query_sha256"`
		ResultDigest string    `json:"result_sha256"`
		CreatedAt    time.Time `json:"created_at"`
	}{PayPalPartnerReferralShowOperation, PayPalPartnerReferralSyntheticID, queryDigest, resultDigest, createdAt})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalPartnerReferralReadReceipt{
		ReceiptID: "pppr_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: createdAt,
		Operation: PayPalPartnerReferralShowOperation, ProviderOperation: PayPalPartnerReferralShowEndpoint,
		ExactOAuthScope: PayPalPartnerReferralReadScope, ReferenceAlias: PayPalPartnerReferralSyntheticID,
		QuerySHA256: queryDigest, ResultSHA256: resultDigest, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ScopeWriteCapable: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalPartnerReferralReadProvider struct{}

func (syntheticPayPalPartnerReferralReadProvider) ShowPartnerReferral(
	_ context.Context,
	query PayPalPartnerReferralProviderQuery,
) (PayPalPartnerReferralRaw, error) {
	if query.PartnerReferralID != PayPalPartnerReferralSyntheticID {
		return PayPalPartnerReferralRaw{}, ErrPayPalPartnerReferralResult
	}
	return PayPalPartnerReferralRaw{
		PartnerReferralID: PayPalPartnerReferralSyntheticID,
		SubmitterPayerID:  "SYNTHETIC-PAYER-PRIVATE-001",
		SubmitterClientID: "SYNTHETIC-CLIENT-PRIVATE-001",
		ReferralData: PayPalPartnerReferralRawData{
			BusinessEntityPresent: true,
			IndividualOwners:      []string{"SYNTHETIC-OWNER-NAME-PRIVATE-001"},
			BusinessNames:         []string{"SYNTHETIC-BUSINESS-NAME-PRIVATE-001"},
			Emails:                []string{"synthetic-owner@example.test", "synthetic-business@example.test"},
			Addresses:             []string{"SYNTHETIC-ADDRESS-PRIVATE-001"}, Phones: []string{"SYNTHETIC-PHONE-PRIVATE-001"},
			Documents:            []string{"SYNTHETIC-DOCUMENT-PRIVATE-001"},
			FinancialInstruments: []string{"SYNTHETIC-BANK-INSTRUMENT-PRIVATE-001"},
			Operations:           []string{"SYNTHETIC-PAYOUTS-OPERATION"}, Products: []string{"SYNTHETIC-PPCP-PRODUCT"},
			Capabilities: []string{"SYNTHETIC-VAULTING-CAPABILITY"}, LegalConsents: []string{"SYNTHETIC-SHARE-CONSENT"},
		},
		Links: []PayPalPartnerReferralRawLink{
			{Href: "https://api-m.sandbox.paypal.com/private/referral", Rel: "self", Method: "GET"},
			{Href: "https://www.sandbox.paypal.com/private/onboarding", Rel: "action_url", Method: "GET"},
			{Href: "https://api-m.sandbox.paypal.com/private/referral", Rel: "replace", Method: "PUT"},
		},
	}, nil
}
