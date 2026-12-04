# Hosted Windows service-SID file-isolation probe

Date: 2026-11-02

Source commit: `de584bb`

Build and test: [GitHub Actions run 41455930614](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41455930614)

Text integrity: [GitHub Actions run 41455930558](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41455930558)

## Result

The opt-in probe passed on a disposable GitHub-hosted Windows runner at `de584bb`. It created a temporary SCM service running as `NT AUTHORITY\LocalService` with a restricted per-service SID. The service changed the owner and protected DACL of a synthetic directory under `ProgramData`, wrote a synthetic marker, and restored runner cleanup access when stopped.

A separate child process retained the runner's user SID while using a restricted token with the Administrators group disabled and maximum privileges removed. It was denied read, open-for-append, truncate, enumeration, create, delete, rename, replacement, and hard-link attempts against the marker/tree; removal and rename attempts against both the data directory and root; `WRITE_DAC` and `WRITE_OWNER` access to both directories; and attempts to open the temporary service object with `SERVICE_STOP`, `SERVICE_CHANGE_CONFIG`, `WRITE_DAC`, or `WRITE_OWNER`. After the service restored runner cleanup access and stopped, the parent verified the marker bytes were unchanged and that the data directory contained only the original marker. The service's non-sensitive proof included the expected LocalService SID, service SID membership, restricted-token state, successful marker write, and marker digest.

The initial hosted run at commit `efb2f63` failed before starting the service because the runner could not set the helper executable's owner to SYSTEM. Commit `41e0f0c` removed that owner change, granted the service read/execute access to the temporary helper, and moved the ACL/owner transition into the LocalService process. That first passing run established basic file isolation; `de584bb` added the broader peer-operation matrix and post-attack integrity checks.

## Claim boundary

This is feasibility evidence for protecting a synthetic file tree from an unrelated same-user process whose administrative group and privileges are disabled. It does not establish resistance to an elevated same-user process, compromise of the service or operating system, backup/restore privileges, or offline disk access. It does not qualify a BHG product service, package identity, session activation, exact PID binding, IPC, key protection, credential storage, durable storage, rollback-resistant deletion, update/recovery, or the overall same-user isolation requirement. The service and data were temporary and existed only on the hosted runner.

The restricted service-SID route remains a candidate for the Windows storage owner; no product boundary has been selected. BHG dispatch remains disabled, the P0 owner-review candidate v0.9 remains unadopted, and all 50 P0 manifest rows remain `NOT_TESTED`.
