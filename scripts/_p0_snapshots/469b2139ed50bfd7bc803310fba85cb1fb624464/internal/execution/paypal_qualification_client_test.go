package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const testQualificationInvoiceNumber = "BHGQ-0123456789abcdef"

func TestSearchQualificationInvoicesUsesOneExactSyntheticResult(t *testing.T) {
	for _, test := range []struct {
		name      string
		draftOnly bool
		body      string
		wantCount int
		wantItems int
	}{
		{
			name:      "empty preflight search",
			body:      `{"total_items":0,"items":[]}`,
			wantCount: 0,
			wantItems: 0,
		},
		{
			name:      "one exact draft match",
			draftOnly: true,
			body:      `{"total_items":1,"items":[{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHGQ-0123456789abcdef"}}]}`,
			wantCount: 1,
			wantItems: 1,
		},
		{
			name:      "duplicate JSON keys rejected",
			body:      `{"total_items":0,"total_items":0,"items":[]}`,
			wantCount: -1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var searchCalls int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == paypalTokenPath {
					_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
					return
				}
				searchCalls++
				if r.Method != http.MethodPost || r.URL.Path != paypalSearchInvoicesPath {
					t.Errorf("searchQualificationInvoices request = %s %s, want POST %s", r.Method, r.URL.Path, paypalSearchInvoicesPath)
				}
				wantQuery := url.Values{"page": {"1"}, "page_size": {"1"}, "total_required": {"true"}}
				if got := r.URL.Query(); got.Encode() != wantQuery.Encode() {
					t.Errorf("searchQualificationInvoices query = %v, want %v", got, wantQuery)
				}
				requestBody, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read searchQualificationInvoices body: %v", err)
				}
				var gotBody paypalQualificationSearchBody
				if err := json.Unmarshal(requestBody, &gotBody); err != nil {
					t.Errorf("decode searchQualificationInvoices body: %v", err)
				}
				if gotBody.InvoiceNumber != testQualificationInvoiceNumber {
					t.Errorf("searchQualificationInvoices invoice number = %q, want %q", gotBody.InvoiceNumber, testQualificationInvoiceNumber)
				}
				if test.draftOnly && (len(gotBody.Status) != 1 || gotBody.Status[0] != "DRAFT") {
					t.Errorf("searchQualificationInvoices status filter = %v, want [DRAFT]", gotBody.Status)
				}
				if !test.draftOnly && len(gotBody.Status) != 0 {
					t.Errorf("searchQualificationInvoices preflight status filter = %v, want none", gotBody.Status)
				}
				_, _ = io.WriteString(w, test.body)
			}))
			t.Cleanup(server.Close)

			client := newTestPayPalClient(server)
			count, items, status, digest, err := client.searchQualificationInvoices(context.Background(), testQualificationInvoiceNumber, test.draftOnly)
			if test.wantCount < 0 {
				if err == nil || status != http.StatusOK || !isSHA256Hex(digest) {
					t.Fatalf("searchQualificationInvoices(%s, draftOnly=%t) = %d/%d/%d/%s/%v, want rejected duplicate-key response with digest",
						testQualificationInvoiceNumber, test.draftOnly, count, len(items), status, digest, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("searchQualificationInvoices(%s) error = %v, want nil", testQualificationInvoiceNumber, err)
			}
			if count != test.wantCount || len(items) != test.wantItems || status != http.StatusOK || !isSHA256Hex(digest) || searchCalls != 1 {
				t.Fatalf("searchQualificationInvoices(%s, draftOnly=%t) = %d/%d/%d/%s calls=%d, want %d/%d/200/SHA-256 and one invoice request",
					testQualificationInvoiceNumber, test.draftOnly, count, len(items), status, digest, searchCalls, test.wantCount, test.wantItems)
			}
		})
	}
}

