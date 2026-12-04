package execution

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/finance"
)

func TestPlaidSandboxSyntheticLinkExchangeAndSyncStayInsideExecutionBoundary(t *testing.T) {
	ctx := context.Background()
	store := &plaidTestTokenStore{}
	defer store.Close()
	var requests []string
	client, err := NewPlaidSandboxClient(&http.Client{Transport: plaidTestRoundTripper(func(request *http.Request) (*http.Response, error) {
		if request.URL.Scheme != "https" || request.URL.Host != "sandbox.plaid.com" {
			t.Errorf("Plaid Sandbox request URL = %s, want fixed Sandbox origin", request.URL)
		}
		body, readErr := io.ReadAll(request.Body)
		if readErr != nil {
			t.Errorf("read request body for %s: %v", request.URL.Path, readErr)
		}
		requests = append(requests, request.URL.Path)
		switch request.URL.Path {
		case "/link/token/create":
			var payload map[string]json.RawMessage
			if json.Unmarshal(body, &payload) != nil {
				t.Errorf("Plaid Link token body = %q, want JSON", body)
			}
			var products []string
			_ = json.Unmarshal(payload["products"], &products)
			var user struct {
				ClientUserID string `json:"client_user_id"`
			}
			_ = json.Unmarshal(payload["user"], &user)
			if len(products) != 1 || products[0] != "transactions" || user.ClientUserID != "usr_0123456789abcdef0123456789abcdef" {
				t.Errorf("Plaid Link request products/user = %v/%q, want Transactions and the synthetic user ID", products, user.ClientUserID)
			}
			return plaidTestResponse(http.StatusOK, `{"link_token":"link-sandbox-synthetic","expiration":"2026-11-19T00:00:00Z"}`), nil
		case "/sandbox/public_token/create":
			var payload struct {
				InstitutionID   string   `json:"institution_id"`
				InitialProducts []string `json:"initial_products"`
			}
			_ = json.Unmarshal(body, &payload)
			if payload.InstitutionID != "ins_synthetic_chime" || len(payload.InitialProducts) != 1 || payload.InitialProducts[0] != "transactions" {
				t.Errorf("Plaid Sandbox Item request = %+v, want exact synthetic institution and Transactions", payload)
			}
			return plaidTestResponse(http.StatusOK, `{"public_token":"public-sandbox-synthetic"}`), nil
		case "/item/public_token/exchange":
			var payload map[string]string
			_ = json.Unmarshal(body, &payload)
			if payload["public_token"] != "public-sandbox-synthetic" || payload["client_id"] != "synthetic-client" || payload["secret"] != "synthetic-secret" {
				t.Errorf("Plaid exchange request = %v, want synthetic public token and injected credentials", payload)
			}
			return plaidTestResponse(http.StatusOK, `{"access_token":"access-sandbox-synthetic","item_id":"AbC123Qw9"}`), nil
		case "/transactions/sync":
			var payload struct {
				ClientID    string `json:"client_id"`
				Secret      string `json:"secret"`
				AccessToken string `json:"access_token"`
				Cursor      string `json:"cursor"`
				Count       int    `json:"count"`
			}
			_ = json.Unmarshal(body, &payload)
			if payload.ClientID != "synthetic-client" || payload.Secret != "synthetic-secret" || payload.AccessToken != "access-sandbox-synthetic" ||
				payload.Cursor != "cursor-synthetic-before" || payload.Count != plaidSandboxSyncPageSize {
				t.Errorf("Plaid sync request = %+v, want synthetic credentials, vault token, exact cursor, and bounded count", payload)
			}
			return plaidTestResponse(http.StatusOK, `{"added":[{"account_id":"account-synthetic-01","transaction_id":"transaction-synthetic-01","amount":12.34,"iso_currency_code":"USD","date":"2026-11-18","name":"Synthetic Grocery","pending":true}],"modified":[],"removed":[],"next_cursor":"cursor-synthetic-after","has_more":false,"request_id":"request-synthetic-01"}`), nil
		default:
			t.Errorf("unexpected Plaid Sandbox route %s", request.URL.Path)
			return plaidTestResponse(http.StatusNotFound, `{}`), nil
		}
	})}, plaidTestCredentials{}, store)
	if err != nil {
		t.Fatalf("NewPlaidSandboxClient(synthetic dependencies) error = %v, want nil", err)
	}
	link, err := client.CreateLinkToken(ctx, PlaidSandboxLinkTokenRequest{ClientUserID: "usr_0123456789abcdef0123456789abcdef", DaysRequested: 30})
	if err != nil || link.Token != "link-sandbox-synthetic" || link.ExpiresAt.IsZero() {
		t.Fatalf("CreateLinkToken(synthetic request) = %+v, %v; want short-lived synthetic link token", link, err)
	}
	publicToken, err := client.CreateSandboxPublicToken(ctx, "ins_synthetic_chime")
	if err != nil || publicToken != "public-sandbox-synthetic" {
		t.Fatalf("CreateSandboxPublicToken(synthetic institution) = %q, %v; want synthetic public token", publicToken, err)
	}
	linked, err := client.ExchangePublicToken(ctx, publicToken)
	if err != nil || linked.ItemID != "AbC123Qw9" || store.itemID != "AbC123Qw9" {
		t.Fatalf("ExchangePublicToken(synthetic token) = %+v, saved Item ID %q, %v; want exact mixed-case provider ID", linked, store.itemID, err)
	}
	if string(store.token) != "access-sandbox-synthetic" {
		t.Fatalf("Plaid access token in injected token store = %q, want stored synthetic token", store.token)
	}
	page, err := client.SyncTransactionsPage(ctx, linked.ItemID, "cursor-synthetic-before")
	if err != nil || page.NextCursor != "cursor-synthetic-after" || page.HasMore || len(page.Added) != 1 || page.Added[0].TransactionID != "transaction-synthetic-01" {
		t.Fatalf("SyncTransactionsPage(synthetic cursor) = %+v, %v; want one bounded synthetic page", page, err)
	}
	if strings.Contains(strings.ToLower(strings.Join(requests, " ")), "transfer") || len(requests) != 4 {
		t.Errorf("Plaid Sandbox request paths = %v, want exactly four read/link routes and no payment route", requests)
	}
	if strings.Contains(link.Token, "access") || strings.Contains(linked.ItemID, "access") {
		t.Errorf("Plaid access token leaked into browser-shaped link/item result: link=%q item=%+v", link.Token, linked)
	}
}

