# Private rights and package notice map

Status: private evidence and package-planning note. This is not a public release, legal opinion, contest clearance, license compatibility determination, or package-content verification.

## Audit boundary

- C worktree: `codex/20261109-c-family-recovery-8b7aa744`, source tip `398a36bdd778be8c64ed76ad3021cecc0a8f71b1` before this documentation change.
- The Go module files, Windows AppHost project, NuGet lock file, package script, and root `LICENSE` match the inspected product baseline `fd6f2b24`. The only tracked difference in that comparison was `THIRD_PARTY.md`.
- This audit reads the current source inputs and existing local package/module caches. No package was built or inspected. The C worktree has 198 dirty rows, all under `internal/experience/ui/static/`; none are included in this note or modified here.

## Seasonal art provenance and current bundle boundary

Five source PNGs have been redrawn with the hand-authored `assets/brand/seasons/generate-bhg-seasonal-art.ps1` script. The script draws shapes/paths and reads no source image, font, package, network resource, or reference artwork. Generator SHA-256: `61FA6827CA9384A7DEB9835867B1C75AF597E5EDB180E35D7CF8FC34D60C7309`. These replacements do not change the shared BHG mark or typography. The hand-authored source and hash records do not substitute for an independent originality opinion, brand approval, or contest-rights decision.

| Source asset | Current source SHA-256 | Historical static asset SHA-256 observed in C's dirty app bundles |
|---|---|---|
| `assets/brand/seasons/bhg-classic.png` | `0D87A114F8A0280F7FEF97BD2CB4197913F3D2ECB1A619AE21C313C3C152D2BC` | `520DA66E63FD48E06752C1C34E962DE1494B356580148D5EE04119BCDAC37994` |
| `assets/brand/seasons/bhg-halloween-mist.png` | `4423BFC9B5556796A3B17F8A38E7051624E9DC05C5BD77AC680A2940CF77C67D` | `798FAA1CCFD4A59CC01EABAC3D78B888A366E156766E9198E99330385214D3D2` |
| `assets/brand/seasons/bhg-veterans-bolt.png` | `DDA0F22BCA4D31FF3C4070B186A5D113B4193CBC92674AAD18E767594D859724` | `4CF25B3A47DD23A56F934B3D6B1376A21BEC495A1BF24A63EF3F96F262A57007` |
| `assets/brand/seasons/bhg-thanksgiving-autumn.png` | `34A049AB3C55C33CAEE4A621B4ECB00604D9F21C78E583FC7C9CE3003920ADE9` | `2D65D18156FDE3408B272C3CD1DD21164B5B2A6B211C4657377BCA7CC6198F17` |
| `assets/brand/seasons/bhg-christmas-evergreen.png` | `BBED6E95E7F53F9F497D160AF5FBA29416DD59A82EBBCE8E07AF7EDFEBE72ECA` | `5929BCF196A4D2ED2A48CB90D4B71FF611A99B749B5D380884C409A0CC0095E6` |

The five stale seasonal bytes were observed in C's dirty generated-static directories at the audit boundary above. They matched the previous ImageGen hash set recorded in `THIRD_PARTY.md`, not the source PNGs. This describes that C worktree only; the 198 dirty static rows were not copied into the delivery candidate. The old OpenArt archive is not present in that C checkout; its prior hashes are recorded in `THIRD_PARTY.md`, so this audit did not re-open or independently compare the archive.

## Later delivery-candidate bundle check

The guarded build of delivery candidate `9ef444f53aea04e181596eae1f3e02741f0d22f6` regenerated both embedded apps. All five seasonal PNGs in each app's static bundle matched the corresponding authored source PNG byte-for-byte by SHA-256 (ten source/bundle pairs). `verify-local-qa.ps1` also passed exact length and SHA-256 checks for 167 Commitments assets and 7 Continuity assets. This supersedes the historical C-worktree bundle observation for the delivery candidate. It establishes which bytes the private QA build served; it does not establish an independent originality opinion, brand approval, public contest rights, or package inclusion.

## Go broker and service dependencies

The exact target `go.mod` graph has 29 modules. Every exact version was present in the existing `GOMODCACHE`; each cached `.ziphash` matched the corresponding module/version `h1:` entry in the target `go.sum`. The root license files are locally available at the module cache path for each exact version. Retain the full upstream text; do not substitute this summary for the files.

| License text family observed | Pinned modules |
|---|---|
| MIT-style text | `github.com/Microsoft/go-winio v0.6.4`; `github.com/fxamacker/cbor/v2 v2.9.4`; `github.com/dustin/go-humanize v1.1.0`; `github.com/go-viper/mapstructure/v2 v2.5.0`; `github.com/golang-jwt/jwt/v5 v5.3.1`; `github.com/google/jsonschema-go v0.4.3`; `github.com/mattn/go-isatty v0.0.24`; `github.com/ncruces/go-strftime v1.1.0`; `github.com/philhofer/fwd v1.2.0` (`LICENSE.md`); `github.com/segmentio/asm v1.1.3`; `github.com/segmentio/encoding v0.5.4`; `github.com/tinylib/msgp v1.6.4`; `github.com/x448/float16 v0.8.4` |
| BSD-3-Clause-style text | `github.com/go-webauthn/webauthn v0.18.2`; `golang.org/x/sys v0.49.0`; `modernc.org/sqlite v1.61.0`; `github.com/go-webauthn/x v0.3.1`; `github.com/google/uuid v1.6.0`; `github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec`; `github.com/yosida95/uritemplate/v3 v3.0.2`; `golang.org/x/crypto v0.57.0`; `golang.org/x/oauth2 v0.35.0`; `golang.org/x/sync v0.24.0`; `golang.org/x/time v0.15.0`; `modernc.org/libc v1.79.0`; `modernc.org/mathutil v1.7.1`; `modernc.org/memory v1.12.1` |
| Apache-2.0 text | `github.com/google/go-tpm v0.9.8` |
| Mixed / transition text | `github.com/modelcontextprotocol/go-sdk v1.8.0`; retain its full LICENSE and do not reduce it to one SPDX label because it documents the MIT-to-Apache transition and mixed contributions. |

