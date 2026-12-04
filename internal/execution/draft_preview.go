package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// DraftLineItemPreview is an owner-entered line item that has not been saved
// or sent to PayPal.
type DraftLineItemPreview struct {
	Name        string
	Description string
	Quantity    int64
	UnitAmount  string
}

// PayPalDraftPreviewInput contains the exact fields needed to construct a
// sandbox invoice draft payload. It does not create a ledger operation.
type PayPalDraftPreviewInput struct {
	OperationID          string
	InvoiceDate          string
	CurrencyCode         string
	InvoicerGivenName    string
	InvoicerSurname      string
	InvoicerBusinessName string
	InvoicerEmail        string
	RecipientGivenName   string
	RecipientSurname     string
	RecipientEmail       string
	Memo                 string
	Items                []DraftLineItemPreview
}

// PayPalDraftPreview is an exact, transient rendering of the request body the
// P0 sandbox adapter is designed to create. The candidate identifiers are not
// reserved in the durable ledger.
type PayPalDraftPreview struct {
	CandidateOperationID string          `json:"candidate_operation_id"`
	CandidateInvoiceNo   string          `json:"candidate_invoice_number"`
	Environment          string          `json:"environment"`
	AccountReference     string          `json:"account_reference,omitempty"`
	CurrencyCode         string          `json:"currency_code"`
	CurrencyExponent     uint            `json:"currency_exponent"`
	TotalMinor           string          `json:"total_minor"`
	TotalAmount          string          `json:"total_amount"`
	PayloadSHA256        string          `json:"payload_sha256"`
	Payload              json.RawMessage `json:"payload"`
	GeneratedAt          time.Time       `json:"generated_at"`
	Reserved             bool            `json:"reserved"`
	ProviderContacted    bool            `json:"provider_contacted"`
}

// BuildPayPalDraftPreview builds the same canonical payload used by the
// sandbox adapter. It has no ledger or provider dependency and never sends a
// request. Money is parsed from decimal text into integer minor units.
func BuildPayPalDraftPreview(input PayPalDraftPreviewInput) (PayPalDraftPreview, error) {
	operationID := strings.TrimSpace(input.OperationID)
	if operationID == "" {
		var err error
		operationID, err = newExecutionID("op")
		if err != nil {
			return PayPalDraftPreview{}, ErrLedgerUnavailable
		}
	} else if !operationIDPattern.MatchString(operationID) {
		return PayPalDraftPreview{}, ErrInvalidPayPalDraft
	}
	exponent, ok := paypalCurrencyExponent(input.CurrencyCode)
	if !ok {
		return PayPalDraftPreview{}, ErrInvalidPayPalDraft
	}
	items := make([]paypalDraftItem, 0, len(input.Items))
	for _, item := range input.Items {
		amountMinor, err := parsePayPalAmount(item.UnitAmount, exponent)
		if err != nil {
			return PayPalDraftPreview{}, ErrInvalidPayPalDraft
		}
		items = append(items, paypalDraftItem{
			Name:            item.Name,
			Description:     item.Description,
			Quantity:        item.Quantity,
			UnitAmountMinor: amountMinor,
		})
	}
	draft := paypalDraftInput{
		OperationID:          operationID,
		InvoiceDate:          input.InvoiceDate,
		CurrencyCode:         input.CurrencyCode,
		InvoicerGivenName:    input.InvoicerGivenName,
		InvoicerSurname:      input.InvoicerSurname,
		InvoicerBusinessName: input.InvoicerBusinessName,
		InvoicerEmail:        input.InvoicerEmail,
		RecipientGivenName:   input.RecipientGivenName,
		RecipientSurname:     input.RecipientSurname,
		RecipientEmail:       input.RecipientEmail,
		Memo:                 input.Memo,
		Items:                items,
	}
	payload, invoiceNumber, err := marshalPayPalDraft(draft)
	if err != nil {
		return PayPalDraftPreview{}, err
	}
	totalMinor, err := draftTotalMinor(items)
	if err != nil {
		return PayPalDraftPreview{}, err
	}
	totalAmount, err := formatMinorUnits(totalMinor, exponent)
	if err != nil {
		return PayPalDraftPreview{}, ErrInvalidPayPalDraft
	}
	payloadDigest := sha256.Sum256(payload)
	return PayPalDraftPreview{
		CandidateOperationID: operationID,
		CandidateInvoiceNo:   invoiceNumber,
		Environment:          "sandbox",
		CurrencyCode:         input.CurrencyCode,
		CurrencyExponent:     exponent,
		TotalMinor:           strconv.FormatInt(totalMinor, 10),
		TotalAmount:          totalAmount,
		PayloadSHA256:        hex.EncodeToString(payloadDigest[:]),
		Payload:              append(json.RawMessage(nil), payload...),
		GeneratedAt:          time.Now().UTC(),
		Reserved:             false,
		ProviderContacted:    false,
	}, nil
}

func parsePayPalAmount(value string, exponent uint) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || exponent > 3 {
		return 0, ErrInvalidPayPalDraft
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, ErrInvalidPayPalDraft
	}
	if !decimalDigits(parts[0]) {
		return 0, ErrInvalidPayPalDraft
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, ErrInvalidPayPalDraft
	}
	scale := int64(1)
	for range exponent {
		scale *= 10
	}
	if whole > math.MaxInt64/scale {
		return 0, ErrInvalidPayPalDraft
	}
	minor := whole * scale
	if len(parts) == 2 {
		fraction := parts[1]
		if fraction == "" || uint(len(fraction)) > exponent || !decimalDigits(fraction) {
			return 0, ErrInvalidPayPalDraft
		}
		fraction += strings.Repeat("0", int(exponent)-len(fraction))
		fractionMinor, err := strconv.ParseInt(fraction, 10, 64)
		if err != nil || fractionMinor > math.MaxInt64-minor {
			return 0, ErrInvalidPayPalDraft
		}
		minor += fractionMinor
	}
	if minor <= 0 {
		return 0, ErrInvalidPayPalDraft
	}
	return minor, nil
}

func decimalDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
