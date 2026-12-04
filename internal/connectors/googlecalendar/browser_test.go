package googlecalendar

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestSystemBrowserOpenerUsesCalendarScopesAndRejectsGmailScopes(t *testing.T) {
	authorizationURL := testCalendarAuthorizationURL(OAuthScope)
	var gotName string
	var gotArgs []string
	launches := 0
	opener := &systemBrowserOpener{
		goos: "windows",
		run: func(_ context.Context, name string, args ...string) error {
			launches++
			gotName = name
			gotArgs = append([]string(nil), args...)
			return nil
		},
	}
	if err := opener.OpenURL(context.Background(), authorizationURL); err != nil {
		t.Fatalf("OpenURL(Calendar read-only URL) = %v, want nil", err)
	}
	if launches != 1 || gotName != "rundll32.exe" || !reflect.DeepEqual(gotArgs, []string{"url.dll,FileProtocolHandler", authorizationURL}) {
		t.Fatalf("inert launcher received %d calls and (%q, %#v); want one exact, shell-free Windows launch", launches, gotName, gotArgs)
	}

	query, err := url.Parse(authorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	queryValues := query.Query()
	queryValues.Set("scope", "https://www.googleapis.com/auth/gmail.readonly")
	query.RawQuery = queryValues.Encode()
	if err := opener.OpenURL(context.Background(), query.String()); !errors.Is(err, errAuthorizationURLInvalid) {
		t.Fatalf("OpenURL(Gmail scope through Calendar launcher) = %v, want cross-scope rejection", err)
	}
	if launches != 1 {
		t.Fatalf("inert launcher calls after cross-scope rejection = %d, want one", launches)
	}
}

func testCalendarAuthorizationURL(scope string) string {
	query := url.Values{
		"client_id":              {"synthetic-desktop.apps.googleusercontent.com"},
		"redirect_uri":           {"http://127.0.0.1:39123/oauth2callback"},
		"response_type":          {"code"},
		"scope":                  {scope},
		"state":                  {strings.Repeat("A", 43)},
		"code_challenge":         {strings.Repeat("B", 43)},
		"code_challenge_method":  {"S256"},
		"access_type":            {"offline"},
		"include_granted_scopes": {"false"},
		"prompt":                 {"consent"},
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?" + query.Encode()
}
