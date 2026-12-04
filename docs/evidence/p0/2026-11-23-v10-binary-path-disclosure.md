# V10 executable path disclosure

- Candidate source: `761c060b0c3e8cc020e2f26349f765c0aced80b7`.
- Private V10 test ZIP SHA-256: `9102f50ca04f4491f9987d5b40c187b158b60c91e741600405dd027a01fa535b`.
- Embedded `runtime/bhg.exe` SHA-256: `89a47c9229425ce295e133b5d8b9763976091ea232a1a8847edf4db026518040`.
- The reviewer found 678 occurrences of the owner's absolute Windows user-profile path prefix in the executable. A local scan of the exact extracted runtime reproduced 678. This is a machine-path disclosure. The review found no evidence of a credential leak; this is not a general secret scan.
- V10 remains private review material and must not be published or redistributed. Its source, runtime, ZIP, browser results, and review images remain unchanged.
- The next substantive Windows runtime build must use the supported Go `-trimpath` option and scan the actual executable bytes from the final ZIP for owner and build-root paths before the package is accepted.
- No standalone package rebuild was made for this finding. The private V10 receipt truthfully sets `machine_local_paths_in_test_zip=true` and records the exact executable, pattern, count, and disposition.
