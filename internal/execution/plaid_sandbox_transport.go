package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/finance"
)

const (
	plaidSandboxOrigin         = "https://sandbox.plaid.com"
	plaidSandboxResponseLimit  = 4 << 20
	plaidSandboxSyncPageSize   = 500
	plaidSandboxRequestTimeout = 15 * time.Second
	plaidSandboxTransactions   = "transactions"
)

var (
	ErrPlaidSandboxUnavailable             = errors.New("Plaid Sandbox request is unavailable")
	ErrPlaidSandboxInput                   = errors.New("Plaid Sandbox request is invalid")
	ErrPlaidSandboxResponse                = errors.New("Plaid Sandbox response is invalid")
	ErrPlaidSandboxMutation                = errors.New("Plaid transaction sync changed during pagination")
	ErrPlaidSandboxTokenChanged            = finance.ErrPlaidItemTokenChanged
	ErrPlaidSandboxCredentialUnavailable   = errors.New("Plaid Sandbox protected credentials are unavailable")
	ErrPlaidSandboxCredentialOwnerMismatch = errors.New("Plaid Sandbox credential owner binding is invalid")
	ErrPlaidSandboxCredentialWriteUnknown  = errors.New("Plaid Sandbox credential write could not be verified")
	plaidSandboxOpaqueID                   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	plaidSandboxClientUserID               = regexp.MustCompile(`^usr_[a-f0-9]{32}$`)
	plaidSandboxAmount                     = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
	plaidSandboxCurrency                   = regexp.MustCompile(`^[A-Z]{3}$`)
	plaidSandboxAccessToken                = regexp.MustCompile(`^access-sandbox-[A-Za-z0-9_-]{1,496}$`)
)

// PlaidSandboxCredentials are loaded from the execution-plane credential
// boundary for one request and cleared by the caller after use.
type PlaidSandboxCredentials struct {
	ClientID []byte
	Secret   []byte
}

func (PlaidSandboxCredentials) String() string   { return "PlaidSandboxCredentials{values:[redacted]}" }
func (PlaidSandboxCredentials) GoString() string { return "PlaidSandboxCredentials{values:[redacted]}" }

type PlaidSandboxCredentialSource interface {
	LoadPlaidSandboxCredentials(context.Context) (PlaidSandboxCredentials, error)
}

// PlaidSandboxItemTokenStore is the only boundary that may retain exchanged
// Item tokens. Implementations must use the qualified protected credential
// store; this candidate has no production composition for that capability.
type PlaidSandboxItemTokenStore interface {
	SavePlaidSandboxItemToken(context.Context, string, []byte) (uint64, error)
	LoadPlaidSandboxItemToken(context.Context, string) (finance.PlaidItemToken, error)
	DeletePlaidSandboxItemToken(context.Context, string) error
}

type PlaidSandboxClient struct {
	httpClient  *http.Client
	credentials PlaidSandboxCredentialSource
	tokens      PlaidSandboxItemTokenStore
}

type PlaidSandboxLinkTokenRequest struct {
	ClientUserID  string
	DaysRequested int
}

type PlaidSandboxLinkToken struct {
	Token     string    `json:"link_token"`
	ExpiresAt time.Time `json:"expiration"`
}

type PlaidSandboxLinkedItem struct {
	ItemID string `json:"item_id"`
}

type PlaidSandboxTransaction = finance.PlaidTransaction
type PlaidSandboxRemovedTransaction = finance.PlaidRemovedTransaction

type PlaidSandboxTransactionSyncPage struct {
	Added      []PlaidSandboxTransaction        `json:"added"`
	Modified   []PlaidSandboxTransaction        `json:"modified"`
	Removed    []PlaidSandboxRemovedTransaction `json:"removed"`
	NextCursor string                           `json:"next_cursor"`
	HasMore    bool                             `json:"has_more"`
	RequestID  string                           `json:"request_id"`
}

type plaidSandboxSecret []byte

