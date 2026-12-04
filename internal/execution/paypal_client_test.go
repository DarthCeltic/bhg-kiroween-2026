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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testOperationID = "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestPayPalEnvironmentConfigurationFailsClosedWithoutReadingCredentials(t *testing.T) {
	t.Setenv("BHG_PAYPAL_ENV_FILE", filepath.Join(t.TempDir(), "not-read.env"))
	t.Setenv("BHG_PAYPAL_ENV", "live")
	t.Setenv("BHG_PAYPAL_CLIENT_ID", "synthetic-client")
	t.Setenv("BHG_PAYPAL_CLIENT_SECRET", "synthetic-secret")
	t.Setenv("BHG_PAYPAL_REDIRECT_URI", "http://127.0.0.1:8787/callback")
	if _, err := newPayPalSandboxFromEnvironment(); !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Fatalf("newPayPalSandboxFromEnvironment(unpackaged process) error = %v, want ErrPayPalLocalIsolationNotQualified", err)
	}
}

func TestPayPalSandboxConfigurationIgnoresDotEnvUntilIsolationIsQualified(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	contents := "BHG_PAYPAL_ENV=sandbox\nBHG_PAYPAL_CLIENT_ID=synthetic-client\nBHG_PAYPAL_CLIENT_SECRET=synthetic-secret\n"
	if err := os.WriteFile(envPath, []byte(contents), 0o600); err != nil {
		t.Fatalf("write synthetic .env fixture: %v", err)
	}
	t.Setenv("BHG_PAYPAL_ENV_FILE", envPath)

	if _, err := newPayPalSandboxFromEnvironment(); !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Fatalf("newPayPalSandboxFromEnvironment(sandbox .env) error = %v, want ErrPayPalLocalIsolationNotQualified without loading the file", err)
	}
}

func TestPayPalClientDefaultBlocksOAuthAndInvoiceRequests(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		t.Errorf("paypalClient without qualified isolation sent %s %s; want no network request", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := &paypalClient{
		clientID: "synthetic-client", clientSecret: "synthetic-secret",
		baseURL: server.URL, httpClient: server.Client(),
	}
	if _, _, err := client.bearerTokenWithScope(context.Background()); !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Errorf("paypalClient.bearerTokenWithScope(default client) error = %v, want ErrPayPalLocalIsolationNotQualified", err)
	}
	if _, _, err := client.callWithResponse(context.Background(), http.MethodGet, paypalInvoicesPath+"/synthetic-id", nil, "", http.StatusOK); !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Errorf("paypalClient.callWithResponse(default client) error = %v, want ErrPayPalLocalIsolationNotQualified", err)
	}
	if requests != 0 {
		t.Errorf("paypalClient without qualified isolation made %d HTTP requests, want 0", requests)
	}
}

func TestPayPalClientAllowsOnlyExactSandboxOrLiteralLoopbackTestOrigin(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer fake.Close()
	tests := []struct {
		name    string
		baseURL string
		want    bool
	}{
		{name: "exact Sandbox API origin", baseURL: paypalSandboxBaseURL, want: true},
		{name: "literal loopback fake server", baseURL: fake.URL, want: true},
		{name: "live PayPal origin", baseURL: "https://api-m.paypal.com"},
		{name: "lookalike Sandbox hostname", baseURL: "https://api-m.sandbox.paypal.com.attacker.example"},
		{name: "loopback hostname alias", baseURL: "http://localhost:8080"},
		{name: "remote HTTP origin", baseURL: "http://192.0.2.10:8080"},
		{name: "Sandbox path suffix", baseURL: paypalSandboxBaseURL + "/v2"},
		{name: "Sandbox query", baseURL: paypalSandboxBaseURL + "?redirect=https://attacker.example"},
		{name: "userinfo on loopback", baseURL: strings.Replace(fake.URL, "http://", "http://user:pass@", 1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := isAllowedPayPalBaseURL(test.baseURL)
			if got != test.want {
				t.Errorf("isAllowedPayPalBaseURL(%q) = %t, want %t", test.baseURL, got, test.want)
			}
		})
	}
	client := newTestPayPalClient(fake)
	client.baseURL = "https://api-m.sandbox.paypal.com.attacker.example"
	if _, _, err := client.bearerTokenWithScope(context.Background()); !errors.Is(err, ErrPayPalSandboxOnly) {
		t.Fatalf("paypalClient.bearerTokenWithScope(lookalike host) error = %v, want ErrPayPalSandboxOnly", err)
	}
}

