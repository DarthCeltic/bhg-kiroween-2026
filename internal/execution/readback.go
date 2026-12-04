package execution

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

type paypalDraftPayload struct {
	Detail struct {
		InvoiceNumber string `json:"invoice_number"`
		InvoiceDate   string `json:"invoice_date"`
		CurrencyCode  string `json:"currency_code"`
		Memo          string `json:"memo"`
		PaymentTerm   struct {
			TermType string `json:"term_type"`
		} `json:"payment_term"`
	} `json:"detail"`
	Invoicer struct {
		EmailAddress string `json:"email_address"`
		BusinessName string `json:"business_name"`
		Name         struct {
			GivenName string `json:"given_name"`
			Surname   string `json:"surname"`
		} `json:"name"`
	} `json:"invoicer"`
	PrimaryRecipients []struct {
		BillingInfo struct {
			EmailAddress string `json:"email_address"`
			Name         struct {
				GivenName string `json:"given_name"`
				Surname   string `json:"surname"`
			} `json:"name"`
		} `json:"billing_info"`
	} `json:"primary_recipients"`
	Items []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Quantity    string `json:"quantity"`
		UnitAmount  struct {
			CurrencyCode string `json:"currency_code"`
			Value        string `json:"value"`
		} `json:"unit_amount"`
		UnitOfMeasure string `json:"unit_of_measure"`
	} `json:"items"`
}

func comparePayPalReadback(payload []byte, expectedProviderID string, invoice paypalInvoice) error {
	var expected paypalDraftPayload
	if json.Unmarshal(payload, &expected) != nil || len(expected.PrimaryRecipients) != 1 || len(expected.Items) == 0 {
		return ErrPayPalReadbackMismatch
	}
	if invoice.ID != expectedProviderID || invoice.Status != "DRAFT" ||
		invoice.Detail.InvoiceNumber != expected.Detail.InvoiceNumber ||
		invoice.Detail.InvoiceDate != expected.Detail.InvoiceDate ||
		invoice.Detail.CurrencyCode != expected.Detail.CurrencyCode ||
		invoice.Detail.Memo != expected.Detail.Memo ||
		invoice.Detail.PaymentTerm.TermType != expected.Detail.PaymentTerm.TermType ||
		invoice.Invoicer.EmailAddress != expected.Invoicer.EmailAddress ||
		invoice.Invoicer.BusinessName != expected.Invoicer.BusinessName ||
		invoice.Invoicer.Name.GivenName != expected.Invoicer.Name.GivenName ||
		invoice.Invoicer.Name.Surname != expected.Invoicer.Name.Surname ||
		len(invoice.PrimaryRecipients) != 1 || len(invoice.Items) != len(expected.Items) {
		return ErrPayPalReadbackMismatch
	}
	recipient := expected.PrimaryRecipients[0].BillingInfo
	actualRecipient := invoice.PrimaryRecipients[0].BillingInfo
	if actualRecipient.EmailAddress != recipient.EmailAddress ||
		actualRecipient.Name.GivenName != recipient.Name.GivenName || actualRecipient.Name.Surname != recipient.Name.Surname {
		return ErrPayPalReadbackMismatch
	}
	exponent, ok := paypalCurrencyExponent(expected.Detail.CurrencyCode)
	if !ok {
		return ErrPayPalReadbackMismatch
	}
	var totalMinor int64
	for index, wanted := range expected.Items {
		actual := invoice.Items[index]
		if actual.Name != wanted.Name || actual.Description != wanted.Description || actual.Quantity != wanted.Quantity ||
			actual.UnitAmount.CurrencyCode != wanted.UnitAmount.CurrencyCode ||
			actual.UnitOfMeasure != wanted.UnitOfMeasure || actual.UnitAmount.CurrencyCode != expected.Detail.CurrencyCode {
			return ErrPayPalReadbackMismatch
		}
		unitMinor, err := parseFixedMinorUnits(wanted.UnitAmount.Value, exponent)
		if err != nil {
			return ErrPayPalReadbackMismatch
		}
		actualUnitMinor, err := parseFixedMinorUnits(actual.UnitAmount.Value, exponent)
		if err != nil || actualUnitMinor != unitMinor {
			return ErrPayPalReadbackMismatch
		}
		quantity, err := strconv.ParseInt(wanted.Quantity, 10, 64)
		if err != nil || quantity <= 0 || unitMinor > math.MaxInt64/quantity {
			return ErrPayPalReadbackMismatch
		}
		lineTotal := unitMinor * quantity
		if lineTotal > math.MaxInt64-totalMinor {
			return ErrPayPalReadbackMismatch
		}
		totalMinor += lineTotal
	}
	actualTotal, err := parseFixedMinorUnits(invoice.Amount.Value, exponent)
	if err != nil || invoice.Amount.CurrencyCode != expected.Detail.CurrencyCode || actualTotal != totalMinor {
		return ErrPayPalReadbackMismatch
	}
	return nil
}

func parseFixedMinorUnits(value string, exponent uint) (int64, error) {
	if value == "" || exponent > 3 {
		return 0, ErrInvalidPayPalDraft
	}
	whole, fraction, found := strings.Cut(value, ".")
	if whole == "" || containsNonDigit(whole) || (found && (fraction == "" || containsNonDigit(fraction))) {
		return 0, ErrInvalidPayPalDraft
	}
	unit := int64(1)
	for i := uint(0); i < exponent; i++ {
		unit *= 10
	}
	if uint(len(fraction)) > exponent {
		if containsNonZeroDigit(fraction[exponent:]) {
			return 0, ErrInvalidPayPalDraft
		}
		fraction = fraction[:exponent]
	}
	for uint(len(fraction)) < exponent {
		fraction += "0"
	}
	wholeValue, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, err
	}
	fractionValue := int64(0)
	if fraction != "" {
		fractionValue, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, err
		}
	}
	if wholeValue > (math.MaxInt64-fractionValue)/unit {
		return 0, ErrInvalidPayPalDraft
	}
	minor := wholeValue*unit + fractionValue
	if minor < 0 {
		return 0, ErrInvalidPayPalDraft
	}
	return minor, nil
}

func containsNonDigit(value string) bool {
	for _, character := range value {
		if character < '0' || character > '9' {
			return true
		}
	}
	return false
}

func containsNonZeroDigit(value string) bool {
	for _, character := range value {
		if character != '0' {
			return true
		}
	}
	return false
}
