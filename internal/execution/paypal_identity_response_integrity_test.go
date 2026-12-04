package execution

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPayPalIdentityAccountBindingRejectsAmbiguousProviderJSON(t *testing.T) {
	const validToken = `{"access_token":"synthetic-access","scope":"openid ` + paypalAccountAttributes + `"}`
	const validProfile = `{"user_id":"synthetic-merchant-a","account_type":"BUSINESS","verified_account":true,"name":"Synthetic Owner"}`
	tests := []struct {
		name        string
		token       string
		profile     string
		wantProfile int
		wantError   bool
	}{
		{
			name:  "documented extra profile fields remain readable",
			token: validToken, profile: validProfile, wantProfile: 1,
		},
		{
			name:    "duplicate token scope cannot replace denied consent",
			token:   `{"access_token":"synthetic-access","scope":"openid","scope":"openid ` + paypalAccountAttributes + `"}`,
			profile: validProfile, wantError: true,
		},
		{
			name:        "duplicate merchant identity cannot select last account",
			token:       validToken,
			profile:     `{"user_id":"synthetic-merchant-b","user_id":"synthetic-merchant-a","account_type":"BUSINESS","verified_account":true}`,
			wantProfile: 1, wantError: true,
		},
		{
			name:        "malformed UTF-8 cannot fingerprint a replacement account",
			token:       validToken,
			profile:     strings.Replace(validProfile, "synthetic-merchant-a", string([]byte{0xff}), 1),
			wantProfile: 1, wantError: true,
		},
		{
			name:  "trailing profile value is denied",
			token: validToken, profile: validProfile + ` {}`,
			wantProfile: 1, wantError: true,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			var tokenCalls, profileCalls int
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				switch request.URL.Path {
				case paypalIdentityTokenPath:
					tokenCalls++
					_, _ = writer.Write([]byte(testCase.token))
				case paypalIdentityPath:
					profileCalls++
					_, _ = writer.Write([]byte(testCase.profile))
				default:
					t.Errorf("unexpected fake provider request %s", request.URL.Path)
					http.NotFound(writer, request)
				}
			}))
			defer server.Close()
			client := &paypalClient{
				clientID: "synthetic-client", clientSecret: "synthetic-secret",
				baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
			}
			claims, err := readPayPalSandboxAccountIdentity(context.Background(), client,
				"synthetic-authorization-code", "http://127.0.0.1:8787"+paypalIdentityCallbackPath)
			if testCase.wantError {
				if !errors.Is(err, ErrPayPalUnavailable) || claims.UserID != "" {
					t.Fatalf("ambiguous identity response = %#v, %v; want refusal and no account", claims, err)
				}
			} else if err != nil || claims.UserID != "synthetic-merchant-a" || claims.AccountType != "BUSINESS" || claims.VerifiedAccount == nil || !*claims.VerifiedAccount {
				t.Fatalf("valid synthetic identity response = %#v, %v", claims, err)
			}
			if tokenCalls != 1 || profileCalls != testCase.wantProfile {
				t.Fatalf("fake provider token/profile calls = %d/%d; want 1/%d", tokenCalls, profileCalls, testCase.wantProfile)
			}
		})
	}
}

func TestPayPalIdentityAmbiguousMerchantNeverPersistsAcrossMismatchExpiryReplay(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "identity-binding.db"))
	if err != nil {
		t.Fatalf("open synthetic identity ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	var tokenCalls, profileCalls int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case paypalIdentityTokenPath:
			tokenCalls++
			_, _ = writer.Write([]byte(`{"access_token":"synthetic-access","scope":"openid ` + paypalAccountAttributes + `"}`))
		case paypalIdentityPath:
			profileCalls++
			_, _ = writer.Write([]byte(`{"user_id":"synthetic-other","user_id":"synthetic-selected","account_type":"BUSINESS","verified_account":true}`))
		default:
			t.Errorf("unexpected fake provider request %s", request.URL.Path)
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	linker := &PayPalSandboxIdentityLinker{
		Ledger: ledger,
		newClient: func() (*paypalClient, string, error) {
			return &paypalClient{
				clientID: "synthetic-client", clientSecret: "synthetic-secret",
				baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
			}, "http://127.0.0.1:8787" + paypalIdentityCallbackPath, nil
		},
	}
	begin := func() string {
		t.Helper()
		start, err := linker.Begin(context.Background())
		if err != nil {
			t.Fatalf("begin synthetic identity consent: %v", err)
		}
		parsed, err := url.Parse(start.AuthorizationURL)
		if err != nil {
			t.Fatalf("parse synthetic consent URL: %v", err)
		}
		return parsed.Query().Get("state")
	}
	state := begin()
	wrongState := "a" + state[1:]
	if state[0] == 'a' {
		wrongState = "b" + state[1:]
	}
	if _, err := linker.Complete(context.Background(), wrongState, "synthetic-code"); !errors.Is(err, ErrPayPalIdentityState) {
		t.Fatalf("mismatched consent state error = %v; want state refusal", err)
	}
	if tokenCalls != 0 || profileCalls != 0 {
		t.Fatalf("mismatched state made provider calls %d/%d", tokenCalls, profileCalls)
	}
	if _, err := linker.Complete(context.Background(), state, "synthetic-code"); !errors.Is(err, ErrPayPalUnavailable) {
		t.Fatalf("ambiguous merchant response error = %v; want refusal", err)
	}
	if _, err := linker.Complete(context.Background(), state, "synthetic-code"); !errors.Is(err, ErrPayPalIdentityState) {
		t.Fatalf("replayed consent state error = %v; want state refusal", err)
	}
	if tokenCalls != 1 || profileCalls != 1 {
		t.Fatalf("malformed response/replay provider calls = %d/%d; want one read each", tokenCalls, profileCalls)
	}
	expiredState := begin()
	linker.mu.Lock()
	linker.pending.expiresAt = time.Now().UTC().Add(-time.Second)
	linker.mu.Unlock()
	if _, err := linker.Complete(context.Background(), expiredState, "synthetic-code"); !errors.Is(err, ErrPayPalIdentityState) {
		t.Fatalf("expired consent state error = %v; want state refusal", err)
	}
	if tokenCalls != 1 || profileCalls != 1 {
		t.Fatalf("expired state made provider calls %d/%d; want no additional read", tokenCalls, profileCalls)
	}
	var receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM paypal_account_identity_checks`).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("retained identity receipts = %d, error=%v; want zero", receipts, err)
	}
}