func TestPayPalClientDoesNotFollowOAuthRedirect(t *testing.T) {
	var redirectedRequests int
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirectedRequests++
		w.WriteHeader(http.StatusOK)
	}))
	defer redirect.Close()
	var sourceRequests int
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sourceRequests++
		if r.URL.Path != paypalTokenPath || r.Method != http.MethodPost {
			t.Errorf("OAuth redirect source request = %s %s, want POST token endpoint", r.Method, r.URL.Path)
		}
		if username, password, ok := r.BasicAuth(); !ok || username != "sandbox-client" || password != "sandbox-secret" {
			t.Errorf("OAuth redirect source BasicAuth = %q/%q/%t, want synthetic credentials", username, password, ok)
		}
		http.Redirect(w, r, redirect.URL+"/capture", http.StatusFound)
	}))
	defer source.Close()

	client := newTestPayPalClient(source)
	if _, _, err := client.bearerTokenWithScope(context.Background()); err == nil {
		t.Fatal("paypalClient.bearerTokenWithScope(OAuth redirect) error = nil, want an HTTP 302 error")
	}
	if sourceRequests != 1 || redirectedRequests != 0 {
		t.Fatalf("OAuth redirect requests = source %d destination %d, want 1/0", sourceRequests, redirectedRequests)
	}
}

func TestPayPalClientMarksCreateRedirectUnknownWithoutForwardingPayload(t *testing.T) {
	var forwardedRequests int
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		forwardedRequests++
		w.WriteHeader(http.StatusCreated)
	}))
	defer redirect.Close()
	var createCalls int
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/readwrite"}`)
			return
		}
		createCalls++
		if r.Method != http.MethodPost || r.URL.Path != paypalInvoicesPath {
			t.Errorf("create redirect source request = %s %s, want one invoice POST", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("PayPal-Request-Id"); got != testOperationID {
			t.Errorf("PayPal-Request-Id on redirected create = %q, want stable operation ID %q", got, testOperationID)
		}
		http.Redirect(w, r, redirect.URL+"/capture", http.StatusFound)
	}))
	defer source.Close()

	_, err := newTestPayPalClient(source).createDraftPayload(context.Background(), frozenDispatchForInput(t, testDraftInput()))
	if !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("paypalClient.createDraft(redirect after POST) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	if createCalls != 1 || forwardedRequests != 0 {
		t.Fatalf("create redirect calls = source %d destination %d, want one create and no redirect follow", createCalls, forwardedRequests)
	}
}

func TestPayPalCreateDraftRejectsPayloadNotBoundToFrozenOperation(t *testing.T) {
	serverCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		serverCalls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	input := testDraftInput()
	payload, invoiceNumber, err := marshalPayPalDraft(input)
	if err != nil {
		t.Fatalf("marshalPayPalDraft(synthetic fixture) error = %v, want nil", err)
	}
	base := frozenDispatchForTest(input.OperationID, invoiceNumber, payload)
	wrongInvoicePayload := strings.Replace(string(payload), invoiceNumber, "BHG-00000000000000000000", 1)
	unknownFieldPayload := strings.TrimSuffix(string(payload), "}") + `,"send_to_recipient":true}`
	duplicateKeyPayload := strings.Replace(string(payload), `"invoice_number":"`+invoiceNumber+`"`, `"invoice_number":"`+invoiceNumber+`","invoice_number":"BHG-00000000000000000000"`, 1)
	tests := []struct {
		name    string
		payload []byte
	}{
		{name: "frozen invoice number mismatch", payload: []byte(wrongInvoicePayload)},
		{name: "unapproved send control", payload: []byte(unknownFieldPayload)},
		{name: "duplicate invoice number key", payload: []byte(duplicateKeyPayload)},
		{name: "alternate serialization", payload: append([]byte(" "), payload...)},
	}
	client := newTestPayPalClient(server)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			draft := base
			draft.Payload = append([]byte(nil), test.payload...)
			digest := sha256.Sum256(draft.Payload)
			draft.PayloadSHA256 = hex.EncodeToString(digest[:])
			if _, err := client.createDraftPayload(context.Background(), draft); !errors.Is(err, ErrInvalidPayPalDraft) {
				t.Fatalf("paypalClient.createDraftPayload(%s) error = %v, want ErrInvalidPayPalDraft", test.name, err)
			}
		})
	}
	if serverCalls != 0 {
		t.Fatalf("invalid frozen payload HTTP calls = %d, want 0", serverCalls)
	}
}

