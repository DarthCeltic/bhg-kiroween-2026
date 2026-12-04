# Private Gmail and owner passport design

## Shared records and boundaries

- The Gmail adapter is a read-only provider client. It does not call the synthetic connector manager, wake coordinator, execution ledger, PayPal, a model, or any external write endpoint.
- A Gmail source keeps provider/thread/message IDs, exact fetched source bytes, a digest, retrieval time, and normalized display fields. Sensitive bytes and derived context belong in the protected data store, not in event payloads or diagnostics.
- A reviewed context record references an immutable source version and exact byte span/digest. Manual wording is owner-authored or owner-corrected. Inferred/model-proposed values remain proposals until the owner explicitly accepts them.
- Credential lookup requires an internal owner binding, fixed provider, account fingerprint, and purpose. The token bundle is read only by the Go-side provider adapter inside the protected runtime.
- The passport renderer uses authenticated owner-gated API data. It never reads a vault path, OAuth callback verifier, token, secret, or raw local-store file.

## OAuth and account binding

1. The owner starts a connection from the installed app. The service creates a loopback listener on `127.0.0.1` and binds the pending flow to the current verified owner session.
2. The service generates a high-entropy PKCE verifier and random state, stores them only in pending server-side memory for this flow, and asks the OS to open Google's authorization URL in the system browser.
3. The callback validates exact loopback host/port/path, one-use state, owner session, deadline, and Google error fields before code exchange. Invalid, expired, replayed, or cross-session callbacks fail closed and clear the pending flow.
4. The service exchanges the code without a client secret, requests only `gmail.readonly`, reads the Gmail profile to confirm the account, computes a non-identifying account fingerprint, then stores the token bundle under the protected credential binding. The UI receives only connected-account display metadata and permission status.

## Import and review

The owner first selects a Gmail label/query/date range and bounded thread count. BHG validates the selection and presents it before contacting Gmail. Page tokens and history IDs remain protected state. Each returned thread is bounded in size/count; attachments are excluded. HTML content is reduced to inert text for display, while exact provider source bytes remain available for byte-accurate source spans.

The owner opens a real message, selects a passage, writes or corrects a context item, sees its source link and retention/sharing state, then saves. Context creation is a separate owner action and transaction; no import or model response silently creates accepted personal memory.

## Persistence and composition

`internal/credentialvault` defines only the binding-aware credential consumer contract. A real implementation must be supplied only by the qualified service-owned storage path. Lack of that implementation or a qualified service returns unavailable; development mode does not provide a memory or plaintext fallback.

The current `internal/connectors.Manager` routes synthetic events to the session wake coordinator. The Gmail product flow is separate so real messages cannot leak into the synthetic event stream. Any future notification integration receives only source references and must use a separately adopted scoped event contract.

## Owner actions and distribution

After the app flow and storage boundary are ready, prepare the exact Google Cloud steps: choose/create the owner-controlled project, enable Gmail API, configure app identity/audience and the owner's test access if the project is in testing, declare only `gmail.readonly`, and create a Desktop OAuth client. Capture only the non-secret client ID in the intended private app configuration. The owner performs Google sign-in/consent and physical Windows Hello/FIDO confirmation in the installed application. No Google password, client credential, or token is requested in chat.

The same-owner private test and public distribution are reviewed separately. A restricted-scope exception, verification, or security-assessment requirement is confirmed against the actual audience and whether any server can access the data before final distribution decisions.