func TestSearchQualificationInvoicesRejectsBadIdentifiersAndUnexpectedRows(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "multiple returned rows", body: `{"total_items":2,"items":[{"id":"INV2-A","status":"DRAFT","detail":{"invoice_number":"BHGQ-0123456789abcdef"}},{"id":"INV2-B","status":"DRAFT","detail":{"invoice_number":"BHGQ-0123456789abcdef"}}]}`},
		{name: "wrong invoice number", body: `{"total_items":1,"items":[{"id":"INV2-A","status":"DRAFT","detail":{"invoice_number":"BHGQ-fedcba9876543210"}}]}`},
		{name: "non draft status", body: `{"total_items":1,"items":[{"id":"INV2-A","status":"SENT","detail":{"invoice_number":"BHGQ-0123456789abcdef"}}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == paypalTokenPath {
					_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
					return
				}
				_, _ = io.WriteString(w, test.body)
			}))
			t.Cleanup(server.Close)

			client := newTestPayPalClient(server)
			_, _, _, _, err := client.searchQualificationInvoices(context.Background(), testQualificationInvoiceNumber, true)
			if err == nil {
				t.Fatalf("searchQualificationInvoices(%s, draftOnly=true) error = nil, want malformed result refusal", testQualificationInvoiceNumber)
			}
		})
	}

	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
	t.Cleanup(server.Close)
	client := newTestPayPalClient(server)
	if _, _, _, _, err := client.searchQualificationInvoices(context.Background(), "BHG-legacy", false); err == nil {
		t.Fatal("searchQualificationInvoices(BHG-legacy) error = nil, want invalid synthetic qualification number")
	}
	if requests != 0 {
		t.Errorf("searchQualificationInvoices(BHG-legacy) sent %d requests, want zero", requests)
	}
}

func TestCreateQualificationDraftUsesExactBytesAndStableRequestID(t *testing.T) {
	const operationID = "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	payload := []byte(`{"detail":{"invoice_number":"BHGQ-0123456789abcdef"},"items":[{"name":"Synthetic service"}]}`)
	digest := sha256.Sum256(payload)
	payloadSHA256 := hex.EncodeToString(digest[:])
	var createCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-token", ExpiresIn: 3600, Scope: paypalInvoiceReadWrite})
			return
		}
		createCalls++
		if r.Method != http.MethodPost || r.URL.Path != paypalInvoicesPath {
			t.Errorf("createQualificationDraft request = %s %s, want POST %s", r.Method, r.URL.Path, paypalInvoicesPath)
		}
		requestBody, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read createQualificationDraft request: %v", err)
		}
		if string(requestBody) != string(payload) {
			t.Errorf("createQualificationDraft request body = %s, want exact reviewed bytes %s", requestBody, payload)
		}
		if r.Header.Get("PayPal-Request-Id") != operationID {
			t.Errorf("createQualificationDraft request ID = %q, want %q", r.Header.Get("PayPal-Request-Id"), operationID)
		}
		if r.Header.Get("Prefer") != "return=representation" {
			t.Errorf("createQualificationDraft Prefer header = %q, want return=representation", r.Header.Get("Prefer"))
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHGQ-0123456789abcdef"}}`)
	}))
	t.Cleanup(server.Close)

	client := newTestPayPalClient(server)
	invoice, status, responseDigest, err := client.createQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber, payload, payloadSHA256)
	if err != nil {
		t.Fatalf("createQualificationDraft(exact confirmed payload) error = %v, want nil", err)
	}
	if invoice.ID != "INV2-SYNTHETIC-001" || invoice.Status != "DRAFT" || status != http.StatusCreated ||
		!isSHA256Hex(responseDigest) || createCalls != 1 {
		t.Fatalf("createQualificationDraft(exact confirmed payload) = %#v/%d/%s calls=%d, want synthetic draft/201/digest/one create", invoice, status, responseDigest, createCalls)
	}

	if _, _, _, err := client.createQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber, payload, strings.Repeat("0", 64)); !errors.Is(err, ErrInvalidPayPalDraft) {
		t.Errorf("createQualificationDraft(changed payload digest) error = %v, want ErrInvalidPayPalDraft", err)
	}
	if createCalls != 1 {
		t.Errorf("createQualificationDraft(changed payload digest) calls = %d, want no second provider write", createCalls)
	}
}

