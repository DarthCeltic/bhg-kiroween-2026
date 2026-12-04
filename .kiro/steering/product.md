# Product steering

BHG is a user-owned context and authority plane. Its core should serve separate applications while keeping the owner in control.

The product rule is: AI models propose; deterministic code disposes. The system should tie approvals to current source-linked terms, explain why an action is permitted, and verify results or keep uncertainty visible.

## Experience rules

- Build the user workflow with the capability, not after it. If a process is repeated, consequential, needs review, or has meaningful status, surface it in the product UI rather than requiring a terminal command or hidden manual step.
- For every action, make the purpose, inputs and sources, destination, permission state, current result, and next safe step understandable. Explain what is blocking progress and how the owner can resolve it.
- Design empty, loading, ready, blocked, revoked, failed, and UNKNOWN states. Update the view when evidence, permissions, provider state, or the active seasonal edition changes.
- Put the user's decision and next action first. Keep technical evidence, provenance, and receipts available for inspection without forcing every detail into the main flow.
- Build responsive layouts and check the actual rendered app at the intended screen sizes. Keep screenshot evidence for major UI milestones; report browser or host limits when a visual check cannot run.

Preserve these boundaries:

- Provenance records where information came from; it does not prove that the source is true.
- A local hash is an integrity aid, not independently authenticated proof.
- Unknown provider outcomes remain UNKNOWN. Never retry an ambiguous write automatically.
- Draft creation, sending, and payment are separate actions with separate approvals.
- No model score or combined confidence measure grants permission to act.
- Build only with synthetic sample data. Never put real personal data or credentials into fixtures, prompts, logs, or public assets.

The seasonal pages remain presentation previews. The Commitments local workbench demonstrates session-only UTF-8 source import, exact passages, owner-accepted assertions, and synthetic event-to-wake session initialization. General Continuity notes and plans use the local core process for an in-memory session. The packaged synthetic acceptance runtime may additionally retain only the fixed cited community-room note and its one fixed correction in an isolated SQLCipher candidate row; it must label that readback unqualified, and it must reject general or private notes. Both apps must disclose which data is process-only and which synthetic candidate record is retained; no screen may imply that the candidate is a qualified personal-data vault. They must not imply that live email, a running agent runtime, trusted AI, PayPal dispatch, approvals, or reconciliation already work.