func (secret *plaidSandboxSecret) UnmarshalJSON(data []byte) error {
	if len(data) < 2 || data[0] != '"' || data[len(data)-1] != '"' || bytes.IndexByte(data[1:len(data)-1], '\\') >= 0 {
		return ErrPlaidSandboxResponse
	}
	value := data[1 : len(data)-1]
	if len(value) == 0 || !plaidSandboxOpaqueID.Match(value) || !bytes.HasPrefix(value, []byte("access-sandbox-")) {
		return ErrPlaidSandboxResponse
	}
	clear(*secret)
	*secret = append((*secret)[:0], value...)
	return nil
}

func (secret plaidSandboxSecret) clear() {
	clear(secret)
}

// NewPlaidSandboxClient fixes the provider origin to Plaid Sandbox. The
// supplied HTTP client is an execution-plane dependency; normal product
// composition remains unavailable until protected credentials and owner
// isolation qualify.
func NewPlaidSandboxClient(httpClient *http.Client, credentials PlaidSandboxCredentialSource, tokens PlaidSandboxItemTokenStore) (*PlaidSandboxClient, error) {
	if httpClient == nil || credentials == nil || tokens == nil {
		return nil, ErrPlaidSandboxUnavailable
	}
	return &PlaidSandboxClient{httpClient: httpClient, credentials: credentials, tokens: tokens}, nil
}

func (client *PlaidSandboxClient) CreateLinkToken(ctx context.Context, input PlaidSandboxLinkTokenRequest) (PlaidSandboxLinkToken, error) {
	if client == nil || ctx == nil || !plaidSandboxClientUserID.MatchString(input.ClientUserID) ||
		input.DaysRequested < 1 || input.DaysRequested > 730 {
		return PlaidSandboxLinkToken{}, ErrPlaidSandboxInput
	}
	requestBody := struct {
		ClientName   string   `json:"client_name"`
		CountryCodes []string `json:"country_codes"`
		Language     string   `json:"language"`
		Products     []string `json:"products"`
		User         struct {
			ClientUserID string `json:"client_user_id"`
		} `json:"user"`
		Transactions struct {
			DaysRequested int `json:"days_requested"`
		} `json:"transactions"`
	}{
		ClientName: "BHG", CountryCodes: []string{"US"}, Language: "en",
		Products: []string{plaidSandboxTransactions},
	}
	requestBody.User.ClientUserID = input.ClientUserID
	requestBody.Transactions.DaysRequested = input.DaysRequested
	encoded, err := json.Marshal(requestBody)
	if err != nil {
		return PlaidSandboxLinkToken{}, ErrPlaidSandboxInput
	}
	defer func() { clear(encoded) }()
	if err := client.addPlaidCredentials(ctx, &encoded); err != nil {
		return PlaidSandboxLinkToken{}, err
	}
	response, err := client.postJSON(ctx, "/link/token/create", encoded)
	if err != nil {
		return PlaidSandboxLinkToken{}, err
	}
	defer clear(response)
	var result struct {
		LinkToken  string    `json:"link_token"`
		Expiration time.Time `json:"expiration"`
	}
	if json.Unmarshal(response, &result) != nil || !strings.HasPrefix(result.LinkToken, "link-sandbox-") || result.Expiration.IsZero() {
		return PlaidSandboxLinkToken{}, ErrPlaidSandboxResponse
	}
	return PlaidSandboxLinkToken{Token: result.LinkToken, ExpiresAt: result.Expiration.UTC()}, nil
}

