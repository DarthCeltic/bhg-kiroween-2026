# Exact-action proof binding for assertion-resolution events

Date: 2026-11-02

Status: in-memory engineering component; not a P0 pass, not owner-adopted, and not production WebAuthn qualification.

## Implemented behavior

- `POST /api/v1/assertions/resolutions` has its own exact-owner-action route policy. The route checks that the qualified security boundary is available, then the handler builds the canonical action from the choice and the sorted complete claim snapshot. It cannot fall back to the generic request-level authorization method.
- The injected exact-action authorizer must return an `authority.VerifiedOwnerAction` whose digest matches that action. The challenge lifecycle now requires the authenticator verifier to return a credential identifier; only its SHA-256 fingerprint is exposed.
- The event stores the action digest, one-use challenge ID, credential fingerprint, and verification/expiry times. The evidence store rejects malformed, expired, future, or reused challenge records in this process. These fields are included in the event digest and session history chain.
- The Workbench updates owner-choice history after a successful response and shows the verification time plus shortened credential/challenge references. Historical events without this field are labeled as legacy.
- API contract version is 17. This changes event response JSON; the frontend rejects a running core with an earlier contract version.

## Verification scope

The focused tests cover exact payload/evidence binding, claim-order canonicalization, mismatched proof rejection, missing exact-action authorization, missing credential identity, challenge replay, challenge lifetime, and event challenge reuse. Test authorizers use synthetic credentials and an in-memory challenge store.

## Limits and gates

- The normal unpackaged `bhg` runtime still has no qualified sensitive-action authorizer, so this route remains unavailable there.
- No production Windows WebAuthn, authenticator enrollment/recovery/revocation, trusted display, signed package, broker IPC, same-user protected-state boundary, or durable challenge/event transaction is implemented by this component.
- The credential fingerprint and challenge metadata are not independently verifiable from the event alone. The process-local history digest is not a signature, durable audit record, or rollback-resistant witness.
- Owner resolution still leaves all claims intact and does not establish truth or legal authority, clear a conflict, or authorize invoice operations.
- The adopted requirement index and frozen manifest are unchanged. Candidate row mappings, synthetic oracles, and test mappings remain unadopted; all 50 P0 rows remain `NOT_TESTED`; the mapped suite and provider calls remain disabled.