func TestPayPalCreateDraftRequiresDurableDispatchBinding(t *testing.T) {
	var serverRequests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		serverRequests++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	base := frozenDispatchForInput(t, testDraftInput())
	tests := []struct {
		name   string
		mutate func(*frozenDraftDispatch)
	}{
		{name: "missing committed decision", mutate: func(dispatch *frozenDraftDispatch) { dispatch.DecisionID = "" }},
		{name: "malformed decision ID", mutate: func(dispatch *frozenDraftDispatch) { dispatch.DecisionID = "dec_not-a-ledger-id" }},
		{name: "missing committed attempt", mutate: func(dispatch *frozenDraftDispatch) { dispatch.AttemptID = "" }},
		{name: "malformed attempt ID", mutate: func(dispatch *frozenDraftDispatch) { dispatch.AttemptID = "att_not-a-ledger-id" }},
		{name: "missing account binding", mutate: func(dispatch *frozenDraftDispatch) { dispatch.AccountReference = "" }},
	}
	client := newTestPayPalClient(server)
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			dispatch := base
			testCase.mutate(&dispatch)
			if _, err := client.createDraftPayload(context.Background(), dispatch); !errors.Is(err, ErrDraftNotReady) {
				t.Fatalf("paypalClient.createDraftPayload(%s) error = %v, want ErrDraftNotReady", testCase.name, err)
			}
		})
	}
	if serverRequests != 0 {
		t.Fatalf("paypalClient.createDraftPayload(incomplete dispatch) HTTP requests = %d, want 0", serverRequests)
	}
}
func TestPayPalCreateDraftUsesSandboxOAuthAndDraftOnlyRequest(t *testing.T) {
	var invoiceCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case paypalTokenPath:
			username, password, ok := r.BasicAuth()
			if !ok || username != "sandbox-client" || password != "sandbox-secret" {
				t.Errorf("sandbox OAuth credentials = %q/%q, want configured synthetic credentials", username, password)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read OAuth body: %v", err)
			}
			if string(body) != "grant_type=client_credentials" {
				t.Errorf("OAuth body = %q, want client_credentials grant", body)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/read https://uri.paypal.com/services/invoicing/invoices/readwrite"}`)
		case paypalInvoicesPath:
			invoiceCalls++
			if r.Method != http.MethodPost {
				t.Errorf("invoice method = %s, want POST", r.Method)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer synthetic-access-token" {
				t.Errorf("invoice Authorization = %q, want sandbox bearer token", got)
			}
			if got := r.Header.Get("PayPal-Request-Id"); got != testOperationID {
				t.Errorf("PayPal-Request-Id = %q, want stable operation id %q", got, testOperationID)
			}
			if got := r.Header.Get("Prefer"); got != "return=representation" {
				t.Errorf("Prefer = %q, want return=representation", got)
			}
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode invoice payload: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			detail := payload["detail"].(map[string]any)
			if got := detail["invoice_number"]; got != "BHG-aaaaaaaaaaaaaaaaaaaa" {
				t.Errorf("detail.invoice_number = %v, want deterministic BHG invoice number", got)
			}
			if got := detail["currency_code"]; got != "USD" {
				t.Errorf("detail.currency_code = %v, want USD", got)
			}
			if _, ok := payload["send_to_recipient"]; ok {
				t.Error("draft payload unexpectedly contains a send notification control")
			}
			items := payload["items"].([]any)
			item := items[0].(map[string]any)
			amount := item["unit_amount"].(map[string]any)
			if got := amount["value"]; got != "150.00" {
				t.Errorf("unit_amount.value = %v, want exact USD decimal 150.00", got)
			}
			if got := item["quantity"]; got != "1" {
				t.Errorf("quantity = %v, want string quantity 1", got)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHG-aaaaaaaaaaaaaaaaaaaa","currency_code":"USD"}}`)
		default:
			t.Errorf("unexpected PayPal route %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestPayPalClient(server)
	invoice, err := client.createDraftPayload(context.Background(), frozenDispatchForInput(t, testDraftInput()))
	if err != nil {
		t.Fatalf("createDraft(synthetic USD draft) error = %v, want nil", err)
	}
	if invoice.ID != "INV2-SYNTHETIC-001" || invoice.Status != "DRAFT" {
		t.Fatalf("createDraft(synthetic USD draft) = id %q status %q, want synthetic ID and DRAFT", invoice.ID, invoice.Status)
	}
	if invoiceCalls != 1 {
		t.Errorf("createDraft invoice POST count = %d, want 1", invoiceCalls)
	}
}

func TestPayPalCreateLinkOnlyResponseUsesExactReadbackContract(t *testing.T) {
	t.Parallel()
	assertPayPalCreateLinkOnlyReadbackContract(t, `{"links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET"}]}`)
}

func TestPayPalCreateTopLevelHrefResponseUsesExactReadbackContract(t *testing.T) {
	t.Parallel()
	assertPayPalCreateLinkOnlyReadbackContract(t, `{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET"}`)
}

func assertPayPalCreateLinkOnlyReadbackContract(t *testing.T, createResponse string) {
	t.Helper()
	const invoiceID = "INV2-SYNTHETIC-001"
	const readbackResponse = `{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHG-aaaaaaaaaaaaaaaaaaaa","invoice_date":"2026-11-01","currency_code":"USD","memo":"Synthetic BHG sandbox invoice","payment_term":{"term_type":"DUE_ON_RECEIPT"}},"invoicer":{"email_address":"alex@example.test","business_name":"Rivera Consulting","name":{"given_name":"Alex","surname":"Rivera"}},"primary_recipients":[{"billing_info":{"email_address":"jamie@example.test","name":{"given_name":"Jamie","surname":"Lee"}}}],"items":[{"name":"Synthetic consulting services","quantity":"1","unit_amount":{"currency_code":"USD","value":"150.00"},"unit_of_measure":"QUANTITY"}],"amount":{"currency_code":"USD","value":"150.00"}}`
	var createCalls int
	var readCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == paypalTokenPath:
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/read https://uri.paypal.com/services/invoicing/invoices/readwrite"}`)
		case r.Method == http.MethodPost && r.URL.Path == paypalInvoicesPath:
			createCalls++
			if got := r.Header.Get("PayPal-Request-Id"); got != testOperationID {
				t.Errorf("link-only Create PayPal-Request-Id = %q, want %q", got, testOperationID)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, createResponse)
		case r.Method == http.MethodGet && r.URL.Path == paypalInvoicesPath+"/"+invoiceID:
			readCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, readbackResponse)
		default:
			t.Errorf("link-only Create contract request = %s %s, want token, one invoice Create, and same-ID GET", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTestPayPalClient(server)
	dispatch := frozenDispatchForInput(t, testDraftInput())
	created, err := client.createDraftPayload(context.Background(), dispatch)
	if err != nil {
		t.Fatalf("paypalClient.createDraftPayload(link-only Create response) error = %v, want nil", err)
	}
	if created.ID != invoiceID || !created.createResponseLinkOnly || created.Status != "" || created.Detail.InvoiceNumber != "" {
		t.Fatalf("paypalClient.createDraftPayload(link-only Create response) = id %q linkOnly %t status %q invoice number %q, want ID only pending readback", created.ID, created.createResponseLinkOnly, created.Status, created.Detail.InvoiceNumber)
	}
	if created.createResponseDigest == ([sha256.Size]byte{}) {
		t.Fatal("paypalClient.createDraftPayload(link-only Create response) omitted exact response digest")
	}
	if got, want := created.createResponseDigest, sha256.Sum256([]byte(createResponse)); got != want {
		t.Errorf("paypalClient.createDraftPayload(link-only Create response) digest = %x, want exact 201 body digest %x", got, want)
	}
	readback, err := client.showInvoice(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("paypalClient.showInvoice(link-only Create ID) error = %v, want nil", err)
	}
	if err := comparePayPalReadback(dispatch.Payload, created.ID, readback); err != nil {
		t.Errorf("comparePayPalReadback(link-only Create same-ID GET) error = %v, want exact recipient, line, currency, amount, and DRAFT match", err)
	}
	if createCalls != 1 || readCalls != 1 {
		t.Errorf("link-only Create contract requests = Create %d GET %d, want exactly 1/1", createCalls, readCalls)
	}
}

func TestPayPalCreateLinkOnlyRejectsMalformedOrAmbiguousSelfLinksWithoutRetry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		response string
	}{
		{name: "foreign host", response: `{"links":[{"href":"https://attacker.example/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET"}]}`},
		{name: "wrong path", response: `{"links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001/send","rel":"self","method":"GET"}]}`},
		{name: "query string", response: `{"links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001?next=https://attacker.example","rel":"self","method":"GET"}]}`},
		{name: "links form unknown root field", response: `{"links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET"}],"next":"https://attacker.example"}`},
		{name: "ambiguous self links", response: `{"links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET"},{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-002","rel":"self","method":"GET"}]}`},
		{name: "non-read self link", response: `{"links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"POST"}]}`},
		{name: "mixed top-level and links forms", response: `{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET","links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET"}]}`},
		{name: "top-level link with conflicting inline ID", response: `{"id":"INV2-SYNTHETIC-002","href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET","status":"DRAFT","detail":{"invoice_number":"BHG-aaaaaaaaaaaaaaaaaaaa"}}`},
		{name: "top-level unknown field", response: `{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET","next":"https://attacker.example"}`},
		{name: "top-level wrong method", response: `{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"POST"}`},
		{name: "top-level foreign host", response: `{"href":"https://attacker.example/v2/invoicing/invoices/INV2-SYNTHETIC-001","rel":"self","method":"GET"}`},
		{name: "top-level wrong path", response: `{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001/send","rel":"self","method":"GET"}`},
		{name: "top-level query", response: `{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001?mode=other","rel":"self","method":"GET"}`},
		{name: "top-level fragment", response: `{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001#other","rel":"self","method":"GET"}`},
		{name: "top-level malformed link", response: `{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-001","method":"GET"}`},
		{name: "inline ID conflicts with self link", response: `{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHG-aaaaaaaaaaaaaaaaaaaa"},"links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-002","rel":"self","method":"GET"}]}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			var createCalls int
			var invoiceReads int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == paypalTokenPath {
					_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/readwrite"}`)
					return
				}
				if r.Method == http.MethodPost && r.URL.Path == paypalInvoicesPath {
					createCalls++
					w.WriteHeader(http.StatusCreated)
					_, _ = io.WriteString(w, testCase.response)
					return
				}
				if r.Method == http.MethodGet {
					invoiceReads++
				}
				t.Errorf("invalid link response request = %s %s, want only token and one Create with no GET", r.Method, r.URL.Path)
				http.NotFound(w, r)
			}))
			defer server.Close()

			_, err := newTestPayPalClient(server).createDraftPayload(context.Background(), frozenDispatchForInput(t, testDraftInput()))
			if !errors.Is(err, ErrPayPalOutcomeUnknown) {
				t.Errorf("paypalClient.createDraftPayload(%s) error = %v, want ErrPayPalOutcomeUnknown", testCase.name, err)
			}
			if createCalls != 1 || invoiceReads != 0 {
				t.Errorf("paypalClient.createDraftPayload(%s) requests = Create %d GET %d, want 1/0 and no retry", testCase.name, createCalls, invoiceReads)
			}
		})
	}
}

