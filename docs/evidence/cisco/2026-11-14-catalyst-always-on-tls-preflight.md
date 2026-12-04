# Catalyst Center Always On TLS preflight — 2026-11-14

## Reported observation

A ROG-host handoff reported one standard Windows TLS handshake to the version-matched Always On origin `sandboxdnac2.cisco.com:443`, using default certificate validation. TCP connected, then TLS verification reported both a certificate name mismatch and certificate-chain errors. The handshake stopped before any HTTP request was sent.

The handoff reports zero HTTP requests, zero credentials, and zero inventory queries. It did not use the BHG adapter and is not a BHG read receipt. This note records that reported preflight and does not independently reproduce or qualify it.

## Consequence

Do not retry with credentials, disable certificate verification, add an unverified trust root, switch to the unassigned unnumbered host, or claim an inventory observation. The adapter remains pinned to the documented 2.3.7.6 host and fails closed on certificate verification. A future read requires a correctly named, trusted Cisco endpoint or a validated connection under the same strict product transport.

The version-matched public API reference remains a schema/example citation; it is not evidence of live sandbox inventory. The earlier BHG owner-gate attempt returned HTTP 409 before credentials were entered and made no provider request. These are separate outcomes.

## Adapter failure phases

The local adapter models authentication and inventory as separate transport phases. A certificate failure before token authentication means no credentials or inventory request were sent. A certificate failure during the later inventory GET occurs after the authentication request has already sent credentials to the configured origin; the adapter must say so and must not claim those credentials were never sent. The inventory GET then fails TLS before an HTTP request is delivered. A deterministic mock-transport test covers this second sequence without contacting Cisco. These are implementation checks, not live provider evidence.
