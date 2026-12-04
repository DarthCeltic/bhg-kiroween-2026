package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestValidateGoogleAuthorizationURLAcceptsGeneratedPKCEShape(t *testing.T) {
	if err := validateGoogleAuthorizationURL(testGoogleAuthorizationURL()); err != nil {
		t.Fatalf("validateGoogleAuthorizationURL(valid URL) = %v, want nil", err)
	}
}

func TestValidateGoogleAuthorizationURLRejectsUnsafeOrMalformedURLs(t *testing.T) {
	valid := testGoogleAuthorizationURL()
	parsed, err := url.Parse(valid)
	if err != nil {
		t.Fatal(err)
	}

	duplicate := valid + "&state=" + url.QueryEscape(parsed.Query().Get("state"))
	missing := parsed.Query()
	missing.Del("code_challenge")
	badScope := parsed.Query()
	badScope.Set("scope", "https://www.googleapis.com/auth/gmail.modify")
	calendarScope := parsed.Query()
	calendarScope.Set("scope", "https://www.googleapis.com/auth/calendar.calendarlist.readonly https://www.googleapis.com/auth/calendar.events.readonly")
	badMethod := parsed.Query()
	badMethod.Set("code_challenge_method", "plain")
	badExtra := parsed.Query()
	badExtra.Set("client_secret", "synthetic-secret")
	badClientID := parsed.Query()
	badClientID.Set("client_id", ".apps.googleusercontent.com")
	badCallback := parsed.Query()
	badCallback.Set("redirect_uri", "http://localhost:43210/oauth2callback")

	cases := []struct {
		name  string
		value string
	}{
		{"http scheme", strings.Replace(valid, "https://", "http://", 1)},
		{"host suffix", strings.Replace(valid, "accounts.google.com", "accounts.google.com.evil.test", 1)},
		{"untrusted subdomain", strings.Replace(valid, "accounts.google.com", "evil.accounts.google.com", 1)},
		{"userinfo", strings.Replace(valid, "https://accounts.google.com", "https://attacker@accounts.google.com", 1)},
		{"host port", strings.Replace(valid, "accounts.google.com/", "accounts.google.com:443/", 1)},
		{"wrong path", strings.Replace(valid, "/o/oauth2/v2/auth?", "/oauth2/v2/auth?", 1)},
		{"fragment", valid + "#"},
		{"duplicate state", duplicate},
		{"missing challenge", "https://accounts.google.com/o/oauth2/v2/auth?" + missing.Encode()},
		{"extra parameter", "https://accounts.google.com/o/oauth2/v2/auth?" + badExtra.Encode()},
		{"invalid client ID", "https://accounts.google.com/o/oauth2/v2/auth?" + badClientID.Encode()},
		{"wrong scope", "https://accounts.google.com/o/oauth2/v2/auth?" + badScope.Encode()},
		{"Google Calendar scopes cannot use Gmail launcher", "https://accounts.google.com/o/oauth2/v2/auth?" + calendarScope.Encode()},
		{"wrong challenge method", "https://accounts.google.com/o/oauth2/v2/auth?" + badMethod.Encode()},
		{"non-loopback callback", "https://accounts.google.com/o/oauth2/v2/auth?" + badCallback.Encode()},
		{"malformed query escape", strings.Replace(valid, "client_id=", "client_id=%zz", 1)},
		{"oversized URL", strings.Repeat("x", maxAuthorizationURLBytes+1)},
		{"literal newline", valid + "\n"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := validateGoogleAuthorizationURL(test.value); !errors.Is(err, errInvalidAuthorizationURL) {
				t.Fatalf("validateGoogleAuthorizationURL(%s) = %v, want safe rejection", test.name, err)
			}
		})
	}
}

