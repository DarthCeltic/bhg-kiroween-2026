# Watch source comparison design

## Runtime shape

The feature uses the existing `internal/evidence.Store`, the existing same-origin loopback API, and the Commitments workbench. No new service, database table, scheduler, model, or provider adapter is introduced. Sources, spans, assertions, and history remain process-memory-only.

## Comparison flow

1. The owner imports or selects two retained source snapshots in Commitments and selects which source is the baseline.
2. The UI issues a read-only `GET /api/v1/sources/{sourceID}/compare/{comparisonID}` request.
3. The evidence store checks that both source identifiers exist, differ, and still match their recorded content digest and byte length.
4. The store reports `unchanged` for equal verified SHA-256 values and `changed` otherwise.
5. The store walks accepted assertions that directly reference the baseline. It validates each span against baseline bytes, caps results at 100 assertions, and skips exact matching for quotes larger than 2 KiB.
6. For bounded quotes it uses exact byte search in the comparison bytes and reports `missing`, `unique`, or `repeated`. Only a unique match receives an offset.
7. The API returns summaries and bounded assertion observations, never full source text. The UI renders the limitations beside the result. An explicit disclosure can load source detail for a side-by-side inspection.

## Trust and failure behavior

The route stays behind the existing fixed loopback Host and Origin protections. The GET operation appends no history and writes no state. Missing and same-source inputs fail with an error. Digest drift fails closed. Invalid spans and over-limit quotes remain unresolved statuses; they do not become matches. Source text remains untrusted. The comparison has no authority to establish source lineage, semantic meaning, support, truth, freshness, impact, or an automatic hold.

## Verification

Store tests cover changed/unchanged bytes, missing/unique/repeated quote status, UTF-8 span validation, same/missing source errors, quote-size and row caps, and no history mutation. API tests cover the local route, Host/Origin behavior, missing source, read-only behavior, and the absence of full comparison text. Frontend compilation checks the selected-pair UI. A live browser review should use synthetic source bytes and record separately whether import, comparison, and side-by-side inspection were actually exercised.
