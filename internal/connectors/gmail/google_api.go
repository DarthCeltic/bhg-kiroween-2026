package gmail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

type tokenBundle struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	Scope        string    `json:"scope"`
}

func (bundle *tokenBundle) wipe() {
	if bundle == nil {
		return
	}
	bundle.AccessToken = ""
	bundle.RefreshToken = ""
	bundle.Scope = ""
	bundle.ExpiresAt = time.Time{}
}

func encodeTokenBundle(bundle tokenBundle) ([]byte, error) {
	if bundle.AccessToken == "" || bundle.RefreshToken == "" || !scopeIsReadOnly(bundle.Scope) || bundle.ExpiresAt.IsZero() {
		return nil, ErrProviderResponseInvalid
	}
	return json.Marshal(bundle)
}

func decodeTokenBundle(data []byte, bundle *tokenBundle) error {
	if bundle == nil || len(data) == 0 || len(data) > maxTokenResponse {
		return ErrProviderResponseInvalid
	}
	if err := json.Unmarshal(data, bundle); err != nil {
		return ErrProviderResponseInvalid
	}
	if bundle.AccessToken == "" || bundle.RefreshToken == "" || !scopeIsReadOnly(bundle.Scope) || bundle.ExpiresAt.IsZero() {
		bundle.wipe()
		return ErrProviderResponseInvalid
	}
	return nil
}

type googleTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
}