// CreateSandboxPublicToken creates a synthetic Sandbox Item for an exact
// institution/product combination, bypassing interactive Link. It is useful
// for conformance tests only; it does not verify that an institution is
// available to this BHG application or user.
func (client *PlaidSandboxClient) CreateSandboxPublicToken(ctx context.Context, institutionID string) (string, error) {
	if client == nil || ctx == nil || !plaidSandboxOpaqueID.MatchString(institutionID) {
		return "", ErrPlaidSandboxInput
	}
	body, err := json.Marshal(struct {
		InstitutionID   string   `json:"institution_id"`
		InitialProducts []string `json:"initial_products"`
	}{InstitutionID: institutionID, InitialProducts: []string{plaidSandboxTransactions}})
	if err != nil {
		return "", ErrPlaidSandboxInput
	}
	defer func() { clear(body) }()
	if err := client.addPlaidCredentials(ctx, &body); err != nil {
		return "", err
	}
	response, err := client.postJSON(ctx, "/sandbox/public_token/create", body)
	if err != nil {
		return "", err
	}
	defer clear(response)
	var result struct {
		PublicToken string `json:"public_token"`
	}
	if json.Unmarshal(response, &result) != nil || !strings.HasPrefix(result.PublicToken, "public-sandbox-") || len(result.PublicToken) > 512 {
		return "", ErrPlaidSandboxResponse
	}
	return result.PublicToken, nil
}

// ExchangePublicToken sends the short-lived public token to Plaid Sandbox and
// stores the resulting access token directly in the injected protected token
// store. The token is never returned to the caller or browser.
func (client *PlaidSandboxClient) ExchangePublicToken(ctx context.Context, publicToken string) (PlaidSandboxLinkedItem, error) {
	if client == nil || ctx == nil || !strings.HasPrefix(publicToken, "public-sandbox-") || len(publicToken) > 512 {
		return PlaidSandboxLinkedItem{}, ErrPlaidSandboxInput
	}
	requestBody, err := json.Marshal(struct {
		PublicToken string `json:"public_token"`
	}{PublicToken: publicToken})
	if err != nil {
		return PlaidSandboxLinkedItem{}, ErrPlaidSandboxInput
	}
	defer func() { clear(requestBody) }()
	if err := client.addPlaidCredentials(ctx, &requestBody); err != nil {
		return PlaidSandboxLinkedItem{}, err
	}
	response, err := client.postJSON(ctx, "/item/public_token/exchange", requestBody)
	if err != nil {
		return PlaidSandboxLinkedItem{}, err
	}
	defer clear(response)
	var result struct {
		ItemID      string             `json:"item_id"`
		AccessToken plaidSandboxSecret `json:"access_token"`
	}
	defer result.AccessToken.clear()
	if json.Unmarshal(response, &result) != nil || !finance.ValidPlaidItemID(result.ItemID) || len(result.AccessToken) == 0 {
		return PlaidSandboxLinkedItem{}, ErrPlaidSandboxResponse
	}
	if _, err := client.tokens.SavePlaidSandboxItemToken(ctx, result.ItemID, result.AccessToken); err != nil {
		return PlaidSandboxLinkedItem{}, ErrPlaidSandboxUnavailable
	}
	return PlaidSandboxLinkedItem{ItemID: result.ItemID}, nil
}

// SyncTransactionsPage reads one bounded page. A higher-level storage
// transaction must collect all pages from the original cursor before applying
// any changes or advancing the durable cursor.
func (client *PlaidSandboxClient) SyncTransactionsPage(ctx context.Context, itemID, cursor string) (PlaidSandboxTransactionSyncPage, error) {
	if len(cursor) > 4096 {
		return PlaidSandboxTransactionSyncPage{}, ErrPlaidSandboxInput
	}
	lease, err := client.captureItemToken(ctx, itemID)
	if err != nil {
		return PlaidSandboxTransactionSyncPage{}, err
	}
	defer clear(lease.value)
	return client.syncTransactionsPageWithLease(ctx, lease, cursor)
}

type plaidSandboxItemTokenLease struct {
	itemID     string
	generation uint64
	value      []byte
}

