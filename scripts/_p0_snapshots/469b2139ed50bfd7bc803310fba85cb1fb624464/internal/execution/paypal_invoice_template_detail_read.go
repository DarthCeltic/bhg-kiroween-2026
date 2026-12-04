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
	PayPalInvoiceTemplateDetailReadOperation  = "paypal.invoice.template.detail.read"
	PayPalInvoiceTemplateDetailReadEndpoint   = "GET /v2/invoicing/templates/{template_id}"
	PayPalInvoiceTemplateDetailReadScope      = "https://uri.paypal.com/services/invoicing/invoices/read"
	PayPalInvoiceTemplateDetailReadTemplateID = "TEMP-BHG2026SYNTH00001"
	PayPalInvoiceTemplateDetailReadTimeout    = 5 * time.Second
)

var (
	ErrPayPalInvoiceTemplateDetailPermission = errors.New("PayPal invoice-template detail permission is invalid")
	ErrPayPalInvoiceTemplateDetailProvider   = errors.New("PayPal invoice-template detail reader is unavailable")
	ErrPayPalInvoiceTemplateDetailResult     = errors.New("PayPal invoice-template detail is invalid")
	payPalInvoiceTemplateDetailIDPattern     = regexp.MustCompile(`^(?:@default|TEMP-[A-Z0-9]{17})$`)
	payPalInvoiceTemplateCurrencyPattern     = regexp.MustCompile(`^[A-Z]{3}$`)
)

