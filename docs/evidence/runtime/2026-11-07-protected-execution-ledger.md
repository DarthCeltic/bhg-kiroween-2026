# Protected execution-ledger runtime composition

## Finding

The packaged Windows service started its execution ledger through the shared runtime constructor. For a nonempty service data root, that constructor called the development SQLite opener and placed execution.db directly in the service root. The personal Passport vault separately used the SQLCipher protected-store opener, so protecting the vault alone did not protect the product's execution ledger.

## Repair

- Packaged Windows service startup now supplies a dedicated execution-ledger opener.
- The product opener is available only in the Windows CGo build tagged bhg_sqlcipher. The untagged Windows build returns an explicit unavailable-dependency error and cannot use the development SQLite path.
- The product ledger is placed in a dedicated service-owned directory, uses SQLCipher 4.20.0 with a purpose-specific DPAPI-wrapped key envelope, and uses the service runtime marker root.
- Existing legacy execution files, plaintext SQLite headers, incomplete state, and unexpected files are refused without replacement or deletion.
- The disposable Windows LocalService probe now opens and verifies this ledger before and after its service restart, and its same-user peer checks ledger directories, key, database, and SQLite sidecars for denial.

## Verification evidence

- Serial repository Go tests passed: go test -p 1 ./... -count=1 -timeout=300s.
- Tagged SQLCipher tests passed for storage/sqlcipher, windowscredentialstore, windowsprotectedstore, privatepersonal, execution, experience/api, and cmd/bhg with the pinned SQLCipher prefix and MSYS2 UCRT64 compiler/linker flags.
- Tagged vet passed for windowsprotectedstore, privatepersonal, experience/api, cmd/bhg, and windowsisolation. The Windows isolation probe compiled with the SQLCipher tag; its LocalService acceptance test was not run on this developer process.
- The product-runtime regression proves an injected protected-ledger failure is retained as unavailable and creates no plaintext execution.db. Protected-store unit tests cover purpose-separated key-envelope parsing, SQLCipher close/reopen, wrong-key refusal, legacy-state preservation, and ordinary-identity denial before creating files.
- Commitments UI tests passed 983/983 and the frontend build passed. The UTF-8/LF gate checked 1,743 files. The Python text regression suite passed 186 tests. The Vite build reports the existing 645.72 kB main-chunk advisory.

## Acceptance limits and next step

This is code and component evidence. It does not prove that an installed package launched the service as LocalService, that a real authenticator verified the owner, or that a Passport item and citation survived an installed UI/broker/service restart. Same-user boundary tests in the LocalService probe and all product acceptance remain pending the exact-head hosted workflow.

The next exact proof is: run the private Build and test workflow with owner qualification enabled; require the LocalService positive Passport save/restart/recovery and same-user denial evidence; use only a successfully retained same-run signed owner bundle on an authorized disposable Windows host; complete the physical Windows Hello/FIDO walkthrough in the private owner-ceremony runbook. Do not install an unsigned local package or use a software authenticator.

Real-data Passport and Gmail stay disabled while storage is synthetic-only and unqualified. Provider dispatch, invoice sending, and payment recording stay disabled.