func (client *PlaidSandboxClient) captureItemToken(ctx context.Context, itemID string) (plaidSandboxItemTokenLease, error) {
	if client == nil || ctx == nil || !plaidSandboxOpaqueID.MatchString(itemID) {
		return plaidSandboxItemTokenLease{}, ErrPlaidSandboxInput
	}
	token, err := client.tokens.LoadPlaidSandboxItemToken(ctx, itemID)
	if err != nil || token.ItemID != itemID || token.Generation == 0 || !plaidSandboxAccessToken.Match(token.Value) {
		clear(token.Value)
		return plaidSandboxItemTokenLease{}, ErrPlaidSandboxUnavailable
	}
	return plaidSandboxItemTokenLease{itemID: itemID, generation: token.Generation, value: token.Value}, nil
}

func (client *PlaidSandboxClient) syncTransactionsPageWithLease(ctx context.Context, lease plaidSandboxItemTokenLease, cursor string) (PlaidSandboxTransactionSyncPage, error) {
	if client == nil || ctx == nil || lease.itemID == "" || lease.generation == 0 ||
		!plaidSandboxOpaqueID.MatchString(lease.itemID) || !plaidSandboxAccessToken.Match(lease.value) || len(cursor) > 4096 {
		return PlaidSandboxTransactionSyncPage{}, ErrPlaidSandboxInput
	}
	if err := client.validateItemTokenLease(ctx, lease); err != nil {
		return PlaidSandboxTransactionSyncPage{}, err
	}
	requestBody, err := marshalPlaidSandboxSyncRequest(lease.value, cursor)
	if err != nil {
		return PlaidSandboxTransactionSyncPage{}, ErrPlaidSandboxInput
	}
	defer clear(requestBody)
	if err := client.addPlaidCredentials(ctx, &requestBody); err != nil {
		return PlaidSandboxTransactionSyncPage{}, err
	}
	response, err := client.postJSON(ctx, "/transactions/sync", requestBody)
	if err != nil {
		return PlaidSandboxTransactionSyncPage{}, err
	}
	defer clear(response)
	var result PlaidSandboxTransactionSyncPage
	if json.Unmarshal(response, &result) != nil || !validPlaidSandboxSyncPage(result) {
		return PlaidSandboxTransactionSyncPage{}, ErrPlaidSandboxResponse
	}
	return result, nil
}

func (client *PlaidSandboxClient) validateItemTokenLease(ctx context.Context, lease plaidSandboxItemTokenLease) error {
	current, err := client.tokens.LoadPlaidSandboxItemToken(ctx, lease.itemID)
	defer clear(current.Value)
	if err != nil || current.ItemID != lease.itemID || current.Generation != lease.generation || !bytes.Equal(current.Value, lease.value) {
		return ErrPlaidSandboxTokenChanged
	}
	return nil
}

func marshalPlaidSandboxSyncRequest(accessToken []byte, cursor string) ([]byte, error) {
	cursorJSON, err := json.Marshal(cursor)
	if err != nil {
		return nil, ErrPlaidSandboxInput
	}
	defer clear(cursorJSON)
	body := make([]byte, 0, len(accessToken)+len(cursorJSON)+64)
	body = append(body, `{"access_token":"`...)
	body = append(body, accessToken...)
	body = append(body, `","cursor":`...)
	body = append(body, cursorJSON...)
	body = append(body, `,"count":`...)
	body = strconv.AppendInt(body, plaidSandboxSyncPageSize, 10)
	body = append(body, '}')
	return body, nil
}

