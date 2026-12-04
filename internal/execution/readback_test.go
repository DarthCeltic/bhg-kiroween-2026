package execution

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestPayPalReadbackMatchesInvoiceV2ResponseFields(t *testing.T) {
	payload, _, err := marshalPayPalDraft(testDraftInput())
	if err != nil {
		t.Fatalf("marshalPayPalDraft(synthetic readback) error = %v", err)
	}
	const response = `{
		"id":"INV2-SYNTHETIC-001",
		"status":"DRAFT",
		"detail":{
			"invoice_number":"BHG-aaaaaaaaaaaaaaaaaaaa",
			"invoice_date":"2026-11-01",
			"currency_code":"USD",
			"memo":"Synthetic BHG sandbox invoice",
			"payment_term":{"term_type":"DUE_ON_RECEIPT"}
		},
		"invoicer":{
			"business_name":"Rivera Consulting",
			"name":{"given_name":"Alex","surname":"Rivera"},
			"email_address":"alex@example.test"
		},
		"primary_recipients":[{
			"billing_info":{
				"name":{"given_name":"Jamie","surname":"Lee"},
				"email_address":"jamie@example.test"
			}
		}],
		"items":[{
			"name":"Synthetic consulting services",
			"quantity":"1",
			"unit_amount":{"currency_code":"USD","value":"150.00"},
			"unit_of_measure":"QUANTITY"
		}],
		"amount":{"currency_code":"USD","value":"150.00"}
	}`
	var invoice paypalInvoice
	if err := json.Unmarshal([]byte(response), &invoice); err != nil {
		t.Fatalf("decode synthetic invoice-v2 response: %v", err)
	}
	if err := comparePayPalReadback(payload, invoice.ID, invoice); err != nil {
		t.Fatalf("comparePayPalReadback(invoice-v2 field names) error = %v, want nil", err)
	}

	// PayPal money values are decimal strings. Equivalent spellings must compare
	// by exact minor-unit value so harmless formatting differences do not turn a
	// correct invoice into a false mismatch.
	invoice.Items[0].UnitAmount.Value = "150"
	invoice.Amount.Value = "150.0"
	if err := comparePayPalReadback(payload, invoice.ID, invoice); err != nil {
		t.Fatalf("comparePayPalReadback(equivalent decimal formatting) error = %v, want nil", err)
	}

	invoice.Amount.Value = "150.01"
	if err := comparePayPalReadback(payload, invoice.ID, invoice); !errors.Is(err, ErrPayPalReadbackMismatch) {
		t.Fatalf("comparePayPalReadback(changed total) error = %v, want ErrPayPalReadbackMismatch", err)
	}
}

func TestParseFixedMinorUnitsAcceptsOnlyExactCurrencyPrecision(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		exponent uint
		want     int64
		wantErr  bool
	}{
		{name: "canonical USD", value: "150.00", exponent: 2, want: 15000},
		{name: "whole USD", value: "150", exponent: 2, want: 15000},
		{name: "short fraction USD", value: "150.0", exponent: 2, want: 15000},
		{name: "extra zero precision USD", value: "150.000", exponent: 2, want: 15000},
		{name: "integer currency", value: "150", exponent: 0, want: 150},
		{name: "integer currency with zero fraction", value: "150.00", exponent: 0, want: 150},
		{name: "nonzero excess precision", value: "150.001", exponent: 2, wantErr: true},
		{name: "nonzero integer-currency fraction", value: "150.01", exponent: 0, wantErr: true},
		{name: "negative", value: "-1.00", exponent: 2, wantErr: true},
		{name: "malformed", value: "1.0.0", exponent: 2, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseFixedMinorUnits(test.value, test.exponent)
			if test.wantErr {
				if !errors.Is(err, ErrInvalidPayPalDraft) {
					t.Fatalf("parseFixedMinorUnits(%q) error = %v, want ErrInvalidPayPalDraft", test.value, err)
				}
				return
			}
			if err != nil || got != test.want {
				t.Fatalf("parseFixedMinorUnits(%q) = %d, %v; want %d, nil", test.value, got, err, test.want)
			}
		})
	}
}