func TestPayPalCreateDraftMarksServerFailureUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/read https://uri.paypal.com/services/invoicing/invoices/readwrite"}`)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"debug_id":"synthetic-debug-id"}`)
	}))
	defer server.Close()

	_, err := newTestPayPalClient(server).createDraftPayload(context.Background(), frozenDispatchForInput(t, testDraftInput()))
	if !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("createDraft(HTTP 500) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	if err != nil && strings.Contains(err.Error(), "synthetic-debug-id") {
		t.Errorf("createDraft error leaked provider response details: %v", err)
	}
}

func TestPayPalDraftValidationUsesCurrencyMinorUnits(t *testing.T) {
	input := testDraftInput()
	input.CurrencyCode = "JPY"
	input.Items[0].UnitAmountMinor = 150
	body, _, err := marshalPayPalDraft(input)
	if err != nil {
		t.Fatalf("marshalPayPalDraft(JPY integer amount) error = %v, want nil", err)
	}
	if !strings.Contains(string(body), `"value":"150"`) {
		t.Errorf("marshalPayPalDraft(JPY integer amount) body = %s, want integer amount 150", body)
	}

	input.CurrencyCode = "USD"
	input.Items[0].UnitAmountMinor = -1
	if _, _, err := marshalPayPalDraft(input); !errors.Is(err, ErrInvalidPayPalDraft) {
		t.Errorf("marshalPayPalDraft(negative amount) error = %v, want ErrInvalidPayPalDraft", err)
	}

	input.Items[0].UnitAmountMinor = 15000
	input.CurrencyCode = "KWD"
	if _, _, err := marshalPayPalDraft(input); !errors.Is(err, ErrInvalidPayPalDraft) {
		t.Errorf("marshalPayPalDraft(unsupported PayPal currency) error = %v, want ErrInvalidPayPalDraft", err)
	}
}

