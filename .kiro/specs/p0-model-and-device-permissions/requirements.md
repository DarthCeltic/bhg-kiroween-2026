# P0 model and device permissions

## Scope

Add consented local-model discovery and proposal use to the session-only Commitments workbench, and define the capability contract for future OS device access and service disclosure. This feature must not send model prompts before an explicit per-source grant. It does not add a native phone/desktop shell or any external service connector.

## Requirements

### Local model discovery and use

- The owner shall be able to scan the local Ollama service for installed model metadata without submitting a prompt.
- Discovery shall use a fixed loopback endpoint and shall not start Ollama, download a model, contact a hosted model endpoint, or accept a user-supplied model-service URL.
- Only installed local model records with a stable name, digest, and non-zero local size shall be offered. Cloud-tagged models shall be excluded.
- Before inference, BHG shall show the exact source name, source digest, source size, model name/digest, purpose, and local-only destination.
- Inference shall remain blocked until the owner explicitly grants use for that source digest, model digest, and proposal-only purpose.
- The grant shall be session-scoped, inspectable, revocable, and checked again immediately before every inference call.
- The local runtime must receive only the selected source. No event, other source, or unrelated context may be implicitly attached.
- Local proposal requests shall be bounded to 6 KiB of source text and an 8,192-token runtime context.
- Schema-constrained extraction requests shall explicitly disable model thinking; if the local runtime rejects that setting, BHG shall fail closed instead of silently changing generation behavior. Reasoning traces shall not be retained.
- Metadata discovery and generation shall have separate finite timeout budgets. The current desktop target allows 5 seconds for metadata discovery, up to 90 seconds for generation to begin responding, and at most 2 minutes for the complete request. Timeout, runtime-unavailable, incomplete-response, schema-rejection, and clean abstention outcomes shall remain distinguishable.
- A built-in model-quality run shall use only the fixed synthetic corpus, record model/runtime/corpus/build identities and measured latency, GPU, and process memory results, and shall label which server and model-runner processes the memory samples include. The run shall never create a source, assertion, capability grant, provider operation, or external write.
- Model output shall remain an untrusted proposal. Go must validate every returned quote against the exact source bytes and calculate byte offsets deterministically.
- An exact quote alone does not prove that the proposed value is supported by the quote. Go shall compare numeric, currency, date, percentage, and common duration/payment-term markers in a proposal with its exact quote. If a marker is missing, the source span cannot be verified, or the same source sentence contains an explicit negation, withdrawal, or prior-value cue, the UI shall not copy the model value into the owner assertion form; the owner must enter a value manually. These nearby-cue checks are conservative lexical warnings that can miss or overblock context. Marker agreement is lexical consistency only, not proof of meaning, units, entailment, or negation, and owner review remains required.
- No model proposal shall become an assertion or permission without a separate owner acceptance action.

### OS and service permissions

- BHG consent, OS capability permission, and service/account authorization shall remain separate states.
- The current localhost web app may read only a file selected through its file picker. It shall disclose that this uses the browser/OS picker and reads the selected file only.
- Camera, microphone, location, contacts, calendar, clipboard-wide, and email access shall show `not available in this web shell`; no hidden fallback or browser probing shall be used.
- A future native adapter must request each OS permission in context and re-check it before each use. Denial and revocation shall block the operation and leave a graceful alternative.
- Before service disclosure, BHG shall present the destination, purpose, operation, and exact data fields/payload and wait for a separate BHG grant and any required account authorization.

### Current local limits

- No local-model prompt is sent automatically.
- No hosted model, email service, PayPal endpoint, or other external service is called by this feature.
- Grants and model proposals exist only for the process session and disappear on exit.
- Oracle-adoption and exact-model qualification receipts are separate metadata-only service-owner decisions. They do not make model grants or proposals durable and do not permit imported-source inference by themselves. Adoption, qualification, and source-specific use remain fail-closed until the protected owner-authentication store and exact owner actions are qualified.
