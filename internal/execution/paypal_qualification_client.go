package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

var paypalQualificationInvoiceNumberPattern = regexp.MustCompile(`^BHGQ-[a-f0-9]{16}$`)

type paypalQualificationSearchBody struct {
	InvoiceNumber string   `json:"invoice_number"`
	Status        []string `json:"status,omitempty"`
}

type paypalQualificationSearchResponse struct {
	TotalItems *int `json:"total_items"`
	Items      []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Detail struct {
			InvoiceNumber string `json:"invoice_number"`
		} `json:"detail"`
	} `json:"items"`
}

type paypalQualificationSearchItem struct {
	ID            string
	Status        string
	InvoiceNumber string
}

// searchQualificationInvoices is limited to one synthetic BHGQ invoice number
// and at most one returned row. It is used only by the separate Sandbox
// qualification harness, never by normal dispatch.
func (c *paypalClient) searchQualificationInvoices(ctx context.Context, invoiceNumber string, draftOnly bool) (int, []paypalQualificationSearchItem, int, string, error) {
	if !paypalQualificationInvoiceNumberPattern.MatchString(invoiceNumber) {
		return 0, nil, 0, "", ErrInvalidPayPalDraft
	}
	body, err := json.Marshal(paypalQualificationSearchBody{
		InvoiceNumber: invoiceNumber,
		Status:        qualificationStatusFilter(draftOnly),
	})
	if err != nil {
		return 0, nil, 0, "", ErrPayPalUnavailable
	}
	query := url.Values{"page": {"1"}, "page_size": {"1"}, "total_required": {"true"}}
	responseBody, statusCode, err := c.callWithResponse(ctx, http.MethodPost, paypalSearchInvoicesPath+"?"+query.Encode(), body, "", http.StatusOK)
	responseDigest := qualificationResponseDigest(responseBody)
	if err != nil {
		return 0, nil, statusCode, responseDigest, err
	}
	var response paypalQualificationSearchResponse
	if strictjson.Validate(responseBody) != nil || json.Unmarshal(responseBody, &response) != nil || response.TotalItems == nil ||
		*response.TotalItems < 0 || *response.TotalItems < len(response.Items) || len(response.Items) > 1 {
		return 0, nil, statusCode, responseDigest, ErrPayPalUnavailable
	}
	items := make([]paypalQualificationSearchItem, 0, len(response.Items))
	for _, item := range response.Items {
		if !providerIDPattern.MatchString(item.ID) || item.Detail.InvoiceNumber != invoiceNumber ||
			(draftOnly && item.Status != "DRAFT") {
			return 0, nil, statusCode, responseDigest, ErrPayPalUnavailable
		}
		items = append(items, paypalQualificationSearchItem{
			ID: item.ID, Status: item.Status, InvoiceNumber: item.Detail.InvoiceNumber,
		})
	}
	return *response.TotalItems, items, statusCode, responseDigest, nil
}

func qualificationStatusFilter(draftOnly bool) []string {
	if !draftOnly {
		return nil
	}
	return []string{"DRAFT"}
}