type googleErrorResponse struct {
	Error struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"error"`
}

type gmailProfile struct {
	EmailAddress string `json:"emailAddress"`
	HistoryID    string `json:"historyId"`
}

func (c *Client) requestToken(ctx context.Context, values url.Values) (tokenBundle, error) {
	body := []byte(values.Encode())
	defer wipe(body)
	response, status, err := c.request(ctx, http.MethodPost, googleTokenURL, "application/x-www-form-urlencoded", nil, body, maxTokenResponse)
	if err != nil {
		return tokenBundle{}, err
	}
	defer wipe(response)
	if status < 200 || status >= 300 {
		var providerError googleTokenResponse
		_ = json.Unmarshal(response, &providerError)
		if providerError.Error == "invalid_grant" {
			return tokenBundle{}, ErrConsentRequired
		}
		return tokenBundle{}, ErrProviderUnavailable
	}
	var token googleTokenResponse
	if err := json.Unmarshal(response, &token); err != nil || token.AccessToken == "" || !strings.EqualFold(token.TokenType, "Bearer") || token.ExpiresIn <= 0 || token.ExpiresIn > int64((24*time.Hour)/time.Second) {
		return tokenBundle{}, ErrProviderResponseInvalid
	}
	if token.Scope != "" && !scopeIsReadOnly(token.Scope) {
		return tokenBundle{}, ErrScopeMismatch
	}
	return tokenBundle{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		ExpiresAt:    c.nowUTC().Add(time.Duration(token.ExpiresIn) * time.Second),
		Scope:        token.Scope,
	}, nil
}

func (c *Client) getProfileWithToken(ctx context.Context, accessToken string) (gmailProfile, error) {
	response, status, err := c.request(ctx, http.MethodGet, gmailAPIBaseURL+"/profile", "", map[string]string{"Authorization": "Bearer " + accessToken}, nil, maxHTTPResponse)
	if err != nil {
		return gmailProfile{}, err
	}
	defer wipe(response)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return gmailProfile{}, ErrPermissionDenied
	}
	if status < 200 || status >= 300 {
		return gmailProfile{}, ErrProviderUnavailable
	}
	var profile gmailProfile
	if err := json.Unmarshal(response, &profile); err != nil || !validEmail(profile.EmailAddress) || !validHistoryID(profile.HistoryID) {
		return gmailProfile{}, ErrProviderResponseInvalid
	}
	return profile, nil
}

func (c *Client) refreshToken(ctx context.Context, ownerID string, account StoredAccount, bundle tokenBundle) (tokenBundle, error) {
	if bundle.RefreshToken == "" {
		return tokenBundle{}, ErrConsentRequired
	}
	refreshed, err := c.requestToken(ctx, url.Values{
		"client_id":     {c.clientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {bundle.RefreshToken},
	})
	if err != nil {
		if errors.Is(err, ErrConsentRequired) || errors.Is(err, ErrScopeMismatch) {
			if markErr := c.markReconsent(ctx, ownerID, account); markErr != nil {
				return tokenBundle{}, markErr
			}
		}
		return tokenBundle{}, err
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = bundle.RefreshToken
	}
	if refreshed.Scope == "" {
		refreshed.Scope = bundle.Scope
	}
	if !scopeIsReadOnly(refreshed.Scope) {
		refreshed.wipe()
		if err := c.markReconsent(ctx, ownerID, account); err != nil {
			return tokenBundle{}, err
		}
		return tokenBundle{}, ErrScopeMismatch
	}
	if err := c.saveTokenBundle(ctx, ownerID, account.Fingerprint, refreshed); err != nil {
		refreshed.wipe()
		return tokenBundle{}, err
	}
	return refreshed, nil
}

func (c *Client) accessToken(ctx context.Context, ownerID string, account StoredAccount, bundle *tokenBundle, forceRefresh bool) (string, error) {
	if bundle == nil {
		return "", ErrProtectedCredentialUnavailable
	}
	if !forceRefresh && c.nowUTC().Add(30*time.Second).Before(bundle.ExpiresAt) {
		return bundle.AccessToken, nil
	}
	refreshed, err := c.refreshToken(ctx, ownerID, account, *bundle)
	if err != nil {
		return "", err
	}
	bundle.wipe()
	*bundle = refreshed
	return bundle.AccessToken, nil
}

func (c *Client) gmailGET(ctx context.Context, ownerID string, account StoredAccount, bundle *tokenBundle, endpoint string, query url.Values) ([]byte, error) {
	if !strings.HasPrefix(endpoint, gmailAPIBaseURL+"/") {
		return nil, ErrUnavailable
	}
	if query != nil {
		endpoint += "?" + query.Encode()
	}
	for attempt := 0; attempt < 2; attempt++ {
		accessToken, err := c.accessToken(ctx, ownerID, account, bundle, false)
		if err != nil {
			return nil, err
		}
		response, status, err := c.request(ctx, http.MethodGet, endpoint, "", map[string]string{"Authorization": "Bearer " + accessToken}, nil, maxHTTPResponse)
		if err != nil {
			return nil, err
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			wipe(response)
			if _, err := c.accessToken(ctx, ownerID, account, bundle, true); err != nil {
				return nil, err
			}
			continue
		}
		if status == http.StatusUnauthorized || (status == http.StatusForbidden && insufficientPermission(response)) {
			wipe(response)
			if err := c.markReconsent(ctx, ownerID, account); err != nil {
				return nil, err
			}
			return nil, ErrPermissionDenied
		}
		if status == http.StatusForbidden {
			wipe(response)
			return nil, ErrProviderUnavailable
		}
		if (status == http.StatusNotFound || status == http.StatusGone) && strings.Contains(endpoint, "/history?") {
			wipe(response)
			return nil, ErrHistoryCursorExpired
		}
		if status == http.StatusNotFound && strings.Contains(endpoint, "/threads/") {
			wipe(response)
			return nil, ErrThreadNoLongerAvailable
		}
		if status < 200 || status >= 300 {
			wipe(response)
			return nil, ErrProviderUnavailable
		}
		return response, nil
	}
	return nil, ErrConsentRequired
}

func insufficientPermission(body []byte) bool {
	var result googleErrorResponse
	if json.Unmarshal(body, &result) != nil {
		return false
	}
	status := strings.ToUpper(result.Error.Status)
	reason := strings.ToLower(result.Error.Reason)
	return status == "PERMISSION_DENIED" || status == "UNAUTHENTICATED" || reason == "insufficientpermissions" || reason == "autherror" || reason == "invalidcredentials"
}

func (c *Client) markReconsent(ctx context.Context, ownerID string, account StoredAccount) error {
	deleteErr := c.credentials.Delete(ctx, credentialBinding(ownerID, account.Fingerprint))
	if deleteErr != nil && !errors.Is(deleteErr, credentialvault.ErrNotFound) {
		return ErrProtectedCredentialUnavailable
	}
	if err := c.updatePermission(ctx, ownerID, account.Fingerprint, PermissionReconsentRequired); err != nil {
		return ErrProtectedMailboxUnavailable
	}
	return nil
}

func (c *Client) request(ctx context.Context, method, target, contentType string, headers map[string]string, body []byte, maxBytes int64) ([]byte, int, error) {
	if maxBytes <= 0 || maxBytes > maxHTTPResponse {
		return nil, 0, ErrUnavailable
	}
	for attempt := 0; attempt < 3; attempt++ {
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		request, err := http.NewRequestWithContext(ctx, method, target, reader)
		if err != nil {
			return nil, 0, ErrUnavailable
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", "BHG-Private-Gmail-Adapter/1")
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		response, err := c.http.Do(request)
		if err != nil {
			if ctx.Err() != nil {
				return nil, 0, ErrUnavailable
			}
			return nil, 0, ErrProviderUnavailable
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
		_ = response.Body.Close()
		if readErr != nil {
			wipe(data)
			if ctx.Err() != nil {
				return nil, 0, ErrUnavailable
			}
			return nil, 0, ErrProviderUnavailable
		}
		if int64(len(data)) > maxBytes {
			wipe(data)
			return nil, response.StatusCode, ErrSourceTooLarge
		}
		if method == http.MethodGet && retryableStatus(response.StatusCode) && attempt < 2 {
			delay := retryDelay(response.Header.Get("Retry-After"), attempt, c.nowUTC())
			wipe(data)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return nil, 0, ErrUnavailable
			case <-timer.C:
			}
			continue
		}
		return data, response.StatusCode, nil
	}
	return nil, 0, ErrProviderUnavailable
}

func retryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusInternalServerError || status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func retryDelay(value string, attempt int, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && seconds >= 0 {
		delay := time.Duration(seconds) * time.Second
		if delay > 2*time.Second {
			return 2 * time.Second
		}
		return delay
	}
	if parsed, err := http.ParseTime(value); err == nil {
		delay := parsed.Sub(now)
		if delay < 0 {
			return 0
		}
		if delay > 2*time.Second {
			return 2 * time.Second
		}
		return delay
	}
	delay := 200 * time.Millisecond * time.Duration(1<<attempt)
	if delay > 800*time.Millisecond {
		return 800 * time.Millisecond
	}
	return delay
}

func validEmail(value string) bool {
	if value == "" || len(value) > 320 || strings.ContainsAny(value, "\r\n\x00") {
		return false
	}
	parsed, err := mail.ParseAddress(value)
	return err == nil && strings.EqualFold(parsed.Address, value) && strings.Contains(parsed.Address, "@")
}

func validHistoryID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func (c *Client) getProfile(ctx context.Context, ownerID string, account StoredAccount, bundle *tokenBundle) (gmailProfile, error) {
	response, err := c.gmailGET(ctx, ownerID, account, bundle, gmailAPIBaseURL+"/profile", nil)
	if err != nil {
		return gmailProfile{}, err
	}
	defer wipe(response)
	var profile gmailProfile
	if err := json.Unmarshal(response, &profile); err != nil || !validEmail(profile.EmailAddress) || !validHistoryID(profile.HistoryID) {
		return gmailProfile{}, ErrProviderResponseInvalid
	}
	if !strings.EqualFold(profile.EmailAddress, account.Email) {
		return gmailProfile{}, ErrPermissionDenied
	}
	return profile, nil
}
