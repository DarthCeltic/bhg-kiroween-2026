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
	"unicode/utf8"
)

const (
	PayPalInvoiceTemplateReadOperation   = "paypal.invoice.template.list.read"
	PayPalInvoiceTemplateReadScope       = "https://uri.paypal.com/services/invoicing/invoices/read"
	PayPalInvoiceTemplateReadEndpoint    = "GET /v2/invoicing/templates"
	PayPalInvoiceTemplateReadPageSize    = 10
	PayPalInvoiceTemplateReadMaxPage     = 5
	PayPalInvoiceTemplateReadMaxTries    = 2
	PayPalInvoiceTemplateReadTimeout     = 10 * time.Second
	payPalInvoiceTemplateMaxProviderRows = 100
)

var (
	ErrPayPalInvoiceTemplateReadPermission = errors.New("PayPal invoice-template read permission is invalid")
	ErrPayPalInvoiceTemplateReadQuery      = errors.New("PayPal invoice-template read query is invalid")
	ErrPayPalInvoiceTemplateReadProvider   = errors.New("PayPal invoice-template provider is unavailable")
	ErrPayPalInvoiceTemplateReadResult     = errors.New("PayPal invoice-template provider result is invalid")
)

var payPalInvoiceTemplateIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

type PayPalInvoiceTemplateReadQuery struct {
	Page int
}

type PayPalInvoiceTemplateReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalInvoiceTemplateProviderQuery struct {
	Fields   string
	Page     int
	PageSize int
}

// PayPalInvoiceTemplateRaw contains provider-returned fields. Names and
// identifiers are never copied to the public result; IDs only feed a
// one-way, response-specific reference.
type PayPalInvoiceTemplateRaw struct {
	TemplateID      string
	Name            string
	DefaultTemplate bool
}

type PayPalInvoiceTemplateProviderPage struct {
	Templates []PayPalInvoiceTemplateRaw
	HasMore   bool
	// The API can associate the list with merchant contact details. These
	// fields are deliberately ignored by the consumer and never serialized.
	MerchantEmails    []string
	MerchantAddresses []string
	MerchantPhones    []string
}

// PayPalInvoiceTemplateReadProvider is a read-only consumer port. It cannot
// create, replace, or delete templates.
type PayPalInvoiceTemplateReadProvider interface {
	ListInvoiceTemplates(context.Context, PayPalInvoiceTemplateProviderQuery) (PayPalInvoiceTemplateProviderPage, error)
}

type retryablePayPalInvoiceTemplateRead interface {
	ReadRetryable() bool
}

type PayPalInvoiceTemplateListRow struct {
	Label           string `json:"label"`
	Reference       string `json:"reference"`
	DefaultTemplate bool   `json:"default_template"`
}

type PayPalInvoiceTemplatePermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalInvoiceTemplateReadReceipt is response-only metadata; it is not a
// durable provider or product-vault receipt.
type PayPalInvoiceTemplateReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	MaximumResults            int       `json:"maximum_results"`
	Page                      int       `json:"page"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
	HasMore                   bool      `json:"has_more"`
}

type PayPalInvoiceTemplateList struct {
	SyntheticOnly bool                                   `json:"synthetic_only"`
	Page          int                                    `json:"page"`
	PageSize      int                                    `json:"page_size"`
	Permission    PayPalInvoiceTemplatePermissionReceipt `json:"permission"`
	Templates     []PayPalInvoiceTemplateListRow         `json:"templates"`
	Receipt       PayPalInvoiceTemplateReadReceipt       `json:"receipt"`
}

type PayPalInvoiceTemplateReadService struct {
	provider PayPalInvoiceTemplateReadProvider
	now      func() time.Time
}

func NewPayPalInvoiceTemplateReadService(provider PayPalInvoiceTemplateReadProvider) *PayPalInvoiceTemplateReadService {
	return &PayPalInvoiceTemplateReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalInvoiceTemplateReadService returns a deterministic local
// fixture provider. It does not read credentials or contact PayPal.
func NewSyntheticPayPalInvoiceTemplateReadService() *PayPalInvoiceTemplateReadService {
	return NewPayPalInvoiceTemplateReadService(syntheticPayPalInvoiceTemplateReadProvider{})
}

func (service *PayPalInvoiceTemplateReadService) List(
	ctx context.Context,
	query PayPalInvoiceTemplateReadQuery,
	permission PayPalInvoiceTemplateReadPermission,
) (PayPalInvoiceTemplateList, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalInvoiceTemplateList{}, ErrPayPalInvoiceTemplateReadProvider
	}
	if permission.Operation != PayPalInvoiceTemplateReadOperation ||
		permission.ExactOAuthScope != PayPalInvoiceTemplateReadScope || !permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalInvoiceTemplateList{}, ErrPayPalInvoiceTemplateReadPermission
	}
	normalized, err := normalizePayPalInvoiceTemplateReadQuery(query)
	if err != nil {
		return PayPalInvoiceTemplateList{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalInvoiceTemplateReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalInvoiceTemplateList{}, ErrPayPalInvoiceTemplateReadProvider
	}
	providerQuery := PayPalInvoiceTemplateProviderQuery{Fields: "none", Page: normalized.Page, PageSize: PayPalInvoiceTemplateReadPageSize}
	var page PayPalInvoiceTemplateProviderPage
	attempts := 0
	for attempts < PayPalInvoiceTemplateReadMaxTries {
		attempts++
		page, err = service.provider.ListInvoiceTemplates(readContext, providerQuery)
		if err == nil {
			break
		}
		var retryable retryablePayPalInvoiceTemplateRead
		if attempts >= PayPalInvoiceTemplateReadMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalInvoiceTemplateList{}, ErrPayPalInvoiceTemplateReadProvider
		}
	}
	if len(page.Templates) > payPalInvoiceTemplateMaxProviderRows {
		return PayPalInvoiceTemplateList{}, ErrPayPalInvoiceTemplateReadResult
	}
	rows := make([]PayPalInvoiceTemplateListRow, 0, min(len(page.Templates), PayPalInvoiceTemplateReadPageSize))
	seen := make(map[string]struct{}, len(page.Templates))
	for index, raw := range page.Templates {
		if index == PayPalInvoiceTemplateReadPageSize {
			break
		}
		row, ok := redactPayPalInvoiceTemplate(raw, index+1)
		if !ok {
			return PayPalInvoiceTemplateList{}, ErrPayPalInvoiceTemplateReadResult
		}
		if _, duplicate := seen[row.Reference]; duplicate {
			return PayPalInvoiceTemplateList{}, ErrPayPalInvoiceTemplateReadResult
		}
		seen[row.Reference] = struct{}{}
		rows = append(rows, row)
	}
	hasMore := page.HasMore || len(page.Templates) > len(rows)
	resultBytes, err := json.Marshal(struct {
		Page      int                            `json:"page"`
		Templates []PayPalInvoiceTemplateListRow `json:"templates"`
		HasMore   bool                           `json:"has_more"`
	}{Page: normalized.Page, Templates: rows, HasMore: hasMore})
	if err != nil {
		return PayPalInvoiceTemplateList{}, ErrPayPalInvoiceTemplateReadResult
	}
	querySHA256 := payPalInvoiceTemplateReadQueryDigest(normalized)
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	receipt := newPayPalInvoiceTemplateReadReceipt(querySHA256, resultSHA256, len(rows), normalized.Page, attempts, hasMore, now)
	return PayPalInvoiceTemplateList{
		SyntheticOnly: true,
		Page:          normalized.Page,
		PageSize:      PayPalInvoiceTemplateReadPageSize,
		Permission: PayPalInvoiceTemplatePermissionReceipt{
			Operation:               PayPalInvoiceTemplateReadOperation,
			ProviderOperation:       PayPalInvoiceTemplateReadEndpoint,
			ExactOAuthScope:         PayPalInvoiceTemplateReadScope,
			Access:                  "read_only",
			OwnerConfirmed:          true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Templates: rows,
		Receipt:   receipt,
	}, nil
}

func normalizePayPalInvoiceTemplateReadQuery(query PayPalInvoiceTemplateReadQuery) (PayPalInvoiceTemplateReadQuery, error) {
	if query.Page == 0 {
		query.Page = 1
	}
	if query.Page < 1 || query.Page > PayPalInvoiceTemplateReadMaxPage {
		return PayPalInvoiceTemplateReadQuery{}, ErrPayPalInvoiceTemplateReadQuery
	}
	return query, nil
}

func redactPayPalInvoiceTemplate(raw PayPalInvoiceTemplateRaw, ordinal int) (PayPalInvoiceTemplateListRow, bool) {
	if !payPalInvoiceTemplateIDPattern.MatchString(raw.TemplateID) || raw.Name == "" || len(raw.Name) > 500 || !utf8.ValidString(raw.Name) {
		return PayPalInvoiceTemplateListRow{}, false
	}
	digest := sha256.Sum256([]byte("bhg/paypal-invoice-template-reference/v1\n" + raw.TemplateID))
	return PayPalInvoiceTemplateListRow{
		Label:           fmt.Sprintf("Template %02d", ordinal),
		Reference:       "pt_" + hex.EncodeToString(digest[:])[:16],
		DefaultTemplate: raw.DefaultTemplate,
	}, true
}

func payPalInvoiceTemplateReadQueryDigest(query PayPalInvoiceTemplateReadQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-invoice-template-read-query/v1\n%s\nfields=none\n%d\n%d", PayPalInvoiceTemplateReadEndpoint, query.Page, PayPalInvoiceTemplateReadPageSize)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalInvoiceTemplateReadReceipt(querySHA256, resultSHA256 string, count, page, attempts int, hasMore bool, createdAt time.Time) PayPalInvoiceTemplateReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-invoice-template-read-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%t\n%s",
		PayPalInvoiceTemplateReadOperation, PayPalInvoiceTemplateReadEndpoint, PayPalInvoiceTemplateReadScope, querySHA256,
		count, page, attempts, hasMore, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalInvoiceTemplateReadReceipt{
		ReceiptID:                 "ptlr_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalInvoiceTemplateReadOperation,
		ProviderOperation:         PayPalInvoiceTemplateReadEndpoint,
		ExactOAuthScope:           PayPalInvoiceTemplateReadScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		ResultCount:               count,
		MaximumResults:            PayPalInvoiceTemplateReadPageSize,
		Page:                      page,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
		HasMore:                   hasMore,
	}
}

type syntheticPayPalInvoiceTemplateReadProvider struct{}

func (syntheticPayPalInvoiceTemplateReadProvider) ListInvoiceTemplates(_ context.Context, query PayPalInvoiceTemplateProviderQuery) (PayPalInvoiceTemplateProviderPage, error) {
	if query.Fields != "none" || query.Page < 1 || query.Page > PayPalInvoiceTemplateReadMaxPage || query.PageSize != PayPalInvoiceTemplateReadPageSize {
		return PayPalInvoiceTemplateProviderPage{}, ErrPayPalInvoiceTemplateReadQuery
	}
	all := make([]PayPalInvoiceTemplateRaw, 12)
	for index := range all {
		sequence := index + 1
		all[index] = PayPalInvoiceTemplateRaw{
			TemplateID:      fmt.Sprintf("SYNTHETIC-TEMPLATE-%03d", sequence),
			Name:            fmt.Sprintf("Synthetic invoice template %02d", sequence),
			DefaultTemplate: sequence == 1,
		}
	}
	start := (query.Page - 1) * query.PageSize
	if start >= len(all) {
		return PayPalInvoiceTemplateProviderPage{Templates: []PayPalInvoiceTemplateRaw{}}, nil
	}
	end := min(start+query.PageSize, len(all))
	return PayPalInvoiceTemplateProviderPage{
		Templates: all[start:end],
		HasMore:   end < len(all),
		MerchantEmails: []string{
			"merchant-one@example.test",
			"merchant-two@example.test",
		},
		MerchantAddresses: []string{"100 Synthetic Road, Example City"},
		MerchantPhones:    []string{"+1-555-0100"},
	}, nil
}