func (client *PlaidSandboxClient) addPlaidCredentials(ctx context.Context, body *[]byte) error {
	credentials, err := client.credentials.LoadPlaidSandboxCredentials(ctx)
	if err != nil || !validPlaidSandboxCredential(credentials.ClientID, 256) || !validPlaidSandboxCredential(credentials.Secret, 512) {
		clear(credentials.ClientID)
		clear(credentials.Secret)
		return ErrPlaidSandboxUnavailable
	}
	defer clear(credentials.ClientID)
	defer clear(credentials.Secret)
	if body == nil || len(*body) < 2 || (*body)[0] != '{' || (*body)[len(*body)-1] != '}' || !json.Valid(*body) {
		return ErrPlaidSandboxInput
	}
	encoded := make([]byte, 0, len(*body)+len(credentials.ClientID)+len(credentials.Secret)+40)
	encoded = append(encoded, `{"client_id":`...)
	encoded = appendPlaidJSONString(encoded, credentials.ClientID)
	encoded = append(encoded, `,"secret":`...)
	encoded = appendPlaidJSONString(encoded, credentials.Secret)
	if len(*body) > 2 {
		encoded = append(encoded, ',')
	}
	encoded = append(encoded, (*body)[1:]...)
	clear(*body)
	*body = encoded
	return nil
}

func validPlaidSandboxCredential(value []byte, maximum int) bool {
	if len(value) == 0 || len(value) > maximum {
		return false
	}
	for _, character := range value {
		if character < 0x21 || character > 0x7e {
			return false
		}
	}
	return true
}

func appendPlaidJSONString(destination, value []byte) []byte {
	destination = append(destination, '"')
	for _, character := range value {
		if character == '"' || character == '\\' {
			destination = append(destination, '\\')
		}
		destination = append(destination, character)
	}
	return append(destination, '"')
}

func (client *PlaidSandboxClient) postJSON(ctx context.Context, path string, body []byte) ([]byte, error) {
	requestContext, cancel := context.WithTimeout(ctx, plaidSandboxRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, http.MethodPost, plaidSandboxOrigin+path, bytes.NewReader(body))
	if err != nil {
		return nil, ErrPlaidSandboxInput
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	clientCopy := *client.httpClient
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := clientCopy.Do(request)
	if err != nil {
		return nil, ErrPlaidSandboxUnavailable
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, plaidSandboxResponseLimit+1))
	if err != nil || len(responseBody) > plaidSandboxResponseLimit {
		clear(responseBody)
		return nil, ErrPlaidSandboxUnavailable
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		var providerError struct {
			ErrorCode string `json:"error_code"`
		}
		_ = json.Unmarshal(responseBody, &providerError)
		clear(responseBody)
		if providerError.ErrorCode == "TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION" {
			return nil, ErrPlaidSandboxMutation
		}
		return nil, fmt.Errorf("%w: HTTP %d", ErrPlaidSandboxUnavailable, response.StatusCode)
	}
	return responseBody, nil
}

func validPlaidSandboxSyncPage(page PlaidSandboxTransactionSyncPage) bool {
	if len(page.NextCursor) > 4096 || len(page.RequestID) > 128 ||
		len(page.Added)+len(page.Modified)+len(page.Removed) > plaidSandboxSyncPageSize {
		return false
	}
	for _, transaction := range append(append([]PlaidSandboxTransaction(nil), page.Added...), page.Modified...) {
		if !plaidSandboxOpaqueID.MatchString(transaction.AccountID) || !plaidSandboxOpaqueID.MatchString(transaction.TransactionID) ||
			!plaidSandboxAmount.MatchString(string(transaction.Amount)) || !plaidSandboxCurrency.MatchString(transaction.CurrencyCode) ||
			!isPlaidSandboxDate(transaction.Date) || (transaction.AuthorizedDate != "" && !isPlaidSandboxDate(transaction.AuthorizedDate)) ||
			len(transaction.Name) > 500 || len(transaction.MerchantName) > 500 || len(transaction.CurrencyCode) > 3 ||
			(transaction.PendingTransactionID != "" && !plaidSandboxOpaqueID.MatchString(transaction.PendingTransactionID)) {
			return false
		}
	}
	for _, removed := range page.Removed {
		if !plaidSandboxOpaqueID.MatchString(removed.TransactionID) {
			return false
		}
	}
	return true
}

func isPlaidSandboxDate(value string) bool {
	if len(value) != len("2006-01-02") {
		return false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}