func TestQualificationDirectClientNeverSendsThirdPartyAttributionHeaders(t *testing.T) {
	var invoiceRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PayPal-Auth-Assertion") != "" || r.Header.Get("PayPal-Partner-Attribution-Id") != "" {
			t.Errorf("direct qualification request %s %s included third-party attribution headers", r.Method, r.URL.Path)
		}
		if r.URL.Path == paypalTokenPath {
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{
				AccessToken: "synthetic-token", ExpiresIn: 3600, Scope: paypalInvoiceReadWrite,
			})
			return
		}
		invoiceRequests = append(invoiceRequests, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == paypalSearchInvoicesPath:
			_, _ = io.WriteString(w, `{"total_items":0,"items":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == paypalInvoicesPath:
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, qualificationCreatedInvoiceResponse())
		case r.Method == http.MethodGet && r.URL.Path == paypalInvoicesPath+"/INV2-SYNTHETIC-001":
			_, _ = io.WriteString(w, qualificationInvoiceResponse())
		default:
			t.Errorf("unexpected direct qualification endpoint %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client := newTestPayPalClient(server)

	if _, _, _, _, err := client.searchQualificationInvoices(context.Background(), testQualificationInvoiceNumber, false); err != nil {
		t.Fatalf("direct synthetic exact search error = %v, want nil", err)
	}
	const operationID = "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	payload := qualificationPayload()
	payloadDigest := sha256.Sum256(payload)
	if _, _, _, err := client.createQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber,
		payload, hex.EncodeToString(payloadDigest[:])); err != nil {
		t.Fatalf("direct synthetic draft create error = %v, want nil", err)
	}
	if matches, _, _, err := client.readQualificationInvoice(context.Background(), "INV2-SYNTHETIC-001", payload); err != nil || !matches.allMatch() {
		t.Fatalf("direct synthetic invoice readback = %#v, error %v, want exact match", matches, err)
	}
	want := []string{
		http.MethodPost + " " + paypalSearchInvoicesPath,
		http.MethodPost + " " + paypalInvoicesPath,
		http.MethodGet + " " + paypalInvoicesPath + "/INV2-SYNTHETIC-001",
	}
	if strings.Join(invoiceRequests, "|") != strings.Join(want, "|") {
		t.Fatalf("direct qualification invoice requests = %v, want fixed direct operation sequence %v", invoiceRequests, want)
	}
}

func TestCreateQualificationDraftPreservesUnknownOutcomeWithoutRetryOrDetailLeak(t *testing.T) {
	const operationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const responseBody = `{"debug_id":"synthetic-private-debug-id","recipient_email":"private@example.test"}`
	payload := []byte(`{"detail":{"invoice_number":"BHGQ-0123456789abcdef"}}`)
	digest := sha256.Sum256(payload)
	var createCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-token", ExpiresIn: 3600, Scope: paypalInvoiceReadWrite})
			return
		}
		createCalls++
		http.Error(w, responseBody, http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)

	client := newTestPayPalClient(server)
	_, status, responseDigest, err := client.createQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber, payload, hex.EncodeToString(digest[:]))
	if !errors.Is(err, ErrPayPalOutcomeUnknown) || status != http.StatusInternalServerError ||
		responseDigest != qualificationResponseDigest([]byte(responseBody+"\n")) || createCalls != 1 {
		t.Fatalf("createQualificationDraft(ambiguous HTTP 500) = status %d digest %s calls %d err %v, want one UNKNOWN response, response digest, and no retry", status, responseDigest, createCalls, err)
	}
	if strings.Contains(err.Error(), "synthetic-private-debug-id") || strings.Contains(err.Error(), "private@example.test") {
		t.Errorf("createQualificationDraft(ambiguous HTTP 500) error = %v, exposed provider response details", err)
	}
}

func TestReadQualificationInvoiceReturnsFieldComparisonsAndCanonicalDigest(t *testing.T) {
	payload := qualificationPayload()
	response := qualificationInvoiceResponse()
	server := newQualificationReadServer(t, response)
	defer server.Close()
	client := newTestPayPalClient(server)
	matches, status, responseDigest, err := client.readQualificationInvoice(context.Background(), "INV2-SYNTHETIC-001", payload)
	wantMatches := paypalQualificationReadbackMatches{
		ProviderID: true, DraftStatus: true, Merchant: true, Recipient: true, InvoiceNumber: true,
		InvoiceDate: true, Currency: true, Memo: true, PaymentTerms: true, LineItems: true, Total: true,
	}
	if err != nil || status != http.StatusOK || matches != wantMatches || !isSHA256Hex(responseDigest) {
		t.Fatalf("readQualificationInvoice(exact synthetic readback) = %#v/%d/%s/%v, want all exact field matches, 200, digest, nil",
			matches, status, responseDigest, err)
	}
	if !matches.allMatch() {
		t.Errorf("readQualificationInvoice(all exact fields) allMatch() = false, want true")
	}

	reordered := ` { "amount" : {"value":"5.00","currency_code":"USD"}, "items" : [{"unit_of_measure":"QUANTITY","unit_amount":{"value":"2.50","currency_code":"USD"},"quantity":"2","description":"Synthetic qualification check","name":"Synthetic line"}], "primary_recipients":[{"billing_info":{"name":{"surname":"Buyer","given_name":"Sandbox"},"email_address":"buyer@example.test"}}], "invoicer":{"name":{"surname":"Test","given_name":"BHG"},"business_name":"BHG qualification","email_address":"seller@example.test"}, "detail":{"payment_term":{"term_type":"NET_10"},"memo":"Synthetic qualification","currency_code":"USD","invoice_date":"2026-11-01","invoice_number":"BHGQ-0123456789abcdef"}, "status":"DRAFT","id":"INV2-SYNTHETIC-001" } `
	if got := qualificationResponseDigest([]byte(reordered)); got != responseDigest {
		t.Errorf("qualificationResponseDigest(reordered JSON) = %q, want canonical digest %q", got, responseDigest)
	}
}

func TestReadQualificationInvoiceReportsFieldMismatchWithoutBody(t *testing.T) {
	response := strings.Replace(qualificationInvoiceResponse(), `"status":"DRAFT"`, `"status":"SENT"`, 1)
	server := newQualificationReadServer(t, response)
	defer server.Close()
	client := newTestPayPalClient(server)
	matches, status, responseDigest, err := client.readQualificationInvoice(context.Background(), "INV2-SYNTHETIC-001", qualificationPayload())
	wantMatches := paypalQualificationReadbackMatches{
		ProviderID: true, DraftStatus: false, Merchant: true, Recipient: true, InvoiceNumber: true,
		InvoiceDate: true, Currency: true, Memo: true, PaymentTerms: true, LineItems: true, Total: true,
	}
	if !errors.Is(err, ErrPayPalReadbackMismatch) || status != http.StatusOK || matches != wantMatches || !isSHA256Hex(responseDigest) {
		t.Fatalf("readQualificationInvoice(non-draft status) = %#v/%d/%s/%v, want only draft status mismatch and response digest",
			matches, status, responseDigest, err)
	}
	if strings.Contains(err.Error(), "buyer@example.test") || strings.Contains(err.Error(), "BHGQ-") {
		t.Errorf("readQualificationInvoice(mismatch) error = %v, exposed synthetic provider details", err)
	}
}

func TestReadQualificationInvoiceFlagsEachExpectedFieldGroup(t *testing.T) {
	for _, test := range []struct {
		name          string
		oldValue      string
		newValue      string
		wantFieldName string
	}{
		{name: "merchant identity", oldValue: `"business_name":"BHG qualification"`, newValue: `"business_name":"Other merchant"`, wantFieldName: "Merchant"},
		{name: "recipient identity", oldValue: `"email_address":"buyer@example.test"`, newValue: `"email_address":"other@example.test"`, wantFieldName: "Recipient"},
		{name: "invoice number", oldValue: `"invoice_number":"BHGQ-0123456789abcdef"`, newValue: `"invoice_number":"BHGQ-fedcba9876543210"`, wantFieldName: "InvoiceNumber"},
		{name: "invoice date", oldValue: `"invoice_date":"2026-11-01"`, newValue: `"invoice_date":"2026-11-02"`, wantFieldName: "InvoiceDate"},
		{name: "currency", oldValue: `"currency_code":"USD"`, newValue: `"currency_code":"EUR"`, wantFieldName: "Currency"},
		{name: "memo", oldValue: `"memo":"Synthetic qualification"`, newValue: `"memo":"Changed memo"`, wantFieldName: "Memo"},
		{name: "payment terms", oldValue: `"term_type":"NET_10"`, newValue: `"term_type":"DUE_ON_RECEIPT"`, wantFieldName: "PaymentTerms"},
		{name: "line item", oldValue: `"description":"Synthetic qualification check"`, newValue: `"description":"Changed description"`, wantFieldName: "LineItems"},
		{name: "total", oldValue: `"value":"5.00"`, newValue: `"value":"6.00"`, wantFieldName: "Total"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := strings.Replace(qualificationInvoiceResponse(), test.oldValue, test.newValue, 1)
			server := newQualificationReadServer(t, response)
			defer server.Close()
			matches, status, responseDigest, err := newTestPayPalClient(server).readQualificationInvoice(context.Background(), "INV2-SYNTHETIC-001", qualificationPayload())
			if !errors.Is(err, ErrPayPalReadbackMismatch) || status != http.StatusOK || matches.allMatch() || !isSHA256Hex(responseDigest) {
				t.Fatalf("readQualificationInvoice(%s mismatch) = %#v/%d/%s/%v, want retained mismatch and digest",
					test.name, matches, status, responseDigest, err)
			}
			value := reflect.ValueOf(matches).FieldByName(test.wantFieldName).Bool()
			if value {
				t.Errorf("readQualificationInvoice(%s mismatch) field %s = true, want false", test.name, test.wantFieldName)
			}
		})
	}
}

func TestReplayQualificationDraftReusesExactRequestAndRequiresFirstProviderID(t *testing.T) {
	const operationID = "op_cccccccccccccccccccccccccccccccc"
	payload := qualificationPayload()
	digest := sha256.Sum256(payload)
	payloadSHA := hex.EncodeToString(digest[:])
	var createCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-token", ExpiresIn: 3600, Scope: paypalInvoiceReadWrite})
			return
		}
		createCalls++
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read replay request body: %v", err)
		}
		if string(body) != string(payload) || r.Header.Get("PayPal-Request-Id") != operationID {
			t.Errorf("replay request body/header = %s/%q, want exact payload and request ID %q", body, r.Header.Get("PayPal-Request-Id"), operationID)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, qualificationCreatedInvoiceResponse())
	}))
	defer server.Close()
	client := newTestPayPalClient(server)
	firstInvoice, _, _, err := client.createQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber, payload, payloadSHA)
	if err != nil {
		t.Fatalf("createQualificationDraft(first confirmed create) error = %v, want nil", err)
	}
	sameProviderID, status, responseDigest, err := client.replayQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber, payload, payloadSHA, firstInvoice.ID)
	if err != nil || !sameProviderID || status != http.StatusCreated || !isSHA256Hex(responseDigest) || createCalls != 2 {
		t.Fatalf("replayQualificationDraft(successful first create) = %t/%d/%s/calls=%d/%v, want same ID, 201, digest, two intentional calls, nil",
			sameProviderID, status, responseDigest, createCalls, err)
	}
	if _, _, _, err := client.replayQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber, payload, payloadSHA, "bad/id"); !errors.Is(err, ErrInvalidPayPalDraft) {
		t.Errorf("replayQualificationDraft(invalid first provider ID) error = %v, want ErrInvalidPayPalDraft", err)
	}
	if createCalls != 2 {
		t.Errorf("replayQualificationDraft(invalid first provider ID) calls = %d, want no additional create", createCalls)
	}
}

func TestReplayQualificationDraftFlagsDifferentProviderID(t *testing.T) {
	const operationID = "op_dddddddddddddddddddddddddddddddd"
	payload := qualificationPayload()
	digest := sha256.Sum256(payload)
	var createCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-token", ExpiresIn: 3600, Scope: paypalInvoiceReadWrite})
			return
		}
		createCalls++
		invoiceID := "INV2-SYNTHETIC-001"
		if createCalls == 2 {
			invoiceID = "INV2-SYNTHETIC-002"
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"id":%q,"status":"DRAFT","detail":{"invoice_number":%q}}`, invoiceID, testQualificationInvoiceNumber)
	}))
	defer server.Close()
	client := newTestPayPalClient(server)
	_, _, _, err := client.createQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber, payload, hex.EncodeToString(digest[:]))
	if err != nil {
		t.Fatalf("createQualificationDraft(first response) error = %v, want nil", err)
	}
	sameProviderID, status, responseDigest, err := client.replayQualificationDraft(context.Background(), operationID, testQualificationInvoiceNumber, payload, hex.EncodeToString(digest[:]), "INV2-SYNTHETIC-001")
	if !errors.Is(err, ErrPayPalReadbackMismatch) || sameProviderID || status != http.StatusCreated || !isSHA256Hex(responseDigest) || createCalls != 2 {
		t.Fatalf("replayQualificationDraft(changed provider ID) = %t/%d/%s/calls=%d/%v, want mismatch, digest, two calls",
			sameProviderID, status, responseDigest, createCalls, err)
	}
}

