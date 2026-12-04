package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	CatalystCenterInventoryOperation  = "GET /dna/intent/api/v1/network-device?limit=1"
	CatalystCenterInventoryScope      = "GET /dna/intent/api/v1/network-device?limit=1; fields=family,softwareVersion; read-only"
	CatalystCenterInventoryAPIVersion = "2.3.7.6"
	CatalystCenterInventoryCitation   = "https://developer.cisco.com/docs/catalyst-center/2-3-7-6/get-device-list/"
	catalystCenterAlwaysOnBaseURL     = "https://sandboxdnac2.cisco.com:443"
	catalystCenterAuthPath            = "/dna/system/api/v1/auth/token"
	catalystCenterDevicePath          = "/dna/intent/api/v1/network-device"
	catalystCenterAuthBodyLimit       = 16 << 10
	catalystCenterResponseBodyLimit   = 1 << 20
	catalystCenterReadTimeout         = 20 * time.Second
)

var (
	ErrCatalystCenterInventoryCredentials = errors.New("Catalyst Center credentials are invalid")
	ErrCatalystCenterInventoryUnavailable = errors.New("Catalyst Center inventory is unavailable")
	ErrCatalystCenterAuthTLS              = errors.New("Catalyst Center TLS certificate could not be verified before authentication")
	ErrCatalystCenterInventoryTLS         = errors.New("Catalyst Center TLS certificate could not be verified")
	ErrCatalystCenterInventoryResult      = errors.New("Catalyst Center inventory response is invalid")

	catalystFamilyPattern          = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 ()&/._+-]{0,79}$`)
	catalystSoftwareVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
	catalystResponseVersionPattern = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)
)

// CatalystCenterInventoryObservation is a redacted projection of one inventory
// entry. Provider identifiers and the original provider response are omitted.
type CatalystCenterInventoryObservation struct {
	Family          string `json:"family"`
	SoftwareVersion string `json:"softwareVersion"`
	ObservedAt      string `json:"observedAt"`
	SourceScope     string `json:"sourceScope"`
}

// CatalystCenterInventoryReadReceipt describes one bounded inventory read.
// It is returned to the caller only; the execution service does not persist it.
type CatalystCenterInventoryReadReceipt struct {
	ContractVersion         string   `json:"contract_version"`
	Provider                string   `json:"provider"`
	DocumentedAPIVersion    string   `json:"documented_api_version"`
	ProviderResponseVersion string   `json:"provider_response_version"`
	ProviderOperation       string   `json:"provider_operation"`
	CitationURL             string   `json:"citation_url"`
	ObservedAt              string   `json:"observed_at"`
	ProjectionFields        []string `json:"projection_fields"`
	ResultSHA256            string   `json:"result_sha256"`
	InventoryReadRequests   int      `json:"inventory_read_requests"`
	ProjectedObservations   int      `json:"projected_observations"`
	ReadOnly                bool     `json:"read_only"`
	ProviderWritesAttempted bool     `json:"provider_writes_attempted"`
	CredentialsRetained     bool     `json:"credentials_retained"`
	RawResponseRetained     bool     `json:"raw_response_retained"`
}

type CatalystCenterInventoryReadResult struct {
	Observations []CatalystCenterInventoryObservation `json:"observations"`
	Receipt      CatalystCenterInventoryReadReceipt   `json:"receipt"`
}

// CatalystCenterInventoryReader is implemented in the execution plane so the
// experience layer cannot contact the provider directly.
type CatalystCenterInventoryReader interface {
	Read(context.Context, string, string) (CatalystCenterInventoryReadResult, error)
}

type CatalystCenterInventoryReadService struct {
	baseURL    string
	allowedURL string
	httpClient *http.Client
	now        func() time.Time
}

type catalystCenterInventoryAuthResponse struct {
	Token string `json:"Token"`
}

type catalystCenterInventoryDevice struct {
	Family          string `json:"family"`
	SoftwareVersion string `json:"softwareVersion"`
}

type catalystCenterInventoryEnvelope struct {
	Response *[]catalystCenterInventoryDevice `json:"response"`
	Version  json.RawMessage                  `json:"version"`
}

// NewCatalystCenterInventoryReadService creates a read-only client pinned to
// Cisco's public Always On sandbox with verified TLS and no redirect following.
func NewCatalystCenterInventoryReadService() *CatalystCenterInventoryReadService {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}
	return &CatalystCenterInventoryReadService{
		baseURL:    catalystCenterAlwaysOnBaseURL,
		allowedURL: catalystCenterAlwaysOnBaseURL,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   catalystCenterReadTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now: func() time.Time { return time.Now().UTC() },
	}
}

func (service *CatalystCenterInventoryReadService) Read(
	ctx context.Context,
	username string,
	password string,
) (CatalystCenterInventoryReadResult, error) {
	if service == nil || service.httpClient == nil || service.now == nil || service.baseURL == "" {
		return CatalystCenterInventoryReadResult{}, ErrCatalystCenterInventoryUnavailable
	}
	if !validCatalystCenterCredentials(username, password) {
		return CatalystCenterInventoryReadResult{}, ErrCatalystCenterInventoryCredentials
	}

	readCtx, cancel := context.WithTimeout(ctx, catalystCenterReadTimeout)
	defer cancel()

	token, err := service.createToken(readCtx, username, password)
	if err != nil {
		return CatalystCenterInventoryReadResult{}, err
	}
	devices, providerResponseVersion, err := service.readDevicePage(readCtx, token)
	if err != nil {
		return CatalystCenterInventoryReadResult{}, err
	}

	observedAt := service.now().UTC().Truncate(time.Second).Format(time.RFC3339)
	observations := make([]CatalystCenterInventoryObservation, 0, 1)
	for _, device := range devices {
		if !catalystFamilyPattern.MatchString(device.Family) ||
			!catalystSoftwareVersionPattern.MatchString(device.SoftwareVersion) {
			return CatalystCenterInventoryReadResult{}, ErrCatalystCenterInventoryResult
		}
		observations = append(observations, CatalystCenterInventoryObservation{
			Family:          device.Family,
			SoftwareVersion: device.SoftwareVersion,
			ObservedAt:      observedAt,
			SourceScope:     CatalystCenterInventoryScope,
		})
	}

	digestInput, err := json.Marshal(observations)
	if err != nil {
		return CatalystCenterInventoryReadResult{}, ErrCatalystCenterInventoryResult
	}
	digest := sha256.Sum256(digestInput)
	resultHash := hex.EncodeToString(digest[:])
	receipt := CatalystCenterInventoryReadReceipt{
		ContractVersion:         "bhg.catalyst-center.inventory-read.v1",
		Provider:                "cisco-catalyst-center-always-on",
		DocumentedAPIVersion:    CatalystCenterInventoryAPIVersion,
		ProviderResponseVersion: providerResponseVersion,
		ProviderOperation:       CatalystCenterInventoryOperation,
		CitationURL:             CatalystCenterInventoryCitation,
		ObservedAt:              observedAt,
		ProjectionFields:        []string{"family", "softwareVersion"},
		ResultSHA256:            resultHash,
		InventoryReadRequests:   1,
		ProjectedObservations:   len(observations),
		ReadOnly:                true,
		ProviderWritesAttempted: false,
		CredentialsRetained:     false,
		RawResponseRetained:     false,
	}
	return CatalystCenterInventoryReadResult{Observations: observations, Receipt: receipt}, nil
}

func (service *CatalystCenterInventoryReadService) createToken(
	ctx context.Context,
	username string,
	password string,
) (string, error) {
	endpoint, err := service.endpoint(catalystCenterAuthPath)
	if err != nil {
		return "", ErrCatalystCenterInventoryUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return "", ErrCatalystCenterInventoryUnavailable
	}
	request.SetBasicAuth(username, password)
	request.Header.Set("Accept", "application/json")
	response, err := service.httpClient.Do(request)
	if err != nil {
		if isCatalystCenterTLSVerificationError(err) {
			return "", ErrCatalystCenterAuthTLS
		}
		return "", ErrCatalystCenterInventoryUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return "", ErrCatalystCenterInventoryCredentials
	}
	if response.StatusCode != http.StatusOK {
		return "", ErrCatalystCenterInventoryUnavailable
	}
	data, err := readCatalystCenterBody(response.Body, catalystCenterAuthBodyLimit)
	if err != nil {
		return "", ErrCatalystCenterInventoryResult
	}
	var auth catalystCenterInventoryAuthResponse
	if err := strictjson.Decode(data, &auth); err != nil || auth.Token == "" || len(auth.Token) > 8192 || strings.TrimSpace(auth.Token) != auth.Token {
		return "", ErrCatalystCenterInventoryResult
	}
	return auth.Token, nil
}

func (service *CatalystCenterInventoryReadService) readDevicePage(ctx context.Context, token string) ([]catalystCenterInventoryDevice, string, error) {
	endpoint, err := service.endpoint(catalystCenterDevicePath)
	if err != nil {
		return nil, "", ErrCatalystCenterInventoryUnavailable
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, "", ErrCatalystCenterInventoryUnavailable
	}
	query := parsed.Query()
	query.Set("limit", "1")
	parsed.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", ErrCatalystCenterInventoryUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Auth-Token", token)
	response, err := service.httpClient.Do(request)
	if err != nil {
		if isCatalystCenterTLSVerificationError(err) {
			return nil, "", ErrCatalystCenterInventoryTLS
		}
		return nil, "", ErrCatalystCenterInventoryUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return nil, "", ErrCatalystCenterInventoryCredentials
	}
	if response.StatusCode != http.StatusOK {
		return nil, "", ErrCatalystCenterInventoryUnavailable
	}
	data, err := readCatalystCenterBody(response.Body, catalystCenterResponseBodyLimit)
	if err != nil || strictjson.Validate(data) != nil {
		return nil, "", ErrCatalystCenterInventoryResult
	}
	var envelope catalystCenterInventoryEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, "", ErrCatalystCenterInventoryResult
	}
	providerVersion, err := parseCatalystCenterResponseVersion(envelope.Version)
	if err != nil {
		return nil, "", ErrCatalystCenterInventoryResult
	}
	if envelope.Response == nil || len(*envelope.Response) > 1 {
		return nil, "", ErrCatalystCenterInventoryResult
	}
	return *envelope.Response, providerVersion, nil
}

func parseCatalystCenterResponseVersion(data json.RawMessage) (string, error) {
	if len(data) == 0 || string(data) == "null" {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		if !catalystResponseVersionPattern.MatchString(text) {
			return "", ErrCatalystCenterInventoryResult
		}
		return text, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var number json.Number
	if err := decoder.Decode(&number); err != nil || !catalystResponseVersionPattern.MatchString(number.String()) {
		return "", ErrCatalystCenterInventoryResult
	}
	return number.String(), nil
}

func (service *CatalystCenterInventoryReadService) endpoint(path string) (string, error) {
	parsed, err := url.Parse(service.baseURL)
	allowed, allowedErr := url.Parse(service.allowedURL)
	if err != nil || allowedErr != nil || !validCatalystCenterOrigin(parsed) || !validCatalystCenterOrigin(allowed) ||
		parsed.Scheme != allowed.Scheme || !strings.EqualFold(parsed.Host, allowed.Host) {
		return "", ErrCatalystCenterInventoryUnavailable
	}
	parsed.Path = path
	return parsed.String(), nil
}

func validCatalystCenterOrigin(parsed *url.URL) bool {
	return parsed != nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil &&
		(parsed.Path == "" || parsed.Path == "/") && parsed.RawPath == "" && parsed.Opaque == "" &&
		parsed.RawQuery == "" && !parsed.ForceQuery && parsed.Fragment == ""
}

func isCatalystCenterTLSVerificationError(err error) bool {
	var verificationErr *tls.CertificateVerificationError
	var hostnameErr x509.HostnameError
	var unknownAuthorityErr x509.UnknownAuthorityError
	var certificateInvalidErr x509.CertificateInvalidError
	return errors.As(err, &verificationErr) || errors.As(err, &hostnameErr) ||
		errors.As(err, &unknownAuthorityErr) || errors.As(err, &certificateInvalidErr)
}

func validCatalystCenterCredentials(username string, password string) bool {
	return len(username) > 0 && len(username) <= 256 && len(password) > 0 && len(password) <= 256 &&
		!strings.ContainsAny(username, "\r\n\x00") && !strings.ContainsAny(password, "\r\n\x00")
}

func readCatalystCenterBody(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, ErrCatalystCenterInventoryResult
	}
	return data, nil
}