// createQualificationDraft sends one exact synthetic qualification payload.
// The caller owns the explicit per-run confirmation and durable run state.
func (c *paypalClient) createQualificationDraft(ctx context.Context, operationID, invoiceNumber string, payload []byte, payloadSHA256 string) (paypalInvoice, int, string, error) {
	if !operationIDPattern.MatchString(operationID) || !paypalQualificationInvoiceNumberPattern.MatchString(invoiceNumber) ||
		!isSHA256Hex(payloadSHA256) {
		return paypalInvoice{}, 0, "", ErrInvalidPayPalDraft
	}
	digest := sha256.Sum256(payload)
	if hex.EncodeToString(digest[:]) != payloadSHA256 {
		return paypalInvoice{}, 0, "", ErrInvalidPayPalDraft
	}
	var requestPayload struct {
		Detail struct {
			InvoiceNumber string `json:"invoice_number"`
		} `json:"detail"`
	}
	if strictjson.Validate(payload) != nil || json.Unmarshal(payload, &requestPayload) != nil || requestPayload.Detail.InvoiceNumber != invoiceNumber {
		return paypalInvoice{}, 0, "", ErrInvalidPayPalDraft
	}
	responseBody, statusCode, err := c.callWithResponse(ctx, http.MethodPost, paypalInvoicesPath, payload, operationID, http.StatusCreated)
	responseDigest := qualificationResponseDigest(responseBody)
	if err != nil {
		return paypalInvoice{}, statusCode, responseDigest, err
	}
	if strictjson.Validate(responseBody) != nil {
		return paypalInvoice{}, statusCode, responseDigest, &paypalRequestError{
			operation: "Sandbox qualification draft creation", statusCode: statusCode, outcomeUnknown: true,
		}
	}
	var responseFields map[string]json.RawMessage
	if err := json.Unmarshal(responseBody, &responseFields); err != nil || responseFields == nil || hasPayPalCreateKeyAlias(responseFields) {
		return paypalInvoice{}, statusCode, responseDigest, &paypalRequestError{
			operation: "Sandbox qualification draft creation", statusCode: statusCode, outcomeUnknown: true,
		}
	}
	var invoice paypalInvoice
	if err := json.Unmarshal(responseBody, &invoice); err != nil {
		return paypalInvoice{}, statusCode, responseDigest, &paypalRequestError{
			operation: "Sandbox qualification draft creation", statusCode: statusCode, outcomeUnknown: true,
		}
	}
	if hasPayPalCreateTopLevelLink(responseFields) {
		providerID, ok := payPalInvoiceIDFromTopLevelCreateLink(responseFields)
		if !ok {
			return paypalInvoice{}, statusCode, responseDigest, &paypalRequestError{
				operation: "Sandbox qualification draft creation", statusCode: statusCode, outcomeUnknown: true,
			}
		}
		return linkOnlyPayPalInvoice(providerID, responseBody), statusCode, responseDigest, nil
	}
	if responseID, exists := responseFields["id"]; exists {
		var providerID string
		if json.Unmarshal(responseID, &providerID) != nil || !providerIDPattern.MatchString(providerID) ||
			invoice.Status != "DRAFT" || invoice.Detail.InvoiceNumber != invoiceNumber {
			return paypalInvoice{}, statusCode, responseDigest, &paypalRequestError{
				operation: "Sandbox qualification draft creation", statusCode: statusCode, outcomeUnknown: true,
			}
		}
		if linksBody, hasLinks := responseFields["links"]; hasLinks {
			linkedID, ok := payPalInvoiceIDFromLinksBody(linksBody)
			if !ok || linkedID != providerID {
				return paypalInvoice{}, statusCode, responseDigest, &paypalRequestError{
					operation: "Sandbox qualification draft creation", statusCode: statusCode, outcomeUnknown: true,
				}
			}
		}
		return invoice, statusCode, responseDigest, nil
	}
	if (invoice.Status != "" && invoice.Status != "DRAFT") ||
		(invoice.Detail.InvoiceNumber != "" && invoice.Detail.InvoiceNumber != invoiceNumber) {
		return paypalInvoice{}, statusCode, responseDigest, &paypalRequestError{
			operation: "Sandbox qualification draft creation", statusCode: statusCode, outcomeUnknown: true,
		}
	}
	providerID, ok := payPalInvoiceIDFromQualificationCreateLinks(responseFields)
	if !ok {
		return paypalInvoice{}, statusCode, responseDigest, &paypalRequestError{
			operation: "Sandbox qualification draft creation", statusCode: statusCode, outcomeUnknown: true,
		}
	}
	return linkOnlyPayPalInvoice(providerID, responseBody), statusCode, responseDigest, nil
}

func payPalInvoiceIDFromQualificationCreateLinks(fields map[string]json.RawMessage) (string, bool) {
	linksBody, exists := fields["links"]
	if !exists {
		return "", false
	}
	for field := range fields {
		if field != "links" && field != "status" && field != "detail" {
			return "", false
		}
	}
	var rawLinks []json.RawMessage
	if json.Unmarshal(linksBody, &rawLinks) != nil || len(rawLinks) != 1 {
		return "", false
	}
	var linkFields map[string]json.RawMessage
	if json.Unmarshal(rawLinks[0], &linkFields) != nil || linkFields == nil || len(linkFields) != 3 ||
		linkFields["href"] == nil || linkFields["rel"] == nil || linkFields["method"] == nil || hasPayPalCreateKeyAlias(linkFields) {
		return "", false
	}
	var link paypalCreateLink
	if json.Unmarshal(rawLinks[0], &link) != nil {
		return "", false
	}
	return payPalInvoiceIDFromCreateLink(link)
}