Additional module-cache notices to preserve until import/build-tag applicability is resolved: `golang.org/x/sys`, `golang.org/x/crypto`, `golang.org/x/sync`, and `golang.org/x/time` each include `PATENTS`; `github.com/go-webauthn/x` contains nested `revoke/LICENSE`, `crypto/blake256/LICENSE`, and `crypto/secp256k1/LICENSE`; `github.com/segmentio/encoding` contains `json/fuzz/LICENSE`; `modernc.org/libc` contains a `testdata/.../crlibm/COPYING`; `modernc.org/mathutil` contains `mersenne/LICENSE`. The test/fuzz component reachability was not mapped. A conservative package notice set can include these nested texts pending that review. No standalone root NOTICE file was found in the scanned Go module graph.

`THIRD_PARTY.md` currently enumerates five direct Go modules and omits direct `github.com/fxamacker/cbor/v2 v2.9.4`; its table is not a complete package notice set. The Go package source should include the full root license for all 29 pinned modules and any applicable nested notices.

## Windows app and native protected-storage inputs

| Input | Package use | Existing notice source and status |
|---|---|---|
| BHG project | App code | Repo root `LICENSE` (Apache-2.0). Include a copy with the app. |
| `Microsoft.Web.WebView2 1.0.4314.35` | Referenced control assemblies and copied `WebView2Loader.dll` | NuGet cache package includes `LICENSE.txt` (SHA-256 `0af8f1b807512aae39c2ac1aa4d0cae65cabecb6fd554b8439a5162a0d6eca55`) and `NOTICE.txt` (`106423785c5b7eba0a8e61d1837f2132e9c828e20ad530f565d981c1df60dd90`). The cached `.nupkg` SHA-512 Base64 matches `packages.lock.json` `contentHash`. Retain both exact package files; the notice includes third-party ANTLR3.Runtime 3.5.2-rc1 and StringTemplate4 4.0.9-rc1 BSD-3-Clause texts. |
| .NET WinForms/runtime | `net10.0-windows`; package script uses self-contained `win-x64` publish | Local .NET root `LICENSE.txt` SHA-256 `7f6839a61ce892b79c6549e2dc5a81fdbd240a0b260f8881216b45b7fda8b45d` and `ThirdPartyNotices.txt` SHA-256 `deb4427a295e1ed474b0d81c5a0d972c1b550b9a715cda939cdfa9236b1b418f` exist. Target has no `global.json`; exact SDK/runtime selected for a package is not pinned by this source. Capture the actual publish SDK/runtime and use matching legal files. |
| SQLCipher CE 4.20.0 and SQLite 3.54.1 | SQLCipher static library linked into the tagged broker build | Repo files `storage-spikes/sqlcipher-4.20.0/licenses/SQLCIPHER-LICENSE.md`, `SQLITE-LICENSE.md`, and `AUTOSETUP-LICENSE.md` are available. SQLCipher and SQLite texts apply to the linked engine; autosetup is build-time unless source is redistributed. |
| OpenSSL 3.6.5-1 | `libcrypto-3-x64.dll` copied into the tagged MSIX by `scripts/build-windows-msix.ps1` | Existing MSYS2 UCRT64 license file `share/licenses/openssl/LICENSE` contains the Apache-2.0 text (SHA-256 `7d5450cb2d142651b8afa315b5f238efc805dad827d91ba367d8516bc9d49e7a`). Include with the runtime DLL. |

The current AppHost project/script does not explicitly stage or require the root license, Go license set, WebView2 package license/notice, .NET notices, SQLCipher/SQLite notices, or OpenSSL license. No resulting MSIX was built or inspected in this lane, so no package notice inclusion is verified. The OpenSSL row in `THIRD_PARTY.md` says it is not packaged, but the current script copies and hash-verifies it; that statement is stale and needs correction before release.

## Required follow-up before package or public release

1. Add explicit staging and required-file verification for the package notice set; bind the notices to the package inputs in the build manifest.
2. Record the actual self-contained .NET SDK/runtime selected for the package and include its matching legal files.
3. Resolve Go nested-license applicability against the actual build tags/import closure, or conservatively include the nested texts.
4. Rebuild the two apps only under the shared guard, then verify their asset hashes and rendered UI. The current dirty static bundles retain old ImageGen bytes.
5. Keep software notice coverage separate from artwork originality/brand rights, contest eligibility, upstream source provenance, owner package signing, and publication approval. None is cleared by this map.