func TestPayPalShowInvoiceUsesReadOnlyInvoiceRoute(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/read https://uri.paypal.com/services/invoicing/invoices/readwrite"}`)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != paypalInvoicesPath+"/INV2-SYNTHETIC-001" {
			t.Errorf("show invoice route = %s %s, want GET invoice detail", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHG-synthetic","currency_code":"USD"}}`)
	}))
	defer server.Close()

	invoice, err := newTestPayPalClient(server).showInvoice(context.Background(), "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("showInvoice(synthetic id) error = %v, want nil", err)
	}
	if invoice.Status != "DRAFT" {
		t.Errorf("showInvoice(synthetic id) status = %q, want DRAFT", invoice.Status)
	}
	if _, err := newTestPayPalClient(server).showInvoice(context.Background(), "bad/id"); !errors.Is(err, ErrInvalidPayPalDraft) {
		t.Errorf("showInvoice(invalid id) error = %v, want ErrInvalidPayPalDraft", err)
	}
}

func TestPayPalDraftCreateRequiresGrantedWriteScope(t *testing.T) {
	var invoiceCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/read"}`)
			return
		}
		invoiceCalls++
		t.Errorf("invoice route %s should not be called without draft-create scope", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer server.Close()

	_, err := newTestPayPalClient(server).createDraftPayload(context.Background(), frozenDispatchForInput(t, testDraftInput()))
	if !errors.Is(err, ErrPayPalPermissionMissing) {
		t.Fatalf("createDraft(read-only token) error = %v, want ErrPayPalPermissionMissing", err)
	}
	if invoiceCalls != 0 {
		t.Fatalf("invoice calls without draft-create scope = %d, want 0", invoiceCalls)
	}
}

