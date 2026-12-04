package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	paypalSandboxBaseURL     = "https://api-m.sandbox.paypal.com"
	paypalResponseLimit      = 1 << 20
	paypalTokenPath          = "/v1/oauth2/token"
	paypalIdentityPath       = "/v1/identity/openidconnect/userinfo"
	paypalInvoicesPath       = "/v2/invoicing/invoices"
	paypalSearchInvoicesPath = "/v2/invoicing/search-invoices"
	paypalInvoiceLegacy      = "https://uri.paypal.com/services/invoicing"
	paypalInvoiceRead        = "https://uri.paypal.com/services/invoicing/invoices/read"
	paypalInvoiceReadWrite   = "https://uri.paypal.com/services/invoicing/invoices/readwrite"
	paypalAccountAttributes  = "https://uri.paypal.com/services/paypalattributes"
)

var (
	ErrPayPalNotConfigured              = errors.New("PayPal sandbox credentials are not configured")
	ErrPayPalSandboxOnly                = errors.New("only the PayPal sandbox is available in this build")
	ErrPayPalOutcomeUnknown             = errors.New("PayPal draft creation outcome is unknown")
	ErrPayPalReadbackMismatch           = errors.New("PayPal invoice readback does not match the approved draft")
	ErrPayPalReconciliationReview       = errors.New("PayPal invoice search requires owner review")
	ErrPayPalOperationNotAllowed        = errors.New("PayPal operation is not allowed by this adapter")
	ErrPayPalPermissionMissing          = errors.New("PayPal sandbox app lacks required invoice permission")
	ErrPayPalScopeCheckNotFound         = errors.New("no PayPal Sandbox scope check exists for the current app credentials")
	ErrPayPalAccountIdentityNotFound    = errors.New("no PayPal Sandbox account identity check exists for the current app credentials")
	ErrPayPalIdentityNotConfigured      = errors.New("PayPal Sandbox identity checking is not configured")
	ErrPayPalIdentityState              = errors.New("PayPal Sandbox identity response is invalid or expired")
	ErrPayPalIdentityAttributes         = errors.New("PayPal Sandbox did not return the requested account identity attributes")
	ErrPayPalLocalIsolationNotQualified = errors.New("same-user process isolation is not qualified for external PayPal calls")
	ErrInvalidPayPalDraft               = errors.New("invalid PayPal invoice draft")
	ErrInvalidPayPalEnv                 = errors.New("PayPal sandbox configuration file is invalid")
	ErrPayPalUnavailable                = errors.New("PayPal sandbox request failed")

	operationIDPattern            = regexp.MustCompile(`^op_[a-f0-9]{32}$`)
	paypalInvoiceReadProbePattern = regexp.MustCompile(`^BHGQ-[a-f0-9]{20}$`)
	providerIDPattern             = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// paypalClient is private to the execution package so provider credentials and
// transport stay inside the only plane allowed to call external write APIs.
type paypalClient struct {
	clientID              string
	clientSecret          string
	baseURL               string
	httpClient            *http.Client
	allowExternalRequests bool
	credentialProvider    PayPalSandboxCredentialProvider
	credentialOwnerID     string
	credentialFingerprint string
	redirectURI           string

	tokenMu     sync.Mutex
	accessToken string
	accessScope string
	tokenExpiry time.Time
}

type paypalDraftInput struct {
	OperationID          string
	InvoiceNumber        string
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
	Items                []paypalDraftItem
}

type paypalDraftItem struct {
	Name            string
	Description     string
	Quantity        int64
	UnitAmountMinor int64
}

type paypalInvoice struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail struct {
		InvoiceNumber string `json:"invoice_number"`
		CurrencyCode  string `json:"currency_code"`
		InvoiceDate   string `json:"invoice_date"`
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
	Amount struct {
		CurrencyCode string `json:"currency_code"`
		Value        string `json:"value"`
	} `json:"amount"`
}

type paypalMoney struct {
	CurrencyCode string `json:"currency_code"`
	Value        string `json:"value"`
}

type paypalInvoiceSearchCriteria struct {
	InvoiceNumber  string
	RecipientEmail string
	CurrencyCode   string
	TotalAmount    string
}

type paypalInvoiceSearchBody struct {
	InvoiceNumber    string            `json:"invoice_number"`
	RecipientEmail   string            `json:"recipient_email"`
	CurrencyCode     string            `json:"currency_code"`
	TotalAmountRange paypalAmountRange `json:"total_amount_range"`
}

type paypalAmountRange struct {
	LowerAmount paypalMoney `json:"lower_amount"`
	UpperAmount paypalMoney `json:"upper_amount"`
}

type paypalInvoiceSearchResponse struct {
	TotalItems     int                       `json:"total_items"`
	TotalPages     int                       `json:"total_pages"`
	Items          []paypalInvoiceSearchItem `json:"items"`
	ResponseSHA256 string                    `json:"-"`
}

type paypalInvoiceSearchItem struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail struct {
		InvoiceNumber string `json:"invoice_number"`
	} `json:"detail"`
}

type paypalTokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int64  `json:"expires_in"`
	Scope       string `json:"scope"`
}

type paypalErrorResponse struct {
	DebugID string `json:"debug_id"`
}

type paypalRequestError struct {
	operation      string
	statusCode     int
	debugID        string
	outcomeUnknown bool
	retryableRead  bool
}

func (e *paypalRequestError) Error() string {
	if e.outcomeUnknown {
		return fmt.Sprintf("PayPal %s outcome is unknown", e.operation)
	}
	if e.statusCode != 0 {
		return fmt.Sprintf("PayPal %s returned HTTP %d", e.operation, e.statusCode)
	}
	return fmt.Sprintf("PayPal %s request failed", e.operation)
}

func (e *paypalRequestError) Is(target error) bool {
	return target == ErrPayPalOutcomeUnknown && e.outcomeUnknown
}

// newPayPalSandboxFromEnvironmentWithRedirect keeps unpackaged development
// builds from reading .env or inherited PayPal credentials. A future qualified
// execution broker must provide credentials through its package-private store.
func newPayPalSandboxFromEnvironment() (*paypalClient, error) {
	client, _, err := newPayPalSandboxFromEnvironmentWithRedirect()
	return client, err
}

func newPayPalSandboxFromEnvironmentWithRedirect() (*paypalClient, string, error) {
	return nil, "", ErrPayPalLocalIsolationNotQualified
}

func (c *paypalClient) createDraft(ctx context.Context, input paypalDraftInput) (paypalInvoice, error) {
	requestBody, invoiceNumber, err := marshalPayPalDraft(input)
	if err != nil {
		return paypalInvoice{}, err
	}
	payloadDigest := sha256.Sum256(requestBody)
	return c.createDraftPayload(ctx, frozenDraftDispatch{
		OperationID: input.OperationID, ProviderRequestID: input.OperationID, InvoiceNumber: invoiceNumber,
		Payload: requestBody, PayloadSHA256: hex.EncodeToString(payloadDigest[:]),
	})
}

