package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
)

func TestBuildPayPalDraftPreviewUsesExactPayloadAndIntegerMoney(t *testing.T) {
	preview, err := BuildPayPalDraftPreview(PayPalDraftPreviewInput{
		InvoiceDate:          "2026-10-31",
		CurrencyCode:         "USD",
		InvoicerGivenName:    "Casey",
		InvoicerSurname:      "Example",
		InvoicerBusinessName: "Synthetic Services LLC",
		InvoicerEmail:        "casey@example.test",
		RecipientGivenName:   "Riley",
		RecipientSurname:     "Example",
		RecipientEmail:       "riley@example.test",
		Memo:                 "Synthetic invoice preview",
		Items: []DraftLineItemPreview{{
			Name:        "Synthetic consulting",
			Description: "Two synthetic service hours",
			Quantity:    2,
			UnitAmount:  "75.25",
		}},
	})
	if err != nil {
		t.Fatalf("BuildPayPalDraftPreview(synthetic USD input) error = %v, want nil", err)
	}
	if preview.Environment != "sandbox" || preview.Reserved || preview.ProviderContacted {
		t.Errorf("BuildPayPalDraftPreview(synthetic USD input) boundaries = %#v, want sandbox and no reservation/provider contact", preview)
	}
	if preview.TotalMinor != "15050" || preview.TotalAmount != "150.50" || preview.CurrencyExponent != 2 {
		t.Errorf("BuildPayPalDraftPreview(synthetic USD input) total/amount/exponent = %s/%s/%d, want 15050/150.50/2", preview.TotalMinor, preview.TotalAmount, preview.CurrencyExponent)
	}
	if len(preview.PayloadSHA256) != 64 {
		t.Fatalf("BuildPayPalDraftPreview(synthetic USD input) payload digest length = %d, want 64", len(preview.PayloadSHA256))
	}
	digest := sha256.Sum256(preview.Payload)
	if got := hex.EncodeToString(digest[:]); got != preview.PayloadSHA256 {
		t.Errorf("BuildPayPalDraftPreview(synthetic USD input) payload digest = %s, want %s", preview.PayloadSHA256, got)
	}
	var payload struct {
		Detail struct {
			InvoiceNumber string `json:"invoice_number"`
			InvoiceDate   string `json:"invoice_date"`
			Memo          string `json:"memo"`
		} `json:"detail"`
		Amount   any `json:"amount"`
		Invoicer struct {
			Email string `json:"email_address"`
		} `json:"invoicer"`
		Items []struct {
			Quantity string `json:"quantity"`
			Unit     struct {
				Value string `json:"value"`
			} `json:"unit_amount"`
		} `json:"items"`
	}
	if err := json.Unmarshal(preview.Payload, &payload); err != nil {
		t.Fatalf("json.Unmarshal(PayPal preview payload) error = %v, want nil", err)
	}
	if payload.Detail.InvoiceNumber != preview.CandidateInvoiceNo || payload.Detail.InvoiceDate != "2026-10-31" || payload.Detail.Memo != "Synthetic invoice preview" {
		t.Errorf("BuildPayPalDraftPreview(synthetic USD input) detail = %#v, want candidate number/date/memo", payload.Detail)
	}
	if payload.Invoicer.Email != "casey@example.test" || len(payload.Items) != 1 || payload.Items[0].Quantity != "2" || payload.Items[0].Unit.Value != "75.25" {
		t.Errorf("BuildPayPalDraftPreview(synthetic USD input) parties/items = %#v/%#v, want exact synthetic input", payload.Invoicer, payload.Items)
	}
	if payload.Amount != nil {
		t.Errorf("BuildPayPalDraftPreview(synthetic USD input) payload total = %#v, want PayPal to calculate it from line items", payload.Amount)
	}
}

func TestParsePayPalAmountUsesCurrencyExponentAndRejectsAmbiguousValues(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		exponent uint
		want     int64
		wantErr  bool
	}{
		{name: "USD whole", value: "12", exponent: 2, want: 1200},
		{name: "USD cents", value: "12.3", exponent: 2, want: 1230},
		{name: "zero decimal currency", value: "1500", exponent: 0, want: 1500},
		{name: "too many decimals", value: "12.345", exponent: 2, wantErr: true},
		{name: "decimal forbidden for zero exponent", value: "12.0", exponent: 0, wantErr: true},
		{name: "trailing decimal", value: "12.", exponent: 2, wantErr: true},
		{name: "missing whole part", value: ".50", exponent: 2, wantErr: true},
		{name: "negative", value: "-1.00", exponent: 2, wantErr: true},
		{name: "non-decimal", value: "1e3", exponent: 2, wantErr: true},
		{name: "zero", value: "0.00", exponent: 2, wantErr: true},
		{name: "overflow", value: "92233720368547758.08", exponent: 2, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parsePayPalAmount(test.value, test.exponent)
			if test.wantErr {
				if !errors.Is(err, ErrInvalidPayPalDraft) {
					t.Errorf("parsePayPalAmount(%q, %d) error = %v, want ErrInvalidPayPalDraft", test.value, test.exponent, err)
				}
				return
			}
			if err != nil || got != test.want {
				t.Errorf("parsePayPalAmount(%q, %d) = %d, %v; want %d, nil", test.value, test.exponent, got, err, test.want)
			}
		})
	}
}

func TestBuildPayPalDraftPreviewRejectsUnsupportedCurrencyAndInvalidParty(t *testing.T) {
	tests := []struct {
		name  string
		input PayPalDraftPreviewInput
	}{
		{
			name: "unsupported currency",
			input: PayPalDraftPreviewInput{
				InvoiceDate: "2026-10-31", CurrencyCode: "ZZZ", Items: []DraftLineItemPreview{{Name: "Synthetic item", Quantity: 1, UnitAmount: "1.00"}},
			},
		},
		{
			name: "invalid email",
			input: PayPalDraftPreviewInput{
				InvoiceDate: "2026-10-31", CurrencyCode: "USD", InvoicerGivenName: "Casey", InvoicerSurname: "Example",
				InvoicerBusinessName: "Synthetic Services LLC", InvoicerEmail: "not-an-email", RecipientGivenName: "Riley",
				RecipientSurname: "Example", RecipientEmail: "riley@example.test", Items: []DraftLineItemPreview{{Name: "Synthetic item", Quantity: 1, UnitAmount: "1.00"}},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := BuildPayPalDraftPreview(test.input); !errors.Is(err, ErrInvalidPayPalDraft) {
				t.Errorf("BuildPayPalDraftPreview(%s) error = %v, want ErrInvalidPayPalDraft", test.name, err)
			}
		})
	}
}
