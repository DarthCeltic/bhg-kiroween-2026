# AppContainer profile same-user access probe

**Date:** 2026-11-02

**Status:** diagnostic component evidence only; no P0 row is passed and no storage boundary is qualified.

## Setup

The Windows harness registered a temporary unsigned synthetic AppContainer package for the current user and launched it with `uap10:SupportsMultipleInstances`. The packaged probe wrote the fixed synthetic marker `BHG-SYNTHETIC-APPCONTAINER-PROFILE-STATE` under its `LOCALAPPDATA` profile path. A separate ordinary process running as the same Windows user and logon session attempted to read and overwrite that file. The packaged process then checked the marker and cleaned up.

Command: `scripts/test-windows-isolation-package.ps1`.

## Result

The current-host run reported:

- same-user read: **allowed**
- same-user write: **allowed**
- packaged process detected the changed marker and removed the probe file
- the temporary package registration, generated package, and package data were removed by the harness cleanup

The probe used synthetic bytes only. It made no network or provider request and did not inspect or change user files outside its temporary package data.

## Consequence

The AppContainer process identity and exact-PID pipe check do not make raw files under this profile confidential or immutable against another process running as the same user. BHG must not store plaintext sensitive workbench/session data, credentials, grants, or approval state there and call it protected. The active P0 design now requires a separate, qualified key or storage-owner boundary that blocks same-user decryption and detects mutation; backup recovery and rollback resistance remain separate requirements.

This result is specific to the temporary loose package and the tested `LOCALAPPDATA` profile path. It does not establish the access behavior of every signed package location or supported Windows version. Production qualification still needs direct same-user read, enumerate, create, modify, replace, rename, delete, and ACL-change attempts against every real storage path, plus an authorized broker-launched read/write control.

Microsoft documents AppContainer access as dependent on package/capability SIDs and object security descriptors; the probe is direct evidence that BHG cannot infer same-user file privacy from the profile location alone. See [AppContainer launch and access control](https://learn.microsoft.com/en-us/windows/win32/secauthz/implementing-an-appcontainer) and [Windows file access and security](https://learn.microsoft.com/en-us/windows/win32/fileio/file-security-and-access-rights).

The owner-adopted P0 manifest and candidate v0.6 were not changed. No mapped suite ran; all 50 P0 cases remain `NOT_TESTED`, and provider dispatch remains disabled.