func TestPayPalInvoiceSearchUsesReadOnlyV2SearchRoute(t *testing.T) {
	var searchCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/read"}`)
			return
		}
		searchCalls++
		if r.Method != http.MethodPost || r.URL.Path != paypalSearchInvoicesPath {
			t.Errorf("invoice search route = %s %s, want POST v2 search-invoices", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("page_size") != "100" || r.URL.Query().Get("total_required") != "true" {
			t.Errorf("invoice search query = %v, want bounded first page with total count", r.URL.Query())
		}
		if got := r.Header.Get("PayPal-Request-Id"); got != "" {
			t.Errorf("read-only search unexpectedly has PayPal-Request-Id %q", got)
		}
		var body paypalInvoiceSearchBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode invoice search body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if body.InvoiceNumber != "BHG-aaaaaaaaaaaaaaaaaaaa" || body.RecipientEmail != "jamie@example.test" || body.CurrencyCode != "USD" ||
			body.TotalAmountRange.LowerAmount.Value != "150.00" || body.TotalAmountRange.UpperAmount.Value != "150.00" {
			t.Errorf("invoice search body = %+v, want exact frozen invoice filters", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"total_items":1,"total_pages":1,"items":[{"id":"INV2-SYNTHETIC-001","status":"DRAFT","detail":{"invoice_number":"BHG-aaaaaaaaaaaaaaaaaaaa"}}]}`)
	}))
	defer server.Close()

	result, err := newTestPayPalClient(server).searchInvoices(context.Background(), paypalInvoiceSearchCriteria{
		InvoiceNumber: "BHG-aaaaaaaaaaaaaaaaaaaa", RecipientEmail: "jamie@example.test", CurrencyCode: "USD", TotalAmount: "150.00",
	})
	if err != nil {
		t.Fatalf("searchInvoices(synthetic exact criteria) error = %v, want nil", err)
	}
	if result.TotalItems != 1 || result.TotalPages != 1 || len(result.Items) != 1 || result.Items[0].ID != "INV2-SYNTHETIC-001" {
		t.Fatalf("searchInvoices result = %+v, want one synthetic match", result)
	}
	if len(result.ResponseSHA256) != 64 {
		t.Fatalf("searchInvoices response digest length = %d, want 64 hex characters", len(result.ResponseSHA256))
	}
	if searchCalls != 1 {
		t.Fatalf("search-invoices POST count = %d, want 1", searchCalls)
	}
}

func TestPayPalInvoiceSearchServerFailureIsNotCreateOutcomeUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalTokenPath {
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/read"}`)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	_, err := newTestPayPalClient(server).searchInvoices(context.Background(), paypalInvoiceSearchCriteria{
		InvoiceNumber: "BHG-aaaaaaaaaaaaaaaaaaaa", RecipientEmail: "jamie@example.test", CurrencyCode: "USD", TotalAmount: "150.00",
	})
	if err == nil || errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("searchInvoices(HTTP 500) error = %v, want a read-only request error, not create outcome unknown", err)
	}
}