func TestPlaidSandboxTransactionMutationAndRedirectFailClosed(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		want      error
		wantCalls int
	}{
		{name: "pagination mutation", status: http.StatusBadRequest, body: `{"error_code":"TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION"}`, want: ErrPlaidSandboxMutation, wantCalls: 1},
		{name: "redirect is not followed", status: http.StatusFound, body: `{}`, want: ErrPlaidSandboxUnavailable, wantCalls: 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			calls := 0
			client, err := NewPlaidSandboxClient(&http.Client{Transport: plaidTestRoundTripper(func(*http.Request) (*http.Response, error) {
				calls++
				response := plaidTestResponse(testCase.status, testCase.body)
				if testCase.status == http.StatusFound {
					response.Header.Set("Location", "https://example.invalid/redirect")
				}
				return response, nil
			})}, plaidTestCredentials{}, &plaidTestTokenStore{itemID: "item-synthetic-01", token: []byte("access-sandbox-synthetic"), generation: 1})
			if err != nil {
				t.Fatalf("NewPlaidSandboxClient(synthetic dependencies) error = %v, want nil", err)
			}
			_, err = client.SyncTransactionsPage(context.Background(), "item-synthetic-01", "cursor-synthetic")
			if !errors.Is(err, testCase.want) || calls != testCase.wantCalls {
				t.Errorf("SyncTransactionsPage(failed provider response) error/calls = %v/%d, want %v/%d", err, calls, testCase.want, testCase.wantCalls)
			}
		})
	}
}

func TestPlaidSandboxRejectsInvalidRequestWithoutProviderCall(t *testing.T) {
	calls := 0
	client, err := NewPlaidSandboxClient(&http.Client{Transport: plaidTestRoundTripper(func(*http.Request) (*http.Response, error) {
		calls++
		return plaidTestResponse(http.StatusOK, `{}`), nil
	})}, plaidTestCredentials{}, &plaidTestTokenStore{})
	if err != nil {
		t.Fatalf("NewPlaidSandboxClient(synthetic dependencies) error = %v, want nil", err)
	}
	if _, err := client.CreateLinkToken(context.Background(), PlaidSandboxLinkTokenRequest{ClientUserID: "owner@example.com", DaysRequested: 30}); !errors.Is(err, ErrPlaidSandboxInput) {
		t.Errorf("CreateLinkToken(real-looking user identifier) error = %v, want ErrPlaidSandboxInput", err)
	}
	if _, err := client.SyncTransactionsPage(context.Background(), "../item", "cursor"); !errors.Is(err, ErrPlaidSandboxInput) {
		t.Errorf("SyncTransactionsPage(invalid Item ID) error = %v, want ErrPlaidSandboxInput", err)
	}
	if calls != 0 {
		t.Errorf("Plaid Sandbox requests after invalid input = %d, want zero", calls)
	}
}

type plaidTestRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip plaidTestRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func plaidTestResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
	}
}

type plaidTestCredentials struct{}

func (plaidTestCredentials) LoadPlaidSandboxCredentials(context.Context) (PlaidSandboxCredentials, error) {
	return PlaidSandboxCredentials{ClientID: []byte("synthetic-client"), Secret: []byte("synthetic-secret")}, nil
}

type plaidTestTokenStore struct {
	itemID     string
	token      []byte
	generation uint64
}

func (store *plaidTestTokenStore) SavePlaidSandboxItemToken(_ context.Context, itemID string, token []byte) (uint64, error) {
	store.itemID = itemID
	clear(store.token)
	store.token = append(store.token[:0], token...)
	store.generation++
	return store.generation, nil
}

func (store *plaidTestTokenStore) LoadPlaidSandboxItemToken(_ context.Context, itemID string) (finance.PlaidItemToken, error) {
	if store.itemID != itemID || len(store.token) == 0 {
		return finance.PlaidItemToken{}, ErrPlaidSandboxUnavailable
	}
	return finance.PlaidItemToken{ItemID: store.itemID, Generation: store.generation, Value: append([]byte(nil), store.token...)}, nil
}

func (store *plaidTestTokenStore) DeletePlaidSandboxItemToken(_ context.Context, itemID string) error {
	if store.itemID != itemID || len(store.token) == 0 {
		return ErrPlaidSandboxUnavailable
	}
	clear(store.token)
	store.token = nil
	return nil
}

func (store *plaidTestTokenStore) Close() {
	clear(store.token)
	store.token = nil
	store.itemID = ""
	store.generation = 0
}
