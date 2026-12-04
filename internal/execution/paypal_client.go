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
	ErrPayPalNotConfigured                = errors.New("PayPal sandbox credentials are not configured")
	ErrPayPalSandboxOnly                  = errors.New("only the PayPal sandbox is available in this build")
	ErrPayPalOutcomeUnknown               = errors.New("PayPal draft creation outcome is unknown")
	ErrPayPalReadbackMismatch             = errors.New("PayPal invoice readback does not match the approved draft")
	ErrPayPalReconciliationReview         = errors.New("PayPal invoice search requires owner review")
	ErrPayPalOperationNotAllowed          = errors.New("PayPal operation is not allowed by this adapter")
	ErrPayPalPermissionMissing            = errors.New("PayPal sandbox app lacks required invoice permission")
	ErrPayPalScopeCheckNotFound           = errors.New("no PayPal Sandbox scope check exists for the current app credentials")
	ErrPayPalAccountIdentityNotFound      = errors.New("no PayPal Sandbox account identity check exists for the current app credentials")
	ErrPayPalIdentityNotConfigured        = errors.New("PayPal Sandbox identity checking is not configured")
	ErrPayPalIdentityState                = errors.New("PayPal Sandbox identity response is invalid or expired")
	ErrPayPalIdentityAttributes           = errors.New("PayPal Sandbox did not return the requested account identity attributes")
	ErrPayPalLocalIsolationNotQualified   = errors.New("same-user process isolation is not qualified for external PayPal calls")
	ErrPayPalQualificationEvidenceBlocked = errors.New("PayPal Sandbox qualification evidence is missing, stale, unknown, or mismatched")
	ErrInvalidPayPalDraft                 = errors.New("invalid PayPal invoice draft")
	ErrInvalidPayPalEnv                   = errors.New("PayPal sandbox configuration file is invalid")
	ErrPayPalUnavailable                  = errors.New("PayPal sandbox request failed")

	operationIDPattern            = regexp.MustCompile(`^op_[a-f0-9]{32}$`)
	dispatchDecisionIDPattern     = regexp.MustCompile(`^dec_[a-f0-9]{32}$`)
	dispatchAttemptIDPattern      = regexp.MustCompile(`^att_[a-f0-9]{32}$`)
	paypalInvoiceReadProbePattern = regexp.MustCompile(`^BHGQ-[a-f0-9]{20}$`)
	providerIDPattern             = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type paypalQualificationEvidenceAssessor interface {
	AssessLatestEvidence(context.Context) PayPalQualificationEvidenceAssessment
}

type paypalDraftQualificationEvidenceChecker interface {
	checkDraftQualificationEvidence(context.Context, string, string, string) error
}

// paypalClient is private to the execution package so provider credentials and
// transport stay inside the only plane allowed to call external write APIs.
type paypalClient struct {
	clientID              string
	clientSecret          string
	baseURL               string
	httpClient            *http.Client
	allowExternalRequests bool
	// testOnlyProviderTransport is set only by source tests using an explicit
	// loopback fake. Production constructors never set it; it cannot authorize
	// calls to the PayPal Sandbox origin.
	testOnlyProviderTransport        bool
	credentialProvider               PayPalSandboxCredentialProvider
	credentialOwnerID                string
	credentialFingerprint            string
	redirectURI                      string
	requireQualificationEvidence     bool
	qualificationEvidence            paypalQualificationEvidenceAssessor
	requireProviderPermissionRecheck bool
	providerPermissionRecheck        func(context.Context, frozenDraftDispatch) error

	tokenMu                sync.Mutex
	accessToken            string
	accessScope            string
	accessAppIDFingerprint string
	tokenExpiry            time.Time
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

	// A Create response containing only a self link proves only that PayPal
	// returned an invoice identifier. The durable ledger records this response
	// as UNKNOWN until the exact invoice GET supplies the verified fields.
	createResponseLinkOnly bool
	createResponseDigest   [sha256.Size]byte
}

