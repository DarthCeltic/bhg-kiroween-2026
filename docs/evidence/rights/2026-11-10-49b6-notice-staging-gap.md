# Private third-party notice manifest gap: 49b6f19e

## Scope and source pins

Read-only notice-input review of candidate `49b6f19efff02f8885a9fd462b266828cb4f579b` on 2026-11-10. Worktree: branch `codex/20261110-c-notice-manifest-49b6f19e`. No source assets, lockfiles, caches, static bundles, or package inputs were changed. No build, test, package, publish, or external action was run. `GOMODCACHE` was not read, written, moved, or cleaned in this pass.

The pinned inputs match the earlier private inventory hashes:

| Input | SHA-256 |
|---|---|
| `package.json` | `C6DBF9417BF15EA4E448955029DA445624D988F75BCCA6F221F6230CF211BB06` |
| `package-lock.json` (lock v3) | `F4F0A25633738837B6EAED957FA64029718ECF8A603CFEB6A5FA1EE9EC057F5B` |
| `go.mod` | `76C0D19BF9EA6EF18CABACFDACF0825E721A9B69955E59BE58513A1C6633BFDE` |
| `go.sum` | `50E901B45C57F8686A58D9D946CD3B6615A7299116CCA98D841378B5279960E5` |
| `packaging/windows/BHG.AppHost/packages.lock.json` | `2B77A5882FA898221268D90D3D85AAF84FB89719B2A83334C0CD5ED12919A0BA` |

The repository tracks root BHG `LICENSE`, `NOTICE`, and `THIRD_PARTY.md`, plus the optional SQLCipher, SQLite, and autosetup license texts under `storage-spikes/sqlcipher-4.20.0/licenses/`. These are source inputs, not a third-party package notice bundle. The current checkout has no `node_modules`, no tracked `.msix`, and no `global.json`. No license/notice files are tracked under the embedded static apps. The Windows package script has no explicit third-party notice staging; its relevant copy directives are for `libcrypto-3-x64.dll` and the build manifest.

## Exact missing inputs

| Notice family | Missing source/evidence needed for deterministic staging |
|---|---|
| Go modules | The current lock pins 29 modules (6 direct, 23 indirect). The prior private audit records that each exact module version and a root license text were present in `GOMODCACHE`, but this pass did not inspect that cache and the checkout does not track those 29 license bytes or their individual SHA-256 values. The prior audit also lists nested notices in `github.com/go-webauthn/x`, `github.com/segmentio/encoding`, `modernc.org/libc`, and `modernc.org/mathutil`; it leaves compiled-import applicability unresolved. `THIRD_PARTY.md`'s direct-module table also omits the direct pin `github.com/fxamacker/cbor/v2 v2.9.4`. |
| npm runtime | The lock pins exact package versions and integrity values, but does not contain license text. `node_modules` is absent, and no npm package license texts are tracked. A prior bundle review identifies React 19.3.1, React DOM 19.3.1, and scheduler 0.28.0 as the embedded MIT runtime; the full texts are not staged here. Package-lock metadata covers 68 of 70 non-workspace entries, not the actual text or final embedded dependency closure. |
| WebView2 | The lock pins `Microsoft.Web.WebView2 1.0.4314.35` with content hash `x5MFf2W03xueU1mMNvivXfHSsQ+ODo7vJ36qw/dLtU5Gs+8d7+7N7zzmNNDoT3ffosmcvZNBtUnlzyiDUuBkSQ==`. The prior private audit records cached `LICENSE.txt` and `NOTICE.txt` hashes, but neither file is tracked or staged in this candidate. |
| .NET host | The source has no `global.json`, and multiple SDK/runtime versions were previously observed. The package-specific SDK/runtime selection and the matching `LICENSE.txt` and `ThirdPartyNotices.txt` are not bound to this candidate or an output package. Prior local-text hashes are recorded in `docs/evidence/rights/2026-11-09-private-rights-and-notice-map.md`; they do not identify which publish runtime a future package will contain. |
| OpenSSL runtime | The package script copies `libcrypto-3-x64.dll`. A prior private audit records an OpenSSL 3.6.5-1 license-text hash, but that text is not tracked in this checkout, and no package manifest/archive binds that DLL and notice together. |
| Packaged closure | There is no package artifact or final build manifest at this revision. The exact native/runtime files selected by packaging and the app's generated runtime closure cannot be verified from a package file list here. |

The prior local-cache notes are useful leads, not present package notice files or current package evidence. A complete deterministic notice manifest cannot be produced from the tracked candidate alone under the instruction not to access `GOMODCACHE`; the selected .NET runtime and package-bound dependency closure also require the authorized guarded package path. No partial manifest or staging script is added because it would omit required text inputs or imply a package closure that has not been established.

## Next required inputs

Before notice staging can be reviewed, the authorized package job must bind the exact source SHA, selected .NET SDK/runtime, native runtime files, and generated app closure to a build manifest. Then the matching license/notice text bytes must be made available from the pinned Go/npm/NuGet/.NET/OpenSSL sources, hashed, and staged for archive inspection. Any such staging remains private. It does not resolve artwork provenance, originality, brand approval, contest eligibility, or public release.
