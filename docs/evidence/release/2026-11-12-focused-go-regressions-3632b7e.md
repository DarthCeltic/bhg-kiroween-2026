# Focused Go regression verification — 2026-11-12

## Candidate and command

- Candidate source SHA: `3632b7e46f0b4188db582eafc3212e13053047c6`.
- Worktree: `<private-build-root>/worktrees/paypal-operation-proof-runtime-614d-20261112`.
- Guarded command: `scripts/bhg-build.ps1 -JobName focused-go-regressions -ExpectedCUseGiB 4 -NoWait -CommandPath go.exe -CommandArguments @('test','-p','1','-count=1','-timeout=5m','-run','^(TestPayPalOperationProofPrepareUsesProtectedOwnerRouteAndFailsClosedBeforeNetwork|TestModelDiscoveryAndProposalRequireBoundGrant)$','./cmd/bhg','./internal/experience/api')`.
- Guard receipt: `<private-build-root>/logs/9af843a2f25347c99e2698c05cb37bbc.json` (verified present). It records job name, start/end, `ExitCode: 0`, 64.4 GiB free at start, 4 GiB expected use, 60.4 GiB projected, 50 GiB minimum, and T: cache/temp/output routing. The JSON does not retain test names or stdout.

## Observed result

The foreground runner returned exit code 0 and printed:

```text
ok  github.com/DarthCeltic/brain-housing-group/cmd/bhg  3.039s
ok  github.com/DarthCeltic/brain-housing-group/internal/experience/api  0.131s
```

The `cmd/bhg` package run covered the protected PayPal operation-proof test with the expected `127.0.0.1:8787` Host while retaining the packaged UI Origin and verified-broker context. Its fake HTTP transport asserts that the unavailable-evidence path sends zero requests. The API package run covered the model test with one exact quote in a negated sentence and a separate quote in a positive sentence, preserving the expected `markers_disavowed` / `markers_missing` results.

The guarded output and unpacked scratch directories named in the JSON were automatically cleaned at job completion and are absent. This note preserves the exact command, observed package output, and what the surviving guard receipt proves; it is a transcript summary, not a raw Go log. This focused verification does not replace the failed combined-suite report, does not qualify an installed package, and does not authorize provider activity.
