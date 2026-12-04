# Watch Catalyst inventory example requirements

## Scope

Add a bounded Catalyst Center inventory example to the normal Commitments Watch workspace. It supports two separate paths: comparing two owner-selected synthetic timepoints, and making one explicitly authorized, read-only inventory request through BHG to the fixed Cisco Catalyst Center Always On sandbox. This is a narrow private candidate, not a general Cisco connector.

## Requirements

### Synthetic source comparison

- The Watch panel shall accept exactly two owner-selected JSON records or the bundled original synthetic pair.
- The parser shall reject malformed JSON, repeated object keys, unknown fields, invalid values, and records over 4 KiB before making any source import request.
- The accepted record schema shall contain exactly four fields: family, softwareVersion, observedAt, and sourceScope. The source scope shall describe the bounded read-only device-list operation and retained fields.
- The parser shall accept a mapped record object as well as JSON text so the later live adapter can reuse the same validation.
- The importer shall discard original filenames and raw JSON, generate local schema/version/citation provenance, and send only normalized Markdown through the existing BHG session source route.
- The importer shall use returned local source IDs to call the existing source comparison route, read each exact stored source back, and verify the digest and normalized text before showing a result.
- Each synthetic observation shall expose product family, software version, observation time, source scope, documented API contract version, and an inspectable upstream citation.
- The synthetic comparison shall show retained field changes and the exact stored source line for each side. It shall not claim that a live device changed.
- The panel shall state that synthetic origin is owner-declared rather than independently verified.

### One live inventory read

- The panel shall clearly distinguish a direct BHG sandbox read from the synthetic import path and require a one-time in-app authorization action.
- The browser shall send credentials only in the local BHG request body. It shall clear both input fields after the attempt and shall not store credentials or tokens in browser storage, session sources, exports, or logs.
- The execution plane shall authenticate once only at the exact versioned Cisco Always On origin `https://sandboxdnac2.cisco.com:443`, keep TLS certificate verification enabled, refuse redirects, and make exactly one inventory GET with limit=1. It shall reject any other origin and shall not retry.
- If TLS verification fails during token authentication, BHG shall report that no credentials or inventory request were sent. If TLS fails during the later inventory GET, BHG shall report that credentials were already sent in the successful authentication phase and that the inventory request was not sent over the unverified connection. Both phases fail closed, remain redacted, and never disable verification, add a trust root, or fall back to another host.
- The live response shall include an explicit response array containing zero or one device. An empty array is a successful zero-record result with a receipt and no imported source. A missing or null array, malformed response, or more than one device is rejected as an invalid bounded response.
- A one-device response shall project only family and softwareVersion from Cisco. BHG shall add its observation time and fixed source scope. Device identifiers, hostnames, addresses, serial numbers, and other provider fields shall be discarded.
- The redacted receipt shall record the documented API contract version separately from the provider response version field, when present. It shall identify the single inventory request, projected count, read-only boundary, and absence of retained credentials, writes, and raw response.
- A successful one-device result shall be imported as one normalized local session source and read back by its exact source ID, digest, and text before display.
- A single live observation shall never be compared with another live device or presented as a historical change. Only the two synthetic timepoints demonstrate an A-to-B comparison.
- The panel shall retain each last-good live observation together with the exact receipt that produced it after an empty response, malformed input, denied access, an invalid response, or disconnection. A later valid empty response shall show its zero-result receipt separately and shall not replace the receipt displayed with the retained observation. It shall not retry automatically.
- If no live inventory observation has ever been successfully imported in the current session, the panel shall say so explicitly.
- All source import and live read routes shall retain their installed owner-verification gates. The Catalyst route shall not call the provider when the owner gate refuses the request.
- The panel shall describe normalized source content as session evidence and current panel state as page memory. Durable history and protected personal-data readiness remain separate qualifications.

## Deferred

Durable observation history, Windows Hello qualification, persistent personal data, additional Cisco integrations, and every Cisco write operation are outside this example.