func TestPayPalInvoiceScopeRecognizesDocumentedLegacyInvoicingGrant(t *testing.T) {
	if !hasPayPalScope(paypalInvoiceLegacy, paypalInvoiceRead) {
		t.Fatal("documented broad invoicing grant did not satisfy read permission")
	}
	if !hasPayPalScope(paypalInvoiceLegacy, paypalInvoiceReadWrite) {
		t.Fatal("documented broad invoicing grant did not satisfy draft-create permission")
	}
	if hasPayPalScope(paypalInvoiceLegacy, "https://uri.paypal.com/services/payments/payment/authcapture") {
		t.Fatal("broad invoicing grant unexpectedly satisfied an unrelated permission")
	}
}

func TestPayPalAdapterAllowlistExcludesSendAndPaymentRoutes(t *testing.T) {
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, paypalInvoicesPath + "/INV2-SYNTHETIC-001/send"},
		{http.MethodPost, paypalInvoicesPath + "/INV2-SYNTHETIC-001/payments"},
		{http.MethodPost, paypalInvoicesPath + "/INV2-SYNTHETIC-001"},
		{http.MethodDelete, paypalInvoicesPath + "/INV2-SYNTHETIC-001"},
	} {
		if _, allowed := requiredPayPalScope(route.method, route.path); allowed {
			t.Errorf("requiredPayPalScope(%s, %s) unexpectedly allowed a non-P0 route", route.method, route.path)
		}
	}
	if scope, allowed := requiredPayPalScope(http.MethodPost, paypalSearchInvoicesPath); !allowed || scope != paypalInvoiceRead {
		t.Fatalf("search-invoices scope = %q allowed=%t; want read-only access", scope, allowed)
	}
}

func newTestPayPalClient(server *httptest.Server) *paypalClient {
	return &paypalClient{
		clientID:                  "sandbox-client",
		clientSecret:              "sandbox-secret",
		baseURL:                   server.URL,
		httpClient:                server.Client(),
		testOnlyProviderTransport: true, allowExternalRequests: true,
	}
}

func frozenDispatchForTest(operationID, invoiceNumber string, payload []byte) frozenDraftDispatch {
	digest := sha256.Sum256(payload)
	return frozenDraftDispatch{
		OperationID: operationID, AccountReference: "acct-aaaaaaaaaaaaaaaa",
		ProviderRequestID: operationID, InvoiceNumber: invoiceNumber,
		Payload: append([]byte(nil), payload...), PayloadSHA256: hex.EncodeToString(digest[:]),
		DecisionID: "dec_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AttemptID: "att_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
}

func frozenDispatchForInput(t *testing.T, input paypalDraftInput) frozenDraftDispatch {
	t.Helper()
	payload, invoiceNumber, err := marshalPayPalDraft(input)
	if err != nil {
		t.Fatalf("marshalPayPalDraft(synthetic test input): %v", err)
	}
	return frozenDispatchForTest(input.OperationID, invoiceNumber, payload)
}

func testDraftInput() paypalDraftInput {
	return paypalDraftInput{
		OperationID:          testOperationID,
		InvoiceDate:          "2026-11-01",
		CurrencyCode:         "USD",
		InvoicerGivenName:    "Alex",
		InvoicerSurname:      "Rivera",
		InvoicerBusinessName: "Rivera Consulting",
		InvoicerEmail:        "alex@example.test",
		RecipientGivenName:   "Jamie",
		RecipientSurname:     "Lee",
		RecipientEmail:       "jamie@example.test",
		Memo:                 "Synthetic BHG sandbox invoice",
		Items: []paypalDraftItem{{
			Name:            "Synthetic consulting services",
			Quantity:        1,
			UnitAmountMinor: 15000,
		}},
	}
}
