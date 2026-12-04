# Workbench source-bound grant note

**Base:** `f2e0cd93f801321cda9691b5ffed58c5988b7b7b`

**State:** source and documentation correction only; no grant, inference, test, or build was run.

The current Commitments Workbench button **Load Northstar V1 · USD 400** imports the 148-byte Northstar agreement with SHA-256 `0f9b9faf28e4766769629e89a06faa6193f2a55556cfc250da26455a6c98c01a`. The source-import service returns a fresh source ID; the UI reads that ID and digest back from the selected source. The exact saved passage shown for the owner decision is `USD 100 per hour` at bytes `[56,72)`.

The Models & access card now shows that byte-validated passage with the live source ID and SHA-256. It withholds grant creation and analysis until the saved passage matches the exact currently loaded source text. Changing the passage clears pending consent so Owner must review the displayed quote before consenting again. The one-use grant remains bound to the full selected source ID/SHA-256, and analysis sends the full source text shown in the card; the saved quote is a review cue, not a passage-only grant. The existing model digest, `propose_source_grounded_terms` purpose, loopback Ollama destination, five-minute expiry, one-use behavior, untrusted status, and owner consent remain unchanged.

The separate `rate-and-scope` evaluation fixture remains an 80-byte corpus case with SHA-256 `73dbff131a1dc339af21fa63ddc0d8443d6e96448b8aff871ab4b28a3330852d`. It is not loaded by the Northstar V1 Workbench button and is not substituted for the source in this grant card. Owner's source/model/purpose decision is pending; no grant has been created and the model remains not qualified.

The one-source consent card now follows the actual Workbench route and distinguishes the Northstar V1 proposal from the separate 52-case benchmark/oracle-adoption decision. Neither change adopts the oracle or enables live inference, Gmail, or protected writes.
