# F22 synthetic dual-adult approval mount contract

Status: isolated component/client seam only. The routes below are a proposed mount contract; they are not registered in the current API router. The existing `/device-approvals` route remains a same-owner, two-device rehearsal and must not be presented as this flow.

The component is `apps/commitments/src/components/FamilyDualAdultApprovalScreen.tsx`. It requires an injected `FamilyDualAdultApprovalClient` with separate requester and approver session clients. The component does not collect or assert authenticated adult identities. The host must bind each client to the correct authenticated session; a client-supplied adult ID is never an authentication claim. Current identity infrastructure does not yet qualify two real adult sessions.

Every route must use the sensitive owner authorization and verified adult principal boundary after that boundary supports distinct adults. The authenticated principal supplies the acting adult ID to the domain evaluator. Device IDs identify synthetic registry records only; they do not prove device possession. Responses should be `Cache-Control: no-store` and must not expose a challenge to a third participant (return a content-neutral not-found response).

## Proposed routes

Base path: `/api/v1/family-sharing/v1/dual-adult-approvals`

| Method and path | Session | Request JSON | Success JSON |
| --- | --- | --- | --- |
| `POST /dual-adult-approvals` | Requester | `contract_version`, `approver_adult_id`, `requester_device_id`, `approver_device_id`, `item_compartment_id`, `operation_id`, `item_id`, `base_version`, `expected_content_sha256`, `purpose`, `proposed_title`, `proposed_body`, `confirm_exact_action` | `201 { contract_version, approval }` |
| `GET /dual-adult-approvals/{approvalID}` | Either exact participant | No body | `200 { contract_version, approval }`; third adult and unknown ID have the same not-found response |
| `POST /dual-adult-approvals/{approvalID}/approve` | Approver | `contract_version`, `approver_device_id`, `action_sha256`, `confirm_exact_action` | `200 { contract_version, approval }` |
| `POST /dual-adult-approvals/{approvalID}/cancel` | Either exact participant | `contract_version`, `actor_device_id`, `action_sha256`, `confirm_exact_action` | `200 { contract_version, approval }` |
| `POST /dual-adult-approvals/{approvalID}/revoke-consent` | Consent owner | `contract_version`, `actor_device_id`, `consent_id`, `confirm_exact_consent` | `200 { contract_version, approval }` |
| `POST /dual-adult-approvals/{approvalID}/consume` | Requester | `contract_version`, `requester_device_id`, `action_sha256`, `confirm_exact_action` | `200 { contract_version, receipt }` |

Use `bhg.family-dual-adult-approval.v1` for each `contract_version`. Do not put requester adult ID or approver's acting adult ID in mutation bodies: resolve the acting adult from the authenticated session. The selected `approver_adult_id` on preparation names the intended synthetic item owner and must be checked against the exact item compartment and approver device record. Approval and consent revocation must use the distinct approver session.

The response `approval` follows `agentcontext.FamilyDualAdultApproval`, including both adult/device/compartment IDs, purpose, operation/item/base version, expected content digest, proposed text, action digest, participant consents, expiry, and state. The UI client recomputes the action digest using the Go JSON field order and blocks a response that does not match. The `receipt` follows `agentcontext.FamilyDualAdultApprovalReceipt`; it contains only participant, operation/item/version, action digest, and consumed time metadata. `Consume` records a one-use synthetic receipt only; it does not update the Passport item or call a provider.

Recommended response mapping: malformed or unconfirmed request `400`; wrong participant/device `403`; unknown or nonparticipant read `404` with the same response shape; stale item, state conflict, or replay `409`; expired, cancelled, or revoked challenge `410`; unavailable identity/store `503`. The mounted handler must map the evaluator's errors explicitly and must not trust status or role claims in the request body.

## Qualification boundary

The evaluator is process-memory only and is not serialized by the privatepersonal store. The component is not mounted by Workbench, does not verify that the two injected clients have distinct authenticated sessions, and does not prove real adult identity, device possession, custody authority, durable expiry/revocation, restart recovery, or a changed Passport item. No provider-write capability exists in this flow. Keep this as synthetic contract evidence until the identity, role, qualified-store, and owner-policy gates are closed.
