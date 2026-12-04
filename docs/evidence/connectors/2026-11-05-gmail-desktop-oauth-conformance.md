# Gmail Desktop OAuth conformance review

Reviewed on 2026-11-05 against the current BHG implementation and Google's current first-party documentation.

## Code review

The BHG Gmail adapter uses a system-browser authorization flow with a random IPv4 loopback listener on `127.0.0.1` and the fixed `/oauth2callback` path. It creates a 32-byte random state and PKCE verifier, sends the SHA-256 S256 challenge, binds the flow to the current owner session, checks loopback peer/host/path and one-use state, and applies a bounded timeout. The authorization and token exchange request only the exact `gmail.readonly` scope; the client ID is public and no client secret is sent. Token tests reject a broader returned scope and missing refresh token. The service expects the non-secret Desktop OAuth client ID as `REG_SZ` at `HKLM\SYSTEM\CurrentControlSet\Services\BHGProtectedState\Parameters\GoogleDesktopOAuthClientID`.

Relevant implementation and tests: `internal/connectors/gmail/oauth.go`, `system_browser.go`, `gmail_oauth_test.go`, `gmail_provider_test.go`, and `cmd/bhg/service_windows.go`.

## First-party requirements and result

Google's [OAuth 2.0 for Desktop Apps](https://developers.google.com/identity/protocols/oauth2/native-app) describes desktop applications as public clients that cannot keep secrets, requires PKCE for authorization-code flows, and supports a loopback IP redirect for Windows desktop apps. Google's [OAuth 2.0 best practices](https://developers.google.com/identity/protocols/oauth2/resources/best-practices) also recommend PKCE for desktop clients. The current BHG code matches these flow requirements.

Google classifies `gmail.readonly` as a restricted Gmail scope in [Choose Gmail API scopes](https://developers.google.com/workspace/gmail/api/auth/scopes). A private owner test and public distribution therefore have different readiness conditions; this review does not claim Google verification, a security assessment, or permission for real-mail use. Recheck final data flows and Google's requirements before public distribution.

## Owner setup prepared, not performed

After the installed protected-store and owner-verification gates pass, the owner will need to create or select a Google Cloud project, enable Gmail API, create an OAuth client of type **Desktop app**, configure the consent screen and a test user as applicable, and provide the public client ID to the qualified service installer/configuration step at the registry value above. Do not create or store a client secret for this desktop flow. Then the owner must review and grant the exact read-only scope in Google's consent screen. No Google credentials, mailbox content, OAuth request, or consent were used in this review.