type paypalQualificationReadbackMatches struct {
	ProviderID    bool `json:"provider_id"`
	DraftStatus   bool `json:"draft_status"`
	Merchant      bool `json:"merchant"`
	Recipient     bool `json:"recipient"`
	InvoiceNumber bool `json:"invoice_number"`
	InvoiceDate   bool `json:"invoice_date"`
	Currency      bool `json:"currency"`
	Memo          bool `json:"memo"`
	PaymentTerms  bool `json:"payment_terms"`
	LineItems     bool `json:"line_items"`
	Total         bool `json:"total"`
}

func (matches paypalQualificationReadbackMatches) allMatch() bool {
	return matches.ProviderID && matches.DraftStatus && matches.Merchant && matches.Recipient &&
		matches.InvoiceNumber && matches.InvoiceDate && matches.Currency && matches.Memo &&
		matches.PaymentTerms && matches.LineItems && matches.Total
}

// readQualificationInvoice retrieves only the ID returned by a prior
// qualification create and returns field-level comparison results, never the
// provider invoice body.
func (c *paypalClient) readQualificationInvoice(ctx context.Context, invoiceID string, payload []byte) (paypalQualificationReadbackMatches, int, string, error) {
	if !providerIDPattern.MatchString(invoiceID) || len(payload) == 0 || strictjson.Validate(payload) != nil {
		return paypalQualificationReadbackMatches{}, 0, "", ErrInvalidPayPalDraft
	}
	var requestPayload struct {
		Detail struct {
			InvoiceNumber string `json:"invoice_number"`
		} `json:"detail"`
	}
	if json.Unmarshal(payload, &requestPayload) != nil || !paypalQualificationInvoiceNumberPattern.MatchString(requestPayload.Detail.InvoiceNumber) {
		return paypalQualificationReadbackMatches{}, 0, "", ErrInvalidPayPalDraft
	}
	responseBody, statusCode, err := c.callWithResponse(ctx, http.MethodGet, paypalInvoicesPath+"/"+url.PathEscape(invoiceID), nil, "", http.StatusOK)
	responseDigest := qualificationResponseDigest(responseBody)
	if err != nil {
		return paypalQualificationReadbackMatches{}, statusCode, responseDigest, err
	}
	var invoice paypalInvoice
	if strictjson.Validate(responseBody) != nil || json.Unmarshal(responseBody, &invoice) != nil || invoice.ID != invoiceID {
		return paypalQualificationReadbackMatches{}, statusCode, responseDigest, ErrPayPalUnavailable
	}
	matches, err := compareQualificationReadback(payload, invoiceID, invoice)
	if err != nil {
		return paypalQualificationReadbackMatches{}, statusCode, responseDigest, err
	}
	if !matches.allMatch() {
		return matches, statusCode, responseDigest, ErrPayPalReadbackMismatch
	}
	return matches, statusCode, responseDigest, nil
}

// replayQualificationDraft repeats the exact synthetic request once only
// after its caller has observed a successful first create and supplies that
// response's provider ID. It is not a retry path for ambiguous creates.
func (c *paypalClient) replayQualificationDraft(ctx context.Context, operationID, invoiceNumber string, payload []byte, payloadSHA256, firstProviderID string) (bool, int, string, error) {
	if !providerIDPattern.MatchString(firstProviderID) {
		return false, 0, "", ErrInvalidPayPalDraft
	}
	invoice, statusCode, responseDigest, err := c.createQualificationDraft(ctx, operationID, invoiceNumber, payload, payloadSHA256)
	if err != nil {
		return false, statusCode, responseDigest, err
	}
	if invoice.ID != firstProviderID {
		return false, statusCode, responseDigest, ErrPayPalReadbackMismatch
	}
	return true, statusCode, responseDigest, nil
}

