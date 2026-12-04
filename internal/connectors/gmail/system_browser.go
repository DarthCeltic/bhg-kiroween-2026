package gmail

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

var (
	errInvalidAuthorizationURL = errors.New("authorization URL is not an approved Google OAuth URL")
	errUnsupportedBrowserHost  = errors.New("system browser launch is unsupported on this operating system")
)

const maxAuthorizationURLBytes = 8 << 10

// browserCommandRunner runs one fixed platform executable with discrete args.
// It is replaceable only inside this package so tests never open a real browser.
type browserCommandRunner func(context.Context, string, ...string) error

type systemBrowserOpener struct {
	goos string
	run  browserCommandRunner
}

var _ BrowserOpener = (*systemBrowserOpener)(nil)

// NewSystemBrowserOpener returns a host implementation of BrowserOpener. It
// validates the exact Google OAuth authorization URL and starts the user's
// system browser without invoking a shell. The host should configure it only
// in the interactive desktop process that owns the authenticated session.
func NewSystemBrowserOpener() BrowserOpener {
	return &systemBrowserOpener{goos: runtime.GOOS, run: runBrowserCommand}
}

type brokeredBrowserOpener struct{}

// NewBrokeredBrowserOpener validates the Gmail OAuth URL in the protected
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

func (o *systemBrowserOpener) OpenURL(ctx context.Context, rawURL string) error {
	if ctx == nil {
		return browserLaunchError{message: "system browser launch requires a context"}
	}
	if err := ctx.Err(); err != nil {
		return browserLaunchError{message: "system browser launch canceled", cause: err}
	}
	if err := validateGoogleAuthorizationURL(rawURL); err != nil {
		return err
	}

	goos := o.goos
	if goos == "" {
		goos = runtime.GOOS
	}
	name, args, err := browserCommand(goos, rawURL)
	if err != nil {
		return err
	}
	runner := o.run
	if runner == nil {
		runner = runBrowserCommand
	}
	if err := runner(ctx, name, args...); err != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return browserLaunchError{message: "system browser launch canceled", cause: contextErr}
		}
		return browserLaunchError{message: "system browser launch failed", cause: err}
	}
	return nil
}

type browserLaunchError struct {
	message string
	cause   error
}

func (e browserLaunchError) Error() string { return e.message }
func (e browserLaunchError) Unwrap() error { return e.cause }

func runBrowserCommand(ctx context.Context, name string, args ...string) error {
	return exec.CommandContext(ctx, name, args...).Run()
}

func browserCommand(goos, authorizationURL string) (string, []string, error) {
	switch goos {
	case "windows":
		return "rundll32.exe", []string{"url.dll,FileProtocolHandler", authorizationURL}, nil
	case "darwin":
		return "open", []string{authorizationURL}, nil
	case "linux":
		return "xdg-open", []string{authorizationURL}, nil
	default:
		return "", nil, errUnsupportedBrowserHost
	}
}

func validateGoogleAuthorizationURL(rawURL string) error {
	if len(rawURL) == 0 || len(rawURL) > maxAuthorizationURLBytes || strings.ContainsAny(rawURL, " \t\r\n#") {
		return errInvalidAuthorizationURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "accounts.google.com" || parsed.User != nil ||
		parsed.Opaque != "" || parsed.RawQuery == "" || parsed.EscapedPath() != "/o/oauth2/v2/auth" {
		return errInvalidAuthorizationURL
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || len(query) != len(authorizationQueryKeys) {
		return errInvalidAuthorizationURL
	}
	for key, values := range query {
		if !authorizationQueryKeys[key] || len(values) != 1 || values[0] == "" {
			return errInvalidAuthorizationURL
		}
	}
	for key := range authorizationQueryKeys {
		if len(query[key]) != 1 {
			return errInvalidAuthorizationURL
		}
	}

	clientID := query.Get("client_id")
	clientPrefix := strings.TrimSuffix(clientID, ".apps.googleusercontent.com")
	if len(clientID) > 255 || clientPrefix == "" || clientPrefix == clientID || !safeClientIDPrefix(clientPrefix) {
		return errInvalidAuthorizationURL
	}
	if !validLoopbackCallback(query.Get("redirect_uri")) ||
		query.Get("response_type") != "code" || query.Get("scope") != ScopeReadOnly ||
		!validOAuthNonce(query.Get("state")) || !validOAuthNonce(query.Get("code_challenge")) ||
		query.Get("code_challenge_method") != "S256" || query.Get("access_type") != "offline" ||
		query.Get("include_granted_scopes") != "false" || query.Get("prompt") != "consent" {
		return errInvalidAuthorizationURL
	}
	return nil
}

// ValidateAuthorizationURL exposes the exact read-only allowlist to the
// packaged interactive broker. It does not log or launch the URL.
func ValidateAuthorizationURL(rawURL string) error {
	return validateGoogleAuthorizationURL(rawURL)
}

func safeClientIDPrefix(value string) bool {
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || character == '.' || character == '_' || character == '-' {
			continue
		}
		return false
	}
	return true
}

var authorizationQueryKeys = map[string]bool{
	"client_id":              true,
	"redirect_uri":           true,
	"response_type":          true,
	"scope":                  true,
	"state":                  true,
	"code_challenge":         true,
	"code_challenge_method":  true,
	"access_type":            true,
	"include_granted_scopes": true,
	"prompt":                 true,
}

func validOAuthNonce(value string) bool {
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(decoded) == 32 && base64.RawURLEncoding.EncodeToString(decoded) == value
}

func validLoopbackCallback(value string) bool {
	callback, err := url.Parse(value)
	if err != nil || callback.Scheme != "http" || callback.User != nil || callback.Opaque != "" ||
		callback.Hostname() != "127.0.0.1" || callback.EscapedPath() != oauthCallbackPath ||
		callback.RawQuery != "" || callback.Fragment != "" || callback.RawFragment != "" {
		return false
	}
	portText := callback.Port()
	if portText == "" || callback.Host != net.JoinHostPort("127.0.0.1", portText) {
		return false
	}
	port, err := strconv.Atoi(portText)
	return err == nil && port > 0 && port <= 65535
}
