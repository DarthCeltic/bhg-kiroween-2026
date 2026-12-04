The execution-readiness API reads `PayPalScopeChecker.Latest` using the request context. The production implementation resolves the current client fingerprint and reads only the local execution ledger; the API never invokes `Check` or provider transport on this GET route.

When a receipt is present, only its checked time, app-scope booleans, and local evidence digest are attached to the provider-permission gate. Missing configuration, missing receipt, quarantine, and other read failures produce bounded explanations without raw error details. No status transition or gate pass is derived from this receipt.

The Commitments readiness disclosure shows the evidence summary under the still-closed gate. The explicit Sandbox OAuth scope check remains in its separate consented control. Tests assert that readiness calls `Latest` once, never calls `Check`, keeps every gate closed, and omits receipt metadata when no receipt is available.