type paypalCreateLink struct {
	Href   string `json:"href"`
	Rel    string `json:"rel"`
	Method string `json:"method"`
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
	AppID       string `json:"app_id"`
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

// checkDraftQualificationEvidence permits a retained Sandbox observation only
// for the exact operation and frozen payload that the observation describes.
func (c *paypalClient) checkDraftQualificationEvidence(ctx context.Context, expectedAccountReference, operationID, payloadSHA256 string) error {
	if c == nil {
		return ErrPayPalQualificationEvidenceBlocked
	}
	if !c.requireQualificationEvidence {
		return nil
	}
	if c.qualificationEvidence == nil {
		return ErrPayPalQualificationEvidenceBlocked
	}
	assessment := c.qualificationEvidence.AssessLatestEvidence(ctx)
	if assessment.Status != paypalQualificationEvidenceCandidate ||
		assessment.AccountReference != expectedAccountReference || !isPayPalAccountReference(assessment.AccountReference) ||
		!operationIDPattern.MatchString(operationID) || assessment.OperationID != operationID ||
		!isSHA256Hex(payloadSHA256) || assessment.PayloadSHA256 != payloadSHA256 {
		if assessment.Status == paypalQualificationEvidenceCandidate {
			return fmt.Errorf("%w: the Sandbox observation is bound to a different operation or payload; it cannot authorize a later draft", ErrPayPalQualificationEvidenceBlocked)
		}
		return fmt.Errorf("%w: %s", ErrPayPalQualificationEvidenceBlocked, assessment.Reason)
	}
	return nil
}

func (c *paypalClient) createDraftPayload(ctx context.Context, draft frozenDraftDispatch) (paypalInvoice, error) {
	if !dispatchDecisionIDPattern.MatchString(draft.DecisionID) ||
		!dispatchAttemptIDPattern.MatchString(draft.AttemptID) || !isPayPalAccountReference(draft.AccountReference) {
		return paypalInvoice{}, ErrDraftNotReady
	}
	if !operationIDPattern.MatchString(draft.OperationID) || draft.ProviderRequestID != draft.OperationID ||
		draft.InvoiceNumber != "BHG-"+strings.TrimPrefix(draft.OperationID, "op_")[:20] {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	payloadDigest := sha256.Sum256(draft.Payload)
	if hex.EncodeToString(payloadDigest[:]) != draft.PayloadSHA256 || !isCanonicalFrozenPayPalDraft(draft) {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	if err := c.checkDraftQualificationEvidence(ctx, draft.AccountReference, draft.OperationID, draft.PayloadSHA256); err != nil {
		return paypalInvoice{}, err
	}
	if c.requireProviderPermissionRecheck {
		if c.providerPermissionRecheck == nil {
			return paypalInvoice{}, ErrPayPalQualificationEvidenceBlocked
		}
		if err := c.providerPermissionRecheck(ctx, draft); err != nil {
			return paypalInvoice{}, fmt.Errorf("final provider-permission recheck: %w", ErrPayPalQualificationEvidenceBlocked)
		}
	}
	responseBody, statusCode, err := c.call(ctx, http.MethodPost, paypalInvoicesPath, draft.Payload, draft.ProviderRequestID, http.StatusCreated)
	if err != nil {
		return paypalInvoice{}, err
	}
	if strictjson.Validate(responseBody) != nil {
		return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
	}
	var responseFields map[string]json.RawMessage
	if err := json.Unmarshal(responseBody, &responseFields); err != nil || responseFields == nil || hasPayPalCreateKeyAlias(responseFields) {
		return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
	}
	var invoice paypalInvoice
	if err := json.Unmarshal(responseBody, &invoice); err != nil {
		return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
	}
	if hasPayPalCreateTopLevelLink(responseFields) {
		providerID, ok := payPalInvoiceIDFromTopLevelCreateLink(responseFields)
		if !ok {
			return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
		}
		return linkOnlyPayPalInvoice(providerID, responseBody), nil
	}
	if responseID, exists := responseFields["id"]; exists {
		var providerID string
		if json.Unmarshal(responseID, &providerID) != nil || !providerIDPattern.MatchString(providerID) ||
			invoice.Status != "DRAFT" || invoice.Detail.InvoiceNumber != draft.InvoiceNumber {
			return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
		}
		if linksBody, hasLinks := responseFields["links"]; hasLinks {
			linkedID, ok := payPalInvoiceIDFromLinksBody(linksBody)
			if !ok || linkedID != providerID {
				return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
			}
		}
		return invoice, nil
	}
	if (invoice.Status != "" && invoice.Status != "DRAFT") ||
		(invoice.Detail.InvoiceNumber != "" && invoice.Detail.InvoiceNumber != draft.InvoiceNumber) {
		return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
	}
	providerID, ok := payPalInvoiceIDFromCreateLinks(responseFields)
	if !ok {
		return paypalInvoice{}, &paypalRequestError{operation: "draft creation", statusCode: statusCode, outcomeUnknown: true}
	}
	return linkOnlyPayPalInvoice(providerID, responseBody), nil
}

func linkOnlyPayPalInvoice(providerID string, responseBody []byte) paypalInvoice {
	return paypalInvoice{
		ID:                     providerID,
		createResponseLinkOnly: true,
		createResponseDigest:   sha256.Sum256(responseBody),
	}
}

func hasPayPalCreateKeyAlias(fields map[string]json.RawMessage) bool {
	for field := range fields {
		for _, canonical := range []string{"id", "links", "href", "rel", "method", "status", "detail"} {
			if strings.EqualFold(field, canonical) && field != canonical {
				return true
			}
		}
	}
	return false
}

func hasPayPalCreateTopLevelLink(fields map[string]json.RawMessage) bool {
	_, hasHref := fields["href"]
	_, hasRel := fields["rel"]
	_, hasMethod := fields["method"]
	return hasHref || hasRel || hasMethod
}

func payPalInvoiceIDFromTopLevelCreateLink(fields map[string]json.RawMessage) (string, bool) {
	if len(fields) != 3 || fields["href"] == nil || fields["rel"] == nil || fields["method"] == nil {
		return "", false
	}
	var link paypalCreateLink
	if json.Unmarshal(fields["href"], &link.Href) != nil ||
		json.Unmarshal(fields["rel"], &link.Rel) != nil ||
		json.Unmarshal(fields["method"], &link.Method) != nil {
		return "", false
	}
	return payPalInvoiceIDFromCreateLink(link)
}

func payPalInvoiceIDFromCreateLinks(fields map[string]json.RawMessage) (string, bool) {
	linksBody, exists := fields["links"]
	if !exists {
		return "", false
	}
	for field := range fields {
		if field != "links" && field != "status" && field != "detail" {
			return "", false
		}
	}
	return payPalInvoiceIDFromLinksBody(linksBody)
}

func payPalInvoiceIDFromLinksBody(linksBody json.RawMessage) (string, bool) {
	var rawLinks []json.RawMessage
	if json.Unmarshal(linksBody, &rawLinks) != nil || rawLinks == nil {
		return "", false
	}
	var selfHref string
	selfLinkCount := 0
	for _, rawLink := range rawLinks {
		var linkFields map[string]json.RawMessage
		if json.Unmarshal(rawLink, &linkFields) != nil || linkFields == nil || hasPayPalCreateKeyAlias(linkFields) {
			return "", false
		}
		var link paypalCreateLink
		if json.Unmarshal(rawLink, &link) != nil {
			return "", false
		}
		if link.Rel != "self" {
			continue
		}
		selfLinkCount++
		if linkFields["href"] == nil || linkFields["rel"] == nil || linkFields["method"] == nil || link.Method != http.MethodGet {
			return "", false
		}
		selfHref = link.Href
	}
	if selfLinkCount != 1 {
		return "", false
	}
	return payPalInvoiceIDFromSelfHref(selfHref)
}

func payPalInvoiceIDFromCreateLink(link paypalCreateLink) (string, bool) {
	if link.Rel != "self" || link.Method != http.MethodGet {
		return "", false
	}
	return payPalInvoiceIDFromSelfHref(link.Href)
}

func payPalInvoiceIDFromSelfHref(href string) (string, bool) {
	parsed, err := url.Parse(href)
	if err != nil || parsed.Opaque != "" || parsed.User != nil ||
		!strings.EqualFold(parsed.Scheme, "https") ||
		!strings.EqualFold(parsed.Host, "api-m.sandbox.paypal.com") ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawFragment != "" ||
		strings.ContainsAny(href, "?#") {
		return "", false
	}
	if parsed.EscapedPath() != parsed.Path {
		return "", false
	}
	prefix := paypalInvoicesPath + "/"
	if !strings.HasPrefix(parsed.Path, prefix) {
		return "", false
	}
	providerID := strings.TrimPrefix(parsed.Path, prefix)
	if strings.Contains(providerID, "/") || !providerIDPattern.MatchString(providerID) {
		return "", false
	}
	return providerID, true
}

func (c *paypalClient) showInvoice(ctx context.Context, invoiceID string) (paypalInvoice, error) {
	invoice, _, err := c.showInvoiceWithStatus(ctx, invoiceID)
	return invoice, err
}

func (c *paypalClient) showInvoiceWithStatus(ctx context.Context, invoiceID string) (paypalInvoice, int, error) {
	if !providerIDPattern.MatchString(invoiceID) {
		return paypalInvoice{}, 0, ErrInvalidPayPalDraft
	}
	path := paypalInvoicesPath + "/" + url.PathEscape(invoiceID)
	responseBody, statusCode, err := c.call(ctx, http.MethodGet, path, nil, "", http.StatusOK)
	if err != nil {
		return paypalInvoice{}, statusCode, err
	}
	var invoice paypalInvoice
	if strictjson.Validate(responseBody) != nil || json.Unmarshal(responseBody, &invoice) != nil || invoice.ID != invoiceID {
		return paypalInvoice{}, statusCode, ErrPayPalUnavailable
	}
	return invoice, statusCode, nil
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
	if strictjson.Validate(responseBody) != nil || json.Unmarshal(responseBody, &response) != nil ||
		response.TotalItems < 0 || response.TotalPages < 0 || len(response.Items) > 100 {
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
	routePath := path
	if queryStart := strings.IndexByte(routePath, '?'); queryStart >= 0 {
		routePath = routePath[:queryStart]
	}
	if err := c.requireProtectedPayPalRequest(ctx, method, routePath); err != nil {
		return nil, 0, err
	}
	if err := c.requirePayPalSandboxAPIOrigin(); err != nil {
		return nil, 0, err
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
	if method == http.MethodPost && routePath == paypalInvoicesPath {
		if err := authorizePayPalOperationProofCreatePost(ctx, c, request, body, requestID); err != nil {
			return nil, 0, err
		}
	}
	if method == http.MethodGet && strings.HasPrefix(routePath, paypalInvoicesPath+"/") {
		if err := authorizePayPalOperationProofReadbackGet(ctx, c, request); err != nil {
			return nil, 0, err
		}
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
	token, scope, _, err := c.bearerTokenWithEvidence(ctx)
	return token, scope, err
}

func (c *paypalClient) bearerTokenWithEvidence(ctx context.Context) (string, string, string, error) {
	if err := c.requireProtectedPayPalTokenCapability(ctx); err != nil {
		return "", "", "", err
	}
	if err := c.requirePayPalSandboxAPIOrigin(); err != nil {
		return "", "", "", err
	}
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.accessToken != "" && time.Until(c.tokenExpiry) > 30*time.Second {
		return c.accessToken, c.accessScope, c.accessAppIDFingerprint, nil
	}
	credentials, err := c.loadCredentialMaterial(ctx)
	if err != nil {
		return "", "", "", err
	}
	defer credentials.clear()
	form := url.Values{"grant_type": {"client_credentials"}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+paypalTokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", "", ErrPayPalUnavailable
	}
	request.SetBasicAuth(string(credentials.clientID), string(credentials.clientSecret))
	defer request.Header.Del("Authorization")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := authorizePayPalOperationProofOAuthPost(ctx, c, request); err != nil {
		return "", "", "", err
	}
	response, err := c.doPayPalRequest(request)
	if err != nil {
		return "", "", "", ErrPayPalUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", "", "", &paypalRequestError{operation: "sandbox OAuth", statusCode: response.StatusCode}
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, paypalResponseLimit+1))
	defer clear(responseBody)
	if err != nil || len(responseBody) > paypalResponseLimit {
		return "", "", "", ErrPayPalUnavailable
	}
	var result paypalTokenResponse
	if err := json.Unmarshal(responseBody, &result); err != nil || result.AccessToken == "" || result.ExpiresIn <= 0 {
		result.AccessToken = ""
		result.Scope = ""
		result.AppID = ""
		return "", "", "", ErrPayPalUnavailable
	}
	c.accessToken = result.AccessToken
	c.accessScope = result.Scope
	c.accessAppIDFingerprint = paypalAppIDFingerprint(result.AppID)
	c.tokenExpiry = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
	result.AccessToken = ""
	result.Scope = ""
	result.AppID = ""
	return c.accessToken, c.accessScope, c.accessAppIDFingerprint, nil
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
