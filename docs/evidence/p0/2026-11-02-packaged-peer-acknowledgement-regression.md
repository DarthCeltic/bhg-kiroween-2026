# Packaged same-package peer test acknowledgement regression

Date: 2026-11-02
Result: the unlaunched same-package peer was denied before data access, but a second integration test could race the broker's deliberate process-liveness check because its expected client exited immediately after writing. The test now waits for the broker acknowledgement. Hosted verification of this repair is pending.

## Failed hosted run

- Commit: `63419f064ee49df82cb9af8b0cfaa8f9d7bc9664`.
- Build and Test: [run 41508057830](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41508057830).
- Race tests and Ubuntu build/test passed. Windows package-pipe integration stopped before the restricted-service probe and packaged-product/service acceptance stages.
- `TestInstalledPackageRejectsUnlaunchedSamePackagePeer` confirmed the peer connected without receiving a response, then failed while awaiting the expected broker-launched process: `broker-launched AppContainer process has exited`.

## Diagnosis and repair

The expected packaged probe used `connect-wait`, which sent its message and exited immediately. `PackagePipe.Accept` intentionally checks that the retained process is still alive after connection and before exposing the pipe. The scheduler could therefore let the legitimate probe exit before that check completed. This test now uses the existing `connect-wait-ack` mode and sends the acknowledgement only after the server has accepted the exact process, read its message, and completed the same-package peer denial. This is a harness synchronization fix; it does not weaken or change the process-liveness check.

Local `go test -count=1 -timeout 240s ./...`, Windows-tagged integration test cross-compilation, Python text regression tests, the UTF-8/LF integrity gate, and P0 candidate integrity passed after the repair. The repair also passed the complete registered-package, real handler, and packaged WebView2 integration step in hosted run [41508986488](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41508986488). That run then failed later at service registration; see [the service registration follow-up](2026-11-02-msix-service-sid-configuration-failure.md). No owner verification or protected mutation was exercised, and all protected workflows remain locked.

## Next verification

The package-peer handshake is now covered by hosted integration. Continue the registered-service fix and rerun the complete hosted Windows integration. Require the restricted service-SID probe, signed package/service acceptance harness, service restart checks, broker authorization, and text checks to complete before updating F01/F02 evidence. If the service path passes, it is still only a security/health and service-restart checkpoint: protected synthetic mutation recovery and OS-backed owner verification remain required before the requested user workflow is usable.