func (c *paypalClient) createDraftPayload(ctx context.Context, draft frozenDraftDispatch) (paypalInvoice, error) {
	if !operationIDPattern.MatchString(draft.OperationID) || draft.ProviderRequestID != draft.OperationID ||
		draft.InvoiceNumber != "BHG-"+strings.TrimPrefix(draft.OperationID, "op_")[:20] {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	payloadDigest := sha256.Sum256(draft.Payload)
	if hex.EncodeToString(payloadDigest[:]) != draft.PayloadSHA256 || !isCanonicalFrozenPayPalDraft(draft) {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	responseBody, statusCode, err := c.call(ctx, http.MethodPost, paypalInvoicesPath, draft.Payload, draft.ProviderRequestID, http.StatusCreated)
	if err != nil {
		return paypalInvoice{}, err
	}
	var invoice paypalInvoice
	if err := json.Unmarshal(responseBody, &invoice); err != nil || !providerIDPattern.MatchString(invoice.ID) || invoice.Status != "DRAFT" || invoice.Detail.InvoiceNumber != draft.InvoiceNumber {
		return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
	}
	return invoice, nil
}

func (c *paypalClient) showInvoice(ctx context.Context, invoiceID string) (paypalInvoice, error) {
	if !providerIDPattern.MatchString(invoiceID) {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	path := paypalInvoicesPath + "/" + url.PathEscape(invoiceID)
	responseBody, _, err := c.call(ctx, http.MethodGet, path, nil, "", http.StatusOK)
	if err != nil {
		return paypalInvoice{}, err
	}
	var invoice paypalInvoice
	if err := json.Unmarshal(responseBody, &invoice); err != nil || invoice.ID != invoiceID {
		return paypalInvoice{}, ErrPayPalUnavailable
	}
	return invoice, nil
}

func (c *paypalClient) searchInvoices(ctx context.Context, criteria paypalInvoiceSearchCriteria) (paypalInvoiceSearchResponse, error) {
	if !validPayPalEmail(criteria.RecipientEmail) || len(criteria.InvoiceNumber) == 0 || len(criteria.InvoiceNumber) > 25 {
		return paypalInvoiceSearchResponse{}, ErrInvalidPayPalDraft
	}
	exponent, ok := paypalCurrencyExponent(criteria.CurrencyCode)
	if !ok {
		return paypalInvoiceSearchResponse{}, ErrInvalidPayPalDraft
	}
	if _, err := parseFixedMinorUnits(criteria.TotalAmount, exponent); err != nil {
		return paypalInvoiceSearchResponse{}, ErrInvalidPayPalDraft
	}
	amount := paypalMoney{CurrencyCode: criteria.CurrencyCode, Value: criteria.TotalAmount}
	body, err := json.Marshal(paypalInvoiceSearchBody{
		InvoiceNumber:  criteria.InvoiceNumber,
		RecipientEmail: criteria.RecipientEmail,
		CurrencyCode:   criteria.CurrencyCode,
		TotalAmountRange: paypalAmountRange{
			LowerAmount: amount,
			UpperAmount: amount,
		},
	})
	if err != nil {
		return paypalInvoiceSearchResponse{}, ErrInvalidPayPalDraft
	}
	query := url.Values{"page": {"1"}, "page_size": {"100"}, "total_required": {"true"}}
	path := paypalSearchInvoicesPath + "?" + query.Encode()
	responseBody, _, err := c.call(ctx, http.MethodPost, path, body, "", http.StatusOK)
	if err != nil {
		return paypalInvoiceSearchResponse{}, err
	}
	var response paypalInvoiceSearchResponse
	if err := json.Unmarshal(responseBody, &response); err != nil || response.TotalItems < 0 || response.TotalPages < 0 || len(response.Items) > 100 {
		return paypalInvoiceSearchResponse{}, ErrPayPalUnavailable
	}
	responseDigest := sha256.Sum256(responseBody)
	response.ResponseSHA256 = hex.EncodeToString(responseDigest[:])
	return response, nil
}

// probeInvoiceReadEndpoint checks the Sandbox search permission with one
// unpredictable synthetic invoice number. It keeps no invoice details and
// reports only whether the read endpoint responded and whether the probe
// number unexpectedly matched an existing invoice.
func (c *paypalClient) probeInvoiceReadEndpoint(ctx context.Context, invoiceNumber string) (bool, bool, error) {
	if !paypalInvoiceReadProbePattern.MatchString(invoiceNumber) {
		return false, false, ErrInvalidPayPalDraft
	}
	body, err := json.Marshal(struct {
		InvoiceNumber string `json:"invoice_number"`
	}{InvoiceNumber: invoiceNumber})
	if err != nil {
		return false, false, ErrPayPalUnavailable
	}
	query := url.Values{"page": {"1"}, "page_size": {"1"}, "total_required": {"true"}}
	responseBody, _, err := c.call(ctx, http.MethodPost, paypalSearchInvoicesPath+"?"+query.Encode(), body, "", http.StatusOK)
	if err != nil {
		var providerErr *paypalRequestError
		if errors.As(err, &providerErr) && providerErr.statusCode == http.StatusForbidden {
			return false, false, nil
		}
		return false, false, err
	}
	var response struct {
		TotalItems *int       `json:"total_items"`
		Items      []struct{} `json:"items"`
	}
	if err := json.Unmarshal(responseBody, &response); err != nil || response.TotalItems == nil ||
		*response.TotalItems < 0 || *response.TotalItems < len(response.Items) || len(response.Items) > 1 {
		return false, false, ErrPayPalUnavailable
	}
	return true, *response.TotalItems > 0, nil
}

func (c *paypalClient) call(ctx context.Context, method, path string, body []byte, requestID string, wantStatus int) ([]byte, int, error) {
	responseBody, statusCode, err := c.callWithResponse(ctx, method, path, body, requestID, wantStatus)
	if err != nil {
		return nil, statusCode, err
	}
	return responseBody, statusCode, nil
}

// callWithResponse is reserved for execution-plane qualification paths that
// must hash an unexpected provider response before discarding its body. The
// caller must never log or persist responseBody.
func (c *paypalClient) callWithResponse(ctx context.Context, method, path string, body []byte, requestID string, wantStatus int) ([]byte, int, error) {
	if err := c.requireExternalRequests(); err != nil {
		return nil, 0, err
	}
	if err := c.requirePayPalSandboxAPIOrigin(); err != nil {
		return nil, 0, err
	}
	routePath := path
	if queryStart := strings.IndexByte(routePath, '?'); queryStart >= 0 {
		routePath = routePath[:queryStart]
	}
	requiredScope, allowed := requiredPayPalScope(method, routePath)
	if !allowed {
		return nil, 0, ErrPayPalOperationNotAllowed
	}
	token, grantedScopes, err := c.bearerTokenWithScope(ctx)
	if err != nil {
		return nil, 0, err
	}
	if !hasPayPalScope(grantedScopes, requiredScope) {
		return nil, 0, ErrPayPalPermissionMissing
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, ErrPayPalUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	defer request.Header.Del("Authorization")
	token = ""
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if requestID != "" {
		request.Header.Set("PayPal-Request-Id", requestID)
		request.Header.Set("Prefer", "return=representation")
	}
	response, err := c.doPayPalRequest(request)
	if err != nil {
		if isPayPalDraftCreateRequest(method, routePath) {
			return nil, 0, &paypalRequestError{operation: "draft creation", outcomeUnknown: true}
		}
		if isPayPalReadOnlyRequest(method, routePath) {
			return nil, 0, &paypalRequestError{operation: requestOperation(method, routePath), retryableRead: true}
		}
		return nil, 0, ErrPayPalUnavailable
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, paypalResponseLimit+1))
	if err != nil || len(responseBody) > paypalResponseLimit {
		if isPayPalDraftCreateRequest(method, routePath) {
			return nil, response.StatusCode, &paypalRequestError{operation: "draft creation", statusCode: response.StatusCode, outcomeUnknown: true}
		}
		if err != nil && isPayPalReadOnlyRequest(method, routePath) {
			return nil, response.StatusCode, &paypalRequestError{operation: requestOperation(method, routePath), statusCode: response.StatusCode, retryableRead: true}
		}
		return nil, response.StatusCode, ErrPayPalUnavailable
	}
	if response.StatusCode != wantStatus {
		var providerError paypalErrorResponse
		_ = json.Unmarshal(responseBody, &providerError)
		unknown := isPayPalDraftCreateRequest(method, routePath) && (response.StatusCode >= http.StatusInternalServerError || response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest)
		return responseBody, response.StatusCode, &paypalRequestError{
			operation:      requestOperation(method, routePath),
			statusCode:     response.StatusCode,
			debugID:        providerError.DebugID,
			outcomeUnknown: unknown,
		}
	}
	return responseBody, response.StatusCode, nil
}

func (c *paypalClient) bearerToken(ctx context.Context) (string, error) {
	token, _, err := c.bearerTokenWithScope(ctx)
	return token, err
}

func (c *paypalClient) bearerTokenWithScope(ctx context.Context) (string, string, error) {
	if err := c.requireExternalRequests(); err != nil {
		return "", "", err
	}
	if err := c.requirePayPalSandboxAPIOrigin(); err != nil {
		return "", "", err
	}
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.accessToken != "" && time.Until(c.tokenExpiry) > 30*time.Second {
		return c.accessToken, c.accessScope, nil
	}
	credentials, err := c.loadCredentialMaterial(ctx)
	if err != nil {
		return "", "", err
	}
	defer credentials.clear()
	form := url.Values{"grant_type": {"client_credentials"}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+paypalTokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", ErrPayPalUnavailable
	}
	request.SetBasicAuth(string(credentials.clientID), string(credentials.clientSecret))
	defer request.Header.Del("Authorization")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := c.doPayPalRequest(request)
	if err != nil {
		return "", "", ErrPayPalUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", "", &paypalRequestError{operation: "sandbox OAuth", statusCode: response.StatusCode}
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, paypalResponseLimit+1))
	defer clear(responseBody)
	if err != nil || len(responseBody) > paypalResponseLimit {
		return "", "", ErrPayPalUnavailable
	}
	var result paypalTokenResponse
	if err := json.Unmarshal(responseBody, &result); err != nil || result.AccessToken == "" || result.ExpiresIn <= 0 {
		result.AccessToken = ""
		result.Scope = ""
		return "", "", ErrPayPalUnavailable
	}
	c.accessToken = result.AccessToken
	c.accessScope = result.Scope
	c.tokenExpiry = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
	result.AccessToken = ""
	result.Scope = ""
	return c.accessToken, c.accessScope, nil
}

func (c *paypalClient) requireExternalRequests() error {
	if c == nil || !c.allowExternalRequests {
		return ErrPayPalLocalIsolationNotQualified
	}
	return nil
}

func (c *paypalClient) requirePayPalSandboxAPIOrigin() error {
	if c == nil || !isAllowedPayPalBaseURL(c.baseURL) {
		return ErrPayPalSandboxOnly
	}
	return nil
}

// isAllowedPayPalBaseURL admits the exact PayPal Sandbox API origin. Literal
// loopback HTTP is reserved for in-process fake servers in tests; hostnames and
// other remote origins are never accepted.
func isAllowedPayPalBaseURL(baseURL string) bool {
	if baseURL == paypalSandboxBaseURL {
		return true
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.Path != "" ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
		return false
	}
	ip := net.ParseIP(parsed.Hostname())
	return ip != nil && ip.IsLoopback() && parsed.Port() != ""
}

// doPayPalRequest prevents a 3xx response from forwarding credentials or an
// invoice payload to a different origin. Callers classify the returned
// response status under their existing UNKNOWN/read-only error rules.
func (c *paypalClient) doPayPalRequest(request *http.Request) (*http.Response, error) {
	client := c.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	noRedirectClient := *client
	noRedirectClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return noRedirectClient.Do(request)
}

// isCanonicalFrozenPayPalDraft proves that the exact bytes bound by the
// ledger digest are the canonical draft payload for this operation ID and
// deterministic invoice number. Unknown fields, duplicate keys, and alternate
// serialization cannot smuggle extra provider behavior into the POST.
func isCanonicalFrozenPayPalDraft(draft frozenDraftDispatch) bool {
	var payload paypalDraftPayload
	if len(draft.Payload) == 0 || len(draft.Payload) > paypalResponseLimit ||
		strictjson.Decode(draft.Payload, &payload) != nil || len(payload.PrimaryRecipients) != 1 ||
		len(payload.Items) == 0 || len(payload.Items) > 100 {
		return false
	}
	exponent, ok := paypalCurrencyExponent(payload.Detail.CurrencyCode)
	if !ok {
		return false
	}
	items := make([]paypalDraftItem, 0, len(payload.Items))
	for _, item := range payload.Items {
		quantity, err := strconv.ParseInt(item.Quantity, 10, 64)
		if err != nil || quantity <= 0 || quantity > 10_000 {
			return false
		}
		unitAmountMinor, err := parseFixedMinorUnits(item.UnitAmount.Value, exponent)
		if err != nil || unitAmountMinor <= 0 {
			return false
		}
		items = append(items, paypalDraftItem{
			Name: item.Name, Description: item.Description, Quantity: quantity, UnitAmountMinor: unitAmountMinor,
		})
	}
	input := paypalDraftInput{
		OperationID: draft.OperationID, InvoiceDate: payload.Detail.InvoiceDate,
		CurrencyCode: payload.Detail.CurrencyCode, InvoicerGivenName: payload.Invoicer.Name.GivenName,
		InvoicerSurname: payload.Invoicer.Name.Surname, InvoicerBusinessName: payload.Invoicer.BusinessName,
		InvoicerEmail:      payload.Invoicer.EmailAddress,
		RecipientGivenName: payload.PrimaryRecipients[0].BillingInfo.Name.GivenName,
		RecipientSurname:   payload.PrimaryRecipients[0].BillingInfo.Name.Surname,
		RecipientEmail:     payload.PrimaryRecipients[0].BillingInfo.EmailAddress,
		Memo:               payload.Detail.Memo, Items: items,
	}
	canonicalPayload, invoiceNumber, err := marshalPayPalDraft(input)
	return err == nil && invoiceNumber == draft.InvoiceNumber && bytes.Equal(canonicalPayload, draft.Payload)
}

func requiredPayPalScope(method, path string) (string, bool) {
	if method == http.MethodPost && path == paypalInvoicesPath {
		return paypalInvoiceReadWrite, true
	}
	if method == http.MethodPost && path == paypalSearchInvoicesPath {
		return paypalInvoiceRead, true
	}
	if method == http.MethodGet && strings.HasPrefix(path, paypalInvoicesPath+"/") {
		invoiceID := strings.TrimPrefix(path, paypalInvoicesPath+"/")
		if providerIDPattern.MatchString(invoiceID) {
			return paypalInvoiceRead, true
		}
	}
	return "", false
}

func isPayPalDraftCreateRequest(method, path string) bool {
	return method == http.MethodPost && path == paypalInvoicesPath
}

func isPayPalReadOnlyRequest(method, path string) bool {
	if method == http.MethodPost && path == paypalSearchInvoicesPath {
		return true
	}
	if method != http.MethodGet || !strings.HasPrefix(path, paypalInvoicesPath+"/") {
		return false
	}
	return providerIDPattern.MatchString(strings.TrimPrefix(path, paypalInvoicesPath+"/"))
}

func hasPayPalScope(grantedScopes, requiredScope string) bool {
	for _, granted := range strings.Fields(grantedScopes) {
		if granted == requiredScope {
			return true
		}
		if granted == paypalInvoiceLegacy {
			return requiredScope == paypalInvoiceRead || requiredScope == paypalInvoiceReadWrite
		}
		if requiredScope == paypalInvoiceRead && granted == paypalInvoiceReadWrite {
			return true
		}
	}
	return false
}

func marshalPayPalDraft(input paypalDraftInput) ([]byte, string, error) {
	if !operationIDPattern.MatchString(input.OperationID) {
		return nil, "", ErrInvalidPayPalDraft
	}
	exponent, ok := paypalCurrencyExponent(input.CurrencyCode)
	if !ok || input.InvoiceDate == "" {
		return nil, "", ErrInvalidPayPalDraft
	}
	if _, err := time.Parse("2006-01-02", input.InvoiceDate); err != nil {
		return nil, "", ErrInvalidPayPalDraft
	}
	if !validPayPalEmail(input.InvoicerEmail) || !validPayPalEmail(input.RecipientEmail) {
		return nil, "", ErrInvalidPayPalDraft
	}
	for _, value := range []struct {
		text string
		max  int
	}{
		{input.InvoicerGivenName, 140},
		{input.InvoicerSurname, 140},
		{input.InvoicerBusinessName, 300},
		{input.RecipientGivenName, 140},
		{input.RecipientSurname, 140},
		{input.Memo, 500},
	} {
		if !validPayPalText(value.text, value.max) {
			return nil, "", ErrInvalidPayPalDraft
		}
	}
	if strings.TrimSpace(input.InvoicerBusinessName) == "" || strings.TrimSpace(input.InvoicerGivenName) == "" || strings.TrimSpace(input.InvoicerSurname) == "" || strings.TrimSpace(input.RecipientGivenName) == "" || strings.TrimSpace(input.RecipientSurname) == "" {
		return nil, "", ErrInvalidPayPalDraft
	}
	if len(input.Items) == 0 || len(input.Items) > 100 {
		return nil, "", ErrInvalidPayPalDraft
	}
	items := make([]map[string]any, 0, len(input.Items))
	var totalMinor int64
	for _, item := range input.Items {
		if !validPayPalText(item.Name, 200) || strings.TrimSpace(item.Name) == "" || !validPayPalText(item.Description, 1000) || item.Quantity <= 0 || item.Quantity > 10_000 || item.UnitAmountMinor <= 0 || item.UnitAmountMinor > math.MaxInt64/item.Quantity {
			return nil, "", ErrInvalidPayPalDraft
		}
		lineTotal := item.UnitAmountMinor * item.Quantity
		if lineTotal > math.MaxInt64-totalMinor {
			return nil, "", ErrInvalidPayPalDraft
		}
		totalMinor += lineTotal
		unitValue, err := formatMinorUnits(item.UnitAmountMinor, exponent)
		if err != nil {
			return nil, "", ErrInvalidPayPalDraft
		}
		itemPayload := map[string]any{
			"name":            strings.TrimSpace(item.Name),
			"quantity":        fmt.Sprintf("%d", item.Quantity),
			"unit_amount":     map[string]string{"currency_code": input.CurrencyCode, "value": unitValue},
			"unit_of_measure": "QUANTITY",
		}
		if strings.TrimSpace(item.Description) != "" {
			itemPayload["description"] = strings.TrimSpace(item.Description)
		}
		items = append(items, itemPayload)
	}
	if totalMinor <= 0 {
		return nil, "", ErrInvalidPayPalDraft
	}
	invoiceNumber := "BHG-" + strings.TrimPrefix(input.OperationID, "op_")[:20]
	if input.InvoiceNumber != "" {
		if !paypalQualificationInvoiceNumberPattern.MatchString(input.InvoiceNumber) {
			return nil, "", ErrInvalidPayPalDraft
		}
		invoiceNumber = input.InvoiceNumber
	}
	payload := map[string]any{
		"detail": map[string]any{
			"invoice_number": invoiceNumber,
			"invoice_date":   input.InvoiceDate,
			"currency_code":  input.CurrencyCode,
			"payment_term":   map[string]string{"term_type": "DUE_ON_RECEIPT"},
		},
		"invoicer": map[string]any{
			"name": map[string]string{
				"given_name": strings.TrimSpace(input.InvoicerGivenName),
				"surname":    strings.TrimSpace(input.InvoicerSurname),
			},
			"email_address": strings.TrimSpace(input.InvoicerEmail),
			"business_name": strings.TrimSpace(input.InvoicerBusinessName),
		},
		"primary_recipients": []any{
			map[string]any{
				"billing_info": map[string]any{
					"name": map[string]string{
						"given_name": strings.TrimSpace(input.RecipientGivenName),
						"surname":    strings.TrimSpace(input.RecipientSurname),
					},
					"email_address": strings.TrimSpace(input.RecipientEmail),
				},
			},
		},
		"items": items,
	}
	if strings.TrimSpace(input.Memo) != "" {
		payload["detail"].(map[string]any)["memo"] = strings.TrimSpace(input.Memo)
	}
	requestBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "", ErrInvalidPayPalDraft
	}
	return requestBody, invoiceNumber, nil
}

func requestOperation(method, path string) string {
	if isPayPalDraftCreateRequest(method, path) {
		return "draft creation"
	}
	if method == http.MethodPost && path == paypalSearchInvoicesPath {
		return "invoice search"
	}
	return "invoice read"
}

func validPayPalEmail(value string) bool {
	value = strings.TrimSpace(value)
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value
}

func validPayPalText(value string, maxBytes int) bool {
	if !utf8.ValidString(value) || len(value) > maxBytes || strings.ContainsRune(value, '\x00') {
		return false
	}
	for _, char := range value {
		if char < 0x20 && char != '\n' && char != '\r' && char != '\t' {
			return false
		}
	}
	return true
}

func paypalCurrencyExponent(currencyCode string) (uint, bool) {
	exponents := map[string]uint{
		"AUD": 2, "BRL": 2, "CAD": 2, "CNY": 2, "CZK": 2, "DKK": 2,
		"EUR": 2, "HKD": 2, "HUF": 0, "ILS": 2, "JPY": 0, "MYR": 2,
		"MXN": 2, "TWD": 0, "NZD": 2, "NOK": 2, "PHP": 2, "PLN": 2,
		"GBP": 2, "SGD": 2, "SEK": 2, "CHF": 2, "THB": 2, "USD": 2,
	}
	exponent, ok := exponents[currencyCode]
	return exponent, ok
}

func formatMinorUnits(minor int64, exponent uint) (string, error) {
	if minor < 0 || exponent > 3 {
		return "", ErrInvalidPayPalDraft
	}
	if exponent == 0 {
		return fmt.Sprintf("%d", minor), nil
	}
	unit := int64(1)
	for range exponent {
		unit *= 10
	}
	return fmt.Sprintf("%d.%0*d", minor/unit, exponent, minor%unit), nil
}
