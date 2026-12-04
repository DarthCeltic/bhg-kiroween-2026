# Hosted Windows service-SID restart and same-user isolation probe

Date: 2026-11-02

Source commit: `e9bf680e79a3f391fc243b443bca23db8f539aeb`

Build and test run: [GitHub Actions run 41481021683](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41481021683)

Text integrity: [GitHub Actions run 41481021921](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41481021921)

## Result

The restricted service-SID probe step passed on a disposable GitHub-hosted Windows runner. The temporary service runs as `NT AUTHORITY\LocalService` with a restricted per-service SID and writes one synthetic marker under a temporary `ProgramData` root.

The first start reports `persisted_state=created`. The test then stops and restarts the service. The second start reads the existing marker, checks its exact bytes, and reports `persisted_state=recovered` with the same SHA-256. A separate unprivileged child process with the runner user's SID then attempts to read, write, truncate, enumerate, create, delete, rename, replace, hard-link, change ACLs/ownership, and manage the service. Those protected-object and service-control attempts are denied. After shutdown, the test verifies the synthetic marker bytes and directory contents are unchanged.

The complete Build and Test run passed at `e9bf680`: package-pipe integration, the full Go suite, the service probe, Go vet/build, frontend builds, unsigned package build/inspection, and Windows text checks all passed. The Linux build/test job, Go race job, and separate Text Integrity workflow also passed. This records the tested source revision and CI results, not an installed production artifact.

## Claim boundary

This is a service-SID feasibility probe with restart recovery for one synthetic file. It is not the BHG product service, application RPC, owner verification, authenticated UI-to-service flow, encrypted vault, credential store, rollback-resistant deletion, or a qualified same-user boundary. It does not cover an elevated peer, administrator, offline disk access, service compromise, or operating-system compromise. No service was installed on the development host. The production protected workflow stays locked.