func compareQualificationReadback(payload []byte, providerID string, invoice paypalInvoice) (paypalQualificationReadbackMatches, error) {
	var expected paypalDraftPayload
	if json.Unmarshal(payload, &expected) != nil || len(expected.PrimaryRecipients) != 1 || len(expected.Items) == 0 {
		return paypalQualificationReadbackMatches{}, ErrInvalidPayPalDraft
	}
	matches := paypalQualificationReadbackMatches{
		ProviderID:    invoice.ID == providerID,
		DraftStatus:   invoice.Status == "DRAFT",
		InvoiceNumber: invoice.Detail.InvoiceNumber == expected.Detail.InvoiceNumber,
		InvoiceDate:   invoice.Detail.InvoiceDate == expected.Detail.InvoiceDate,
		Currency:      invoice.Detail.CurrencyCode == expected.Detail.CurrencyCode,
		Memo:          invoice.Detail.Memo == expected.Detail.Memo,
		PaymentTerms:  invoice.Detail.PaymentTerm.TermType == expected.Detail.PaymentTerm.TermType,
	}
	matches.Merchant = invoice.Invoicer.EmailAddress == expected.Invoicer.EmailAddress &&
		invoice.Invoicer.BusinessName == expected.Invoicer.BusinessName &&
		invoice.Invoicer.Name.GivenName == expected.Invoicer.Name.GivenName &&
		invoice.Invoicer.Name.Surname == expected.Invoicer.Name.Surname
	if len(invoice.PrimaryRecipients) == 1 {
		actualRecipient := invoice.PrimaryRecipients[0].BillingInfo
		expectedRecipient := expected.PrimaryRecipients[0].BillingInfo
		matches.Recipient = actualRecipient.EmailAddress == expectedRecipient.EmailAddress &&
			actualRecipient.Name.GivenName == expectedRecipient.Name.GivenName &&
			actualRecipient.Name.Surname == expectedRecipient.Name.Surname
	}
	exponent, supportedCurrency := paypalCurrencyExponent(expected.Detail.CurrencyCode)
	if !supportedCurrency {
		return matches, nil
	}
	matches.LineItems, matches.Total = qualificationLineItemsMatch(expected, invoice, exponent)
	return matches, nil
}

func qualificationLineItemsMatch(expected paypalDraftPayload, invoice paypalInvoice, exponent uint) (bool, bool) {
	lineItemsMatch := len(invoice.Items) == len(expected.Items) && len(expected.Items) > 0
	var expectedTotal int64
	for index, expectedItem := range expected.Items {
		unitAmount, err := parseFixedMinorUnits(expectedItem.UnitAmount.Value, exponent)
		quantity, quantityErr := strconv.ParseInt(expectedItem.Quantity, 10, 64)
		if err != nil || quantityErr != nil || quantity <= 0 || unitAmount > math.MaxInt64/quantity {
			return false, false
		}
		lineTotal := unitAmount * quantity
		if lineTotal > math.MaxInt64-expectedTotal {
			return false, false
		}
		expectedTotal += lineTotal
		if index >= len(invoice.Items) {
			continue
		}
		actualItem := invoice.Items[index]
		actualUnitAmount, actualErr := parseFixedMinorUnits(actualItem.UnitAmount.Value, exponent)
		if actualErr != nil || actualUnitAmount != unitAmount || actualItem.Name != expectedItem.Name ||
			actualItem.Description != expectedItem.Description || actualItem.Quantity != expectedItem.Quantity ||
			expectedItem.UnitAmount.CurrencyCode != expected.Detail.CurrencyCode ||
			actualItem.UnitAmount.CurrencyCode != expectedItem.UnitAmount.CurrencyCode ||
			actualItem.UnitOfMeasure != expectedItem.UnitOfMeasure {
			lineItemsMatch = false
		}
	}
	actualTotal, totalErr := parseFixedMinorUnits(invoice.Amount.Value, exponent)
	totalMatch := totalErr == nil && invoice.Amount.CurrencyCode == expected.Detail.CurrencyCode && actualTotal == expectedTotal
	return lineItemsMatch, totalMatch
}

func qualificationResponseDigest(responseBody []byte) string {
	if len(responseBody) == 0 {
		return ""
	}
	material := responseBody
	if strictjson.Validate(responseBody) == nil {
		decoder := json.NewDecoder(bytes.NewReader(responseBody))
		decoder.UseNumber()
		var value any
		if decoder.Decode(&value) == nil {
			if canonical, err := json.Marshal(value); err == nil {
				material = canonical
			}
		}
	}
	digest := sha256.Sum256(material)
	return hex.EncodeToString(digest[:])
}