func newQualificationReadServer(t *testing.T, invoiceResponse string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != paypalInvoicesPath+"/INV2-SYNTHETIC-001" {
			t.Errorf("readQualificationInvoice request = %s %s, want GET exact prior provider ID", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, invoiceResponse)
	}))
}

func qualificationPayload() []byte {
	return []byte(`{"detail":{"invoice_number":"BHGQ-0123456789abcdef","invoice_date":"2026-11-01","currency_code":"USD","memo":"Synthetic qualification","payment_term":{"term_type":"NET_10"}},"invoicer":{"email_address":"seller@example.test","business_name":"BHG qualification","name":{"given_name":"BHG","surname":"Test"}},"primary_recipients":[{"billing_info":{"email_address":"buyer@example.test","name":{"given_name":"Sandbox","surname":"Buyer"}}}],"items":[{"name":"Synthetic line","description":"Synthetic qualification check","quantity":"2","unit_amount":{"currency_code":"USD","value":"2.50"},"unit_of_measure":"QUANTITY"}]}`)
}

func qualificationInvoiceResponse() string {
	return `{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHGQ-0123456789abcdef","invoice_date":"2026-11-01","currency_code":"USD","memo":"Synthetic qualification","payment_term":{"term_type":"NET_10"}},"invoicer":{"email_address":"seller@example.test","business_name":"BHG qualification","name":{"given_name":"BHG","surname":"Test"}},"primary_recipients":[{"billing_info":{"email_address":"buyer@example.test","name":{"given_name":"Sandbox","surname":"Buyer"}}}],"items":[{"name":"Synthetic line","description":"Synthetic qualification check","quantity":"2","unit_amount":{"currency_code":"USD","value":"2.50"},"unit_of_measure":"QUANTITY"}],"amount":{"currency_code":"USD","value":"5.00"}}`
}

func qualificationCreatedInvoiceResponse() string {
	return `{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHGQ-0123456789abcdef"}}`
}