type PayPalInvoiceTemplateDetailReadPermission struct {
	Operation       string
	TemplateID      string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalInvoiceTemplateDetailProviderQuery struct {
	TemplateID string
}

// PayPalInvoiceTemplateDetailRaw models the provider response fields that can
// arrive from a template read. Sensitive fields are consumed only as untrusted
// input and are never included in the safe result.
type PayPalInvoiceTemplateDetailRaw struct {
	TemplateID                 string
	Name                       string
	Description                string
	DefaultTemplate            bool
	CurrencyCode               string
	PaymentTerm                string
	AllowTip                   bool
	TaxInclusive               bool
	TaxCalculatedAfterDiscount bool
	AllowPartialPayment        bool
	ShowAdditionalItemFields   bool
	InvoicerName               string
	InvoicerEmail              string
	InvoicerAddress            string
	InvoicerPhone              string
	InvoicerTaxID              string
	LogoURL                    string
	RecipientName              string
	RecipientEmail             string
	RecipientAddress           string
	RecipientPhone             string
	Memo                       string
	Note                       string
	TermsAndConditions         string
	ServiceAgreement           string
	PaymentCredential          string
	AttachmentURLs             []string
	MutationLinks              []PayPalInvoiceTemplateDetailRawLink
}

type PayPalInvoiceTemplateDetailRawLink struct {
	Href   string
	Rel    string
	Method string
}

type PayPalInvoiceTemplateDetailReadProvider interface {
	GetInvoiceTemplate(context.Context, PayPalInvoiceTemplateDetailProviderQuery) (PayPalInvoiceTemplateDetailRaw, error)
}

type PayPalInvoiceTemplateDetailProjection struct {
	DefaultTemplate            bool   `json:"default_template"`
	CurrencyCode               string `json:"currency_code"`
	PaymentTerm                string `json:"payment_term"`
	AllowTip                   bool   `json:"allow_tip"`
	TaxInclusive               bool   `json:"tax_inclusive"`
	TaxCalculatedAfterDiscount bool   `json:"tax_calculated_after_discount"`
	AllowPartialPayment        bool   `json:"allow_partial_payment"`
	ShowAdditionalItemFields   bool   `json:"show_additional_item_fields"`
}

type PayPalInvoiceTemplateDetailPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalInvoiceTemplateDetailReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	TemplateID                string    `json:"template_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalInvoiceTemplateDetailReadResult struct {
	State         string                                       `json:"state"`
	SyntheticOnly bool                                         `json:"synthetic_only"`
	TemplateID    string                                       `json:"template_id"`
	Permission    PayPalInvoiceTemplateDetailPermissionReceipt `json:"permission"`
	Template      PayPalInvoiceTemplateDetailProjection        `json:"template"`
	Receipt       PayPalInvoiceTemplateDetailReadReceipt       `json:"receipt"`
}

type PayPalInvoiceTemplateDetailReadService struct {
	provider PayPalInvoiceTemplateDetailReadProvider
	now      func() time.Time
}

func NewPayPalInvoiceTemplateDetailReadService(provider PayPalInvoiceTemplateDetailReadProvider) *PayPalInvoiceTemplateDetailReadService {
	return &PayPalInvoiceTemplateDetailReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalInvoiceTemplateDetailReadService() *PayPalInvoiceTemplateDetailReadService {
	return NewPayPalInvoiceTemplateDetailReadService(syntheticPayPalInvoiceTemplateDetailReadProvider{})
}

func (service *PayPalInvoiceTemplateDetailReadService) Read(
	ctx context.Context,
	permission PayPalInvoiceTemplateDetailReadPermission,
) (PayPalInvoiceTemplateDetailReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalInvoiceTemplateDetailReadResult{}, ErrPayPalInvoiceTemplateDetailProvider
	}
	if permission.Operation != PayPalInvoiceTemplateDetailReadOperation || permission.TemplateID != PayPalInvoiceTemplateDetailReadTemplateID ||
		!payPalInvoiceTemplateDetailIDPattern.MatchString(permission.TemplateID) || permission.ExactOAuthScope != PayPalInvoiceTemplateDetailReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalInvoiceTemplateDetailReadResult{}, ErrPayPalInvoiceTemplateDetailPermission
	}
	if ctx == nil {
		return PayPalInvoiceTemplateDetailReadResult{}, ErrPayPalInvoiceTemplateDetailProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalInvoiceTemplateDetailReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalInvoiceTemplateDetailReadResult{}, ErrPayPalInvoiceTemplateDetailProvider
	}
	raw, err := service.provider.GetInvoiceTemplate(readContext, PayPalInvoiceTemplateDetailProviderQuery{TemplateID: PayPalInvoiceTemplateDetailReadTemplateID})
	if err != nil || readContext.Err() != nil {
		return PayPalInvoiceTemplateDetailReadResult{}, ErrPayPalInvoiceTemplateDetailProvider
	}
	if raw.TemplateID != PayPalInvoiceTemplateDetailReadTemplateID || !payPalInvoiceTemplateCurrencyPattern.MatchString(raw.CurrencyCode) || !validPayPalInvoiceTemplatePaymentTerm(raw.PaymentTerm) {
		return PayPalInvoiceTemplateDetailReadResult{}, ErrPayPalInvoiceTemplateDetailResult
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalInvoiceTemplateDetailReadResult{}, ErrPayPalInvoiceTemplateDetailProvider
	}
	projection := PayPalInvoiceTemplateDetailProjection{
		DefaultTemplate: raw.DefaultTemplate, CurrencyCode: raw.CurrencyCode, PaymentTerm: raw.PaymentTerm,
		AllowTip: raw.AllowTip, TaxInclusive: raw.TaxInclusive, TaxCalculatedAfterDiscount: raw.TaxCalculatedAfterDiscount,
		AllowPartialPayment: raw.AllowPartialPayment, ShowAdditionalItemFields: raw.ShowAdditionalItemFields,
	}
	resultBytes, err := json.Marshal(struct {
		TemplateID string                                `json:"template_id"`
		Template   PayPalInvoiceTemplateDetailProjection `json:"template"`
	}{PayPalInvoiceTemplateDetailReadTemplateID, projection})
	if err != nil {
		return PayPalInvoiceTemplateDetailReadResult{}, ErrPayPalInvoiceTemplateDetailResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	querySHA256 := payPalInvoiceTemplateDetailQueryDigest(PayPalInvoiceTemplateDetailReadTemplateID)
	receipt := newPayPalInvoiceTemplateDetailReadReceipt(querySHA256, resultSHA256, now)
	return PayPalInvoiceTemplateDetailReadResult{
		State: "known", SyntheticOnly: true, TemplateID: PayPalInvoiceTemplateDetailReadTemplateID,
		Permission: PayPalInvoiceTemplateDetailPermissionReceipt{
			Operation: PayPalInvoiceTemplateDetailReadOperation, ProviderOperation: PayPalInvoiceTemplateDetailReadEndpoint,
			ExactOAuthScope: PayPalInvoiceTemplateDetailReadScope, Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Template: projection, Receipt: receipt,
	}, nil
}

func validPayPalInvoiceTemplatePaymentTerm(value string) bool {
	switch value {
	case "DUE_ON_RECEIPT", "DUE_ON_DATE_SPECIFIED", "NET_10", "NET_15", "NET_30", "NET_45", "NET_60", "NET_90", "NO_DUE_DATE":
		return true
	default:
		return false
	}
}

func payPalInvoiceTemplateDetailQueryDigest(templateID string) string {
	idDigest := sha256.Sum256([]byte(templateID))
	canonical := fmt.Sprintf("bhg/paypal-invoice-template-detail-query/v1\n%s\n%s", PayPalInvoiceTemplateDetailReadEndpoint, hex.EncodeToString(idDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalInvoiceTemplateDetailReadReceipt(querySHA256, resultSHA256 string, now time.Time) PayPalInvoiceTemplateDetailReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-invoice-template-detail-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalInvoiceTemplateDetailReadOperation, PayPalInvoiceTemplateDetailReadEndpoint, PayPalInvoiceTemplateDetailReadScope,
		PayPalInvoiceTemplateDetailReadTemplateID, querySHA256, resultSHA256+"\n"+now.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalInvoiceTemplateDetailReadReceipt{
		ReceiptID: "ptdr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: now.UTC(),
		Operation: PayPalInvoiceTemplateDetailReadOperation, ProviderOperation: PayPalInvoiceTemplateDetailReadEndpoint,
		ExactOAuthScope: PayPalInvoiceTemplateDetailReadScope, TemplateID: PayPalInvoiceTemplateDetailReadTemplateID,
		QuerySHA256: querySHA256, ResultSHA256: resultSHA256, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalInvoiceTemplateDetailReadProvider struct{}

func (syntheticPayPalInvoiceTemplateDetailReadProvider) GetInvoiceTemplate(_ context.Context, query PayPalInvoiceTemplateDetailProviderQuery) (PayPalInvoiceTemplateDetailRaw, error) {
	if query.TemplateID != PayPalInvoiceTemplateDetailReadTemplateID {
		return PayPalInvoiceTemplateDetailRaw{}, ErrPayPalInvoiceTemplateDetailProvider
	}
	return PayPalInvoiceTemplateDetailRaw{
		TemplateID: PayPalInvoiceTemplateDetailReadTemplateID, Name: "Private synthetic template name", Description: "private template description",
		DefaultTemplate: false, CurrencyCode: "USD", PaymentTerm: "NET_30", AllowTip: false,
		TaxInclusive: false, TaxCalculatedAfterDiscount: true, AllowPartialPayment: false, ShowAdditionalItemFields: true,
		InvoicerName: "Synthetic Business Contact", InvoicerEmail: "private-merchant@example.test", InvoicerAddress: "100 Synthetic Road",
		InvoicerPhone: "+1-555-0100", InvoicerTaxID: "SYNTHETIC-TAX-ID", LogoURL: "https://private.invalid/logo.png",
		RecipientName: "Synthetic Recipient", RecipientEmail: "private-recipient@example.test", RecipientAddress: "2 Synthetic Lane",
		RecipientPhone: "+1-555-0101", Memo: "private memo", Note: "private note", TermsAndConditions: "private terms",
		ServiceAgreement: "private agreement", PaymentCredential: "private payment credential", AttachmentURLs: []string{"https://private.invalid/attachment"},
		MutationLinks: []PayPalInvoiceTemplateDetailRawLink{{Href: "/template", Rel: "replace", Method: "PUT"}, {Href: "/template", Rel: "delete", Method: "DELETE"}},
	}, nil
}
