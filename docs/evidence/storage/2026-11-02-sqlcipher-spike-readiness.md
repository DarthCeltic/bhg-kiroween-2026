# SQLCipher spike readiness

Date: 2026-11-02

## Scope

This was a source and toolchain readiness check only. It did not modify BHG's dependencies or production storage, copy third-party source into the repository, build SQLCipher, or enable durable Continuity.

## Pinned source

- Upstream repository: [sqlcipher/sqlcipher](https://github.com/sqlcipher/sqlcipher).
- Tag: `v4.20.0`.
- Checked-out commit: `355d4db92d3404e71faa8088d071a71d767807f4`.
- The tag contains a PGP signature by the release author, but local `git verify-tag` could not validate it because the signing public key is absent. This check is not a verified signature claim.
- The checked-out source carries `LICENSE.md` and `LICENSE.txt`; BHG's third-party intake remains case by case and no dependency disposition was approved here.

## Host readiness

Available: Go `go1.27.2 windows/amd64`, MinGW GCC, MinGW make, CMake, and Python.

Not available on `PATH`: MSVC `cl`, `nmake`, `msbuild`, Tcl `tclsh`, OpenSSL, Unix `make`, or `sh`. The pinned checkout has C sources and a Windows MSVC makefile, but no generated SQLite amalgamation. Its documented build requires SQLCipher codec/temp-store configuration and a supported cryptographic provider. The available toolchain therefore does not currently provide a reproducible Windows build path for the pinned source.

## Result and next gate

- No SQLCipher C library or Go driver was built or runtime-identified.
- SQLite SEE was not built: its source license is paid and no license procurement was authorized for this spike.
- The SQLCipher and SEE feasibility task remains open. A future spike needs a pinned, clean-checkout Windows toolchain and provider, dependency/license review, exact runtime cipher identity, and the required WAL, backup/restore, wrong-key, tamper, transient-file, and key-wrapping checks.
- No engine was selected. The production `modernc.org/sqlite` driver and migration 0001 are unchanged. Continuity remains process-memory-only.
- Product sequencing still places the PayPal draft/readback/reconciliation vertical before storage qualification; this readiness note does not reorder that plan.
