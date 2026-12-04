package googlecalendar

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
)

var errAuthorizationURLInvalid = errors.New("authorization URL is not the approved Google Calendar read-only flow")

type browserCommandRunner func(context.Context, string, ...string) error

type systemBrowserOpener struct {
	goos string
	run  browserCommandRunner
}

// NewSystemBrowserOpener starts the host's default browser with a validated
// Google Calendar read-only consent URL and never invokes a command shell.
func NewSystemBrowserOpener() BrowserOpener {
	return &systemBrowserOpener{goos: runtime.GOOS, run: runBrowserCommand}
}

type brokeredBrowserOpener struct{}

// NewBrokeredBrowserOpener validates the Calendar OAuth URL in the protected
// service without launching a browser. The packaged interactive broker takes
// the URL once from the exact owner-bound flow and launches it there.
func NewBrokeredBrowserOpener() BrokeredAuthorizationURLHandoff {
	return brokeredBrowserOpener{}
}

func (brokeredBrowserOpener) BrokeredAuthorizationURLHandoff() {}

func (brokeredBrowserOpener) OpenURL(ctx context.Context, rawURL string) error {
	if ctx == nil || ctx.Err() != nil {
		return ErrUnavailable
	}
	return ValidateAuthorizationURL(rawURL)
}

func (opener *systemBrowserOpener) OpenURL(ctx context.Context, rawURL string) error {
	if opener == nil || ctx == nil || ctx.Err() != nil {
		return ErrUnavailable
	}
	if err := validateAuthorizationURL(rawURL); err != nil {
		return err
	}
	goos := opener.goos
	if goos == "" {
		goos = runtime.GOOS
	}
	var name string
	var args []string
	switch goos {
	case "windows":
		name, args = "rundll32.exe", []string{"url.dll,FileProtocolHandler", rawURL}
	case "darwin":
		name, args = "open", []string{rawURL}
	case "linux":
		name, args = "xdg-open", []string{rawURL}
	default:
		return ErrUnavailable
	}
	runner := opener.run
	if runner == nil {
		runner = runBrowserCommand
	}
	if err := runner(ctx, name, args...); err != nil {
		return ErrUnavailable
	}
	return nil
}

func runBrowserCommand(ctx context.Context, name string, args ...string) error {
	return exec.CommandContext(ctx, name, args...).Run()
}

func validateAuthorizationURL(rawURL string) error {
	if len(rawURL) == 0 || len(rawURL) > 8<<10 || strings.ContainsAny(rawURL, " \t\r\n#") {
		return errAuthorizationURLInvalid
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "accounts.google.com" || parsed.User != nil || parsed.Opaque != "" || parsed.EscapedPath() != "/o/oauth2/v2/auth" {
		return errAuthorizationURLInvalid
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	keys := map[string]bool{"client_id": true, "redirect_uri": true, "response_type": true, "scope": true, "state": true, "code_challenge": true, "code_challenge_method": true, "access_type": true, "include_granted_scopes": true, "prompt": true}
	if err != nil || len(query) != len(keys) {
		return errAuthorizationURLInvalid
	}
	for key, values := range query {
		if !keys[key] || len(values) != 1 || values[0] == "" {
			return errAuthorizationURLInvalid
		}
	}
	clientID := query.Get("client_id")
	if !validClientID(clientID) || !validLoopbackRedirect(query.Get("redirect_uri")) || query.Get("response_type") != "code" ||
		!sameGrantedScopes(query.Get("scope")) || !validOAuthNonce(query.Get("state")) || !validOAuthNonce(query.Get("code_challenge")) ||
		query.Get("code_challenge_method") != "S256" || query.Get("access_type") != "offline" || query.Get("include_granted_scopes") != "false" || query.Get("prompt") != "consent" {
		return errAuthorizationURLInvalid
	}
	return nil
}

// ValidateAuthorizationURL exposes the exact read-only allowlist to the
// packaged interactive broker. It does not log or launch the URL.
func ValidateAuthorizationURL(rawURL string) error {
	return validateAuthorizationURL(rawURL)
}

func validClientID(value string) bool {
	const suffix = ".apps.googleusercontent.com"
	if len(value) > 255 || strings.TrimSpace(value) != value {
		return false
	}
	prefix := strings.TrimSuffix(value, suffix)
	if prefix == value || prefix == "" {
		return false
	}
	for _, character := range prefix {
		if (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') || (character >= '0' && character <= '9') || character == '.' || character == '_' || character == '-' {
			continue
		}
		return false
	}
	return true
}

func validLoopbackRedirect(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != oauthCallbackPath || parsed.Hostname() != "127.0.0.1" {
		return false
	}
	if parsed.Port() == "" || parsed.Host != net.JoinHostPort("127.0.0.1", parsed.Port()) {
		return false
	}
	return true
}

func validOAuthNonce(value string) bool {
	if len(value) != 43 {
		return false
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') || (character >= '0' && character <= '9') || character == '-' || character == '_' {
			continue
		}
		return false
	}
	return true
}