func TestSystemBrowserOpenerPassesValidatedURLAsSingleArgumentWithoutShell(t *testing.T) {
	authorizationURL := testGoogleAuthorizationURL()
	cases := []struct {
		goos string
		name string
		args []string
	}{
		{"windows", "rundll32.exe", []string{"url.dll,FileProtocolHandler", authorizationURL}},
		{"darwin", "open", []string{authorizationURL}},
		{"linux", "xdg-open", []string{authorizationURL}},
	}
	for _, test := range cases {
		t.Run(test.goos, func(t *testing.T) {
			var gotName string
			var gotArgs []string
			opener := &systemBrowserOpener{
				goos: test.goos,
				run: func(_ context.Context, name string, args ...string) error {
					gotName = name
					gotArgs = append([]string(nil), args...)
					return nil
				},
			}
			if err := opener.OpenURL(context.Background(), authorizationURL); err != nil {
				t.Fatalf("OpenURL(valid URL) = %v, want nil", err)
			}
			if gotName != test.name || !reflect.DeepEqual(gotArgs, test.args) {
				t.Fatalf("browser command = %q %#v, want %q %#v", gotName, gotArgs, test.name, test.args)
			}
			for _, arg := range gotArgs {
				if arg == "cmd" || arg == "/c" || arg == "sh" || arg == "-c" {
					t.Fatalf("browser command unexpectedly invokes a shell: %q %#v", gotName, gotArgs)
				}
			}
		})
	}
}

func TestSystemBrowserOpenerDoesNotRunForInvalidURL(t *testing.T) {
	run := false
	opener := &systemBrowserOpener{goos: "linux", run: func(context.Context, string, ...string) error {
		run = true
		return nil
	}}
	if err := opener.OpenURL(context.Background(), "https://accounts.google.com.evil.test/"); !errors.Is(err, errInvalidAuthorizationURL) {
		t.Fatalf("OpenURL(untrusted URL) = %v, want URL validation error", err)
	}
	if run {
		t.Fatal("browser command ran for an invalid URL")
	}
}

func TestSystemBrowserOpenerPropagatesCancellationWithoutLeakingURL(t *testing.T) {
	authorizationURL := testGoogleAuthorizationURL()
	entered := make(chan struct{})
	opener := &systemBrowserOpener{
		goos: "linux",
		run: func(ctx context.Context, _ string, _ ...string) error {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- opener.OpenURL(ctx, authorizationURL) }()
	<-entered
	cancel()
	err := <-result
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("OpenURL(canceled) = %v, want context.Canceled", err)
	}
	if strings.Contains(err.Error(), authorizationURL) {
		t.Fatalf("cancellation error leaked authorization URL: %v", err)
	}
}

func TestSystemBrowserOpenerWrapsLaunchErrorWithoutLeakingCommandArguments(t *testing.T) {
	authorizationURL := testGoogleAuthorizationURL()
	cause := errors.New("synthetic command diagnostic containing " + authorizationURL)
	opener := &systemBrowserOpener{
		goos: "linux",
		run:  func(context.Context, string, ...string) error { return cause },
	}
	err := opener.OpenURL(context.Background(), authorizationURL)
	if !errors.Is(err, cause) {
		t.Fatalf("OpenURL(launch failure) = %v, want wrapped launch error", err)
	}
	if strings.Contains(err.Error(), authorizationURL) {
		t.Fatalf("launch error leaked authorization URL: %v", err)
	}
}

func TestSystemBrowserOpenerRejectsUnsupportedOSAndPreCanceledContext(t *testing.T) {
	if _, _, err := browserCommand("plan9", testGoogleAuthorizationURL()); !errors.Is(err, errUnsupportedBrowserHost) {
		t.Fatalf("browserCommand(unsupported OS) = %v, want unsupported-host error", err)
	}
	run := false
	opener := &systemBrowserOpener{goos: "linux", run: func(context.Context, string, ...string) error {
		run = true
		return nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := opener.OpenURL(ctx, testGoogleAuthorizationURL()); !errors.Is(err, context.Canceled) {
		t.Fatalf("OpenURL(pre-canceled context) = %v, want context.Canceled", err)
	}
	if run {
		t.Fatal("browser command ran after caller canceled")
	}
}

func testGoogleAuthorizationURL() string {
	nonce := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 32))
	query := url.Values{
		"client_id":              {"test-client.apps.googleusercontent.com"},
		"redirect_uri":           {"http://127.0.0.1:43210/oauth2callback"},
		"response_type":          {"code"},
		"scope":                  {ScopeReadOnly},
		"state":                  {nonce},
		"code_challenge":         {nonce},
		"code_challenge_method":  {"S256"},
		"access_type":            {"offline"},
		"include_granted_scopes": {"false"},
		"prompt":                 {"consent"},
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?" + query.Encode()
}
