# LocalService PayPal credential slot boundary

## Selected design

Owner selected one fixed PayPal Sandbox client-credentials slot owned by the
restricted LocalService process. Saving and deleting require a fresh exact
owner action. The service must not return, log, render, or persist OAuth access
tokens. The slot is limited to Sandbox REST app credentials and must not enable
Gmail, real-data import, invoice sending, payment recording, or provider writes.

## Source implementation in this candidate

- `internal/platform/paypalcredentialstore` is a separate store from
  `privatepersonal.Store`. Its Windows implementation accepts only the exact
  `PrepareProductServiceDataRoot(ProductServiceName)` path, checks the process
  and effective thread identity as LocalService, applies the protected service
  root policy, and uses current-user DPAPI with optional entropy bound to the
  fixed owner/provider/purpose slot. It does not use machine-scope DPAPI.
- The record is atomically replaced under the protected root, checked for
  reparse points, opened again through DPAPI, and compared with the exact bytes
  supplied for save. Delete verifies absence. Temporary byte buffers and
  process-local commitment material are best-effort cleared. The non-Windows
  implementation fails closed.
- `internal/execution/paypal_sandbox_credential_slot.go` exposes status with
  only a configured bit. Save and delete require a current `VerifiedOwnerAction`
  bound to the fixed slot, operation, payload commitment, and current slot
  state. The commitment is keyed by a process-local secret; it is not a
  deterministic hash of the submitted client secret and is discarded on close.
- Packaged owner-session routes expose only the fixed slot status and explicit
  save/delete options and completion. Request buffers are cleared best-effort;
  responses contain no credential bytes or credential-derived value. Status
  responses are marked `Cache-Control: no-store`.
- `Workbench.tsx` has one-time inputs, explicit slot-save review, fresh
  Hello/FIDO, and a separately confirmed delete flow. Inputs are component
  state only, never browser storage, and the screen offers setup controls only
  after the protected packaged status route succeeds. Cancel and completion
  clear the visible values. Credential enrollment is not an invoice authority
  receipt and does not open a write gate.
- The service may compose this fixed slot while its synthetic SQLCipher store
  remains `RealDataImportAllowed=false`. Qualification-write wiring is kept
  separate; no provider request or write was made for this change.

## Qualification boundary and remaining evidence

This is source implementation, not Windows or installed-package qualification.
The exact LocalService token behavior, protected-root ACL, DPAPI behavior across
service restart, atomic replacement/deletion, owner-session denial, packaged
pipe routing, and UI Hello/FIDO lifecycle remain unverified on an approved
Windows runtime. Do not enter credentials until that review and runtime proof
are complete.

The slot does not establish PayPal seller/app authority. The separately approved
composite still needs the owner-reviewed exact app-to-Business-seller and
Invoicing evidence, protected LIPP identity, fresh token app ID/scopes, and
read-only invoice permission receipt. Credential setup alone must not qualify
provider permission or any of the six draft execution gates. The selected
invoice GET and all draft writes remain subject to their existing fail-closed
runtime checks and separate owner consents.

No credentials were entered, no PayPal endpoint was called, and no build or
test was run while authoring this candidate.
