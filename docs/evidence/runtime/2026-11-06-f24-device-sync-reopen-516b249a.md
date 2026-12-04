# F24 synthetic device sync recovery after SQLCipher reopen

## Identity and setup

- Branch: `codex/gmail-adapter-integration-20261104`
- Exact tested commit: `516b249a8f908cfb254ad49cf3edf97085199707`
- Test: `TestSyntheticFamilyDeviceSyncAPIReopensRedactedReceiptAndRevokedDenial`
- Toolchain: Windows/amd64, Go 1.27.2, pinned SQLCipher 4.20.0 prefix `<local-dev-root>\BHG-research\overnight-2026-11-06\sqlcipher-prefix-candidate`, MSYS2 UCRT64 `C:\msys64\ucrt64`.

## Behavior and result

The tagged API test uses two synthetic adults with separate compartments and two synthetic devices. It writes one exact version-2 item update, serves the exact sync batch to both device records, and acknowledges the reviewed batch so each cursor reaches 2. It rejects a stale offline write without revealing its content, records a redacted operation receipt, revokes device B, and closes/reopens SQLCipher.

After reopen it recovers the same item/version, both device cursors, device A as active, device B as revoked, and the unchanged redacted receipt. Device B's change-read, sync-write, and ack requests receive content-free HTTP 410 denials. A second adult cannot read the device changes. The candidate remains `synthetic-only-unqualified` and `RealDataImportAllowed=false`. The focused tagged test, tagged API vet, `gofmt`, and `git diff --check` passed.

## Qualification limits

This is synthetic API/store evidence. It does not establish physical device identity, native phone pairing/transport, installed service recovery, or sync between actual devices. The current device record has no expiry field; this test proves revocation behavior and does not create an expiry policy. Hosted Build and Test and Text Integrity for this pushed commit failed before any job steps under the existing Actions account restriction.
