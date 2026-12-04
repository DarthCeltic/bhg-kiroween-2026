# Device, model, and service permissions

BHG must ask only at the point an action needs access. A user decision in BHG and a grant from the operating system or service account are separate gates. Each applicable state is checked again immediately before use; denial or revocation stops that path.

## Current build

- The browser file picker gives BHG only the `.txt` or `.md` file the owner selected. The current workbench is session-only and warns to use synthetic sources because there is no encrypted vault.
- Ollama is discovered only when the owner asks BHG to check onboard models. The metadata scan does not send a prompt. Inference requires a session grant for the exact source digest, exact local model digest, and proposal-only purpose, followed by a separate Analyze action. The local proposal path accepts sources up to 6 KiB and validates quotes against original bytes.
- Camera, microphone, location, contacts, calendar, broad clipboard access, and email access are unavailable in this localhost web shell. The UI must not imply those OS permissions are implemented.
- No cloud model or external service connector is configured. A granted source is sent only to the local Ollama process at loopback; BHG makes no hosted model or other service request in this feature.

## Required request sequence

1. BHG explains the feature, data class, recipient, purpose, operation, and duration.
2. The user starts the relevant action.
3. BHG checks its own scoped grant and the OS/account permission separately.
4. If an OS or service permission is absent, the platform adapter asks through the official system or account flow. BHG does not emulate or bypass that prompt.
5. BHG rechecks both gates before using the data, records the decision, and offers revocation.
6. If access is denied or revoked, BHG blocks the action and offers a path that does not need that capability.

## Platform notes

- Android requires apps to declare and request sensitive runtime permissions in context, check permission before each operation, and handle revocation.
- Windows packaged apps can check app capabilities such as camera access and direct the user to Windows privacy settings when access is denied. This repository currently runs as a localhost web app, so those native capability APIs are not wired.
- Apple platforms require purpose-specific permission requests for sensitive device and personal data, with the user's choice managed through system settings.
- Ollama's local API exposes model listing at `http://localhost:11434/api/tags`; model discovery is metadata only. The proposal path uses a fixed loopback endpoint and never accepts a hosted URL.

## Official references

- [Android runtime permissions](https://developer.android.com/training/permissions/requesting)
- [Windows camera privacy and capability checks](https://learn.microsoft.com/en-us/windows/apps/develop/camera/camera-privacy-setting)
- [Apple privacy guidance](https://developer.apple.com/design/human-interface-guidelines/privacy)
- [Ollama API introduction](https://github.com/ollama/ollama/blob/main/docs/api/introduction.mdx)
- [Ollama API schema and local model listing](https://github.com/ollama/ollama/blob/main/docs/openapi.yaml)
