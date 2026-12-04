# Synthetic approval companion (Android)

This is a native Android review-only slice for the existing `bhg.family-device-approval.v1` and `bhg.family-device-sync.v1` contracts. It displays one deterministic consumed or revoked synthetic challenge and, for the consumed sample, requires a separate confirmation before reading the exact existing result fixture.

The adapter is local and deterministic. The app has no network permission, owner authenticator, pairing flow, remote execution, or write path. The fixture is not a real phone, identity proof, or protected API connection. Result recovery is simulated from a fixed response envelope and never executes an action.

The strict reader recomputes the Go approval digest from its ordered JSON fields and verifies result content digests as SHA-256 of UTF-8 title, NUL, and body. JVM tests pin Go-generated golden vectors and reject altered action fields, result wording, and result digests before display.

## Local build and tests

With a JDK whose `javac` supports `--release 8` and Android SDK platform 36 plus build-tools 36.1.0 installed:

```powershell
cd native\android
.\build.ps1
```

The script runs the JVM-only contract tests, compiles the Android Java activity, builds DEX, packages and aligns an unsigned APK, then checks its manifest and DEX entries. It does not sign or install the APK. The local host has no Android emulator configured, so no rendered-device or installed-app acceptance is claimed.

The project uses the installed Android SDK tools directly because this checkout has no existing Android project and the local Gradle cache has no Android Gradle Plugin. It makes no dependency downloads.

## Remaining gates

The companion remains synthetic-only. Owner verification, F01 broker identity, F13 protected API/store qualification, F23 real device pairing, network transport, native signing, installed-owner acceptance, and Android assistive UI checks remain open.
