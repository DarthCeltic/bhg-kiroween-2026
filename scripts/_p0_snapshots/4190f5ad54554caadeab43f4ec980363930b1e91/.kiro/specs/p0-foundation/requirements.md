# P0 foundation requirements

Status: this foundation baseline was implemented first. The current product-facing slice is described by `.kiro/specs/p0-local-workbench`.

## Scope

Create the local development foundation for BHG. This spec covers the repository shell, separate app shells, and a loopback-only Go process. It does not implement trusted storage, AI extraction, approvals, a payment adapter, or recovery.

## User stories and acceptance criteria

### Local process

As the owner, I want to start a local BHG process so that I can build against a stable loopback endpoint.

- When the process starts, it shall bind to 127.0.0.1 only.
- When GET /healthz is requested, it shall return a small JSON status marked foundation-only.
- When the process receives an interrupt, it shall attempt graceful shutdown.
- The process shall not listen on LAN interfaces or make provider requests.

### Separate applications

As the owner, I want Commitments and Continuity to build as distinct applications against one planned core.

- The two apps shall live in separate repository folders and have independent development ports.
- The apps shall bind their development servers to 127.0.0.1.
- Their current screens shall identify themselves as starter state and disclose that live data and provider functions are absent.
- A combined frontend build shall produce assets that the Go package can embed.

### Project evidence

As a reviewer, I want the P0 manifest to state expected behavior before implementation.

- The manifest shall contain 50 uniquely identified candidate cases across the 10 plan categories.
- Each case shall state an expected outcome, a forbidden failure, an independent oracle, a NOT_TESTED state, and an empty build hash.
- Requirement-index mapping shall remain open until the candidate index and inconsistent ACT labels are reconciled.
