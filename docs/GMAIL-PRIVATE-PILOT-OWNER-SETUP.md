# Google setup for the BHG private Gmail pilot

**Status: prepared; do not connect an account yet.** Engineering must first deliver the installed UI and qualify owner verification, broker identity, protected credentials, encrypted source storage, restart recovery, and deletion behavior. This checklist is for the owner-controlled Google Cloud project and later installed-app consent. No password, client secret, token, message content, or recovery key belongs in chat, Git, logs, or CI.

## Google Cloud project

1. Sign in to the [Google Cloud Console](https://console.cloud.google.com/) using the account that should own BHG's OAuth configuration. Select an existing BHG-owned project or create a dedicated project such as `BHG Private Gmail Pilot`.
2. Open **APIs & Services → Library**, find **Gmail API**, and enable it for that project.
3. Open **Google Auth Platform → Branding**. Use a clear app name such as `BHG Private Pilot`; choose the intended support email and a developer contact you control. Private testing can remain in testing mode; public brand verification has additional website, domain, privacy-policy, and review requirements.
4. Open **Google Auth Platform → Audience**:
   - Use **Internal** only if the project belongs to a Google Workspace organization and every authorized account belongs to that organization.
   - Otherwise use **External**, keep **Publishing status: Testing**, and add the exact Gmail account Owner intends to connect under **Test users**. A Gmail consumer account cannot be made an Internal user by choosing that setting.
   - In External Testing, Google's test-user authorization and offline refresh token expire after seven days for this Gmail scope. BHG will need a fresh owner consent after expiry; do not rely on indefinite background sync.
5. Open **Google Auth Platform → Data Access** and add only `https://www.googleapis.com/auth/gmail.readonly`. This is a restricted mailbox-wide read grant. BHG's chosen labels, dates, and thread limit restrict what it retrieves, but do not narrow Google's permission. Do not add send, compose, modify, delete, Drive, profile, or model-training scopes for this milestone.
6. Open **Google Auth Platform → Clients → Create client**. Select **Desktop app**, name it `BHG Private Pilot`, and create it. Do not select **Web application** or invent a fixed web callback. The installed app will open the system browser and bind a short-lived callback to a random `127.0.0.1` port using PKCE S256. A desktop client is a public client; no client secret is required or safe to rely on.
7. Keep the generated **Client ID** in the owner-controlled project. Enter it only in the local BHG Gmail setup UI once that UI is delivered. It is configuration, not a password, but it must not be committed. If BHG does not show a local Client ID field and the protected-runtime status, stop without authorizing.

## What you will see in Google and in BHG

When the installed BHG flow is ready, first confirm BHG reports the protected-runtime status and the exact `gmail.readonly` scope. BHG cannot know which Google account is selected until the browser returns from consent. In Google's system browser, sign in to the dedicated test mailbox and grant only that scope. The External Testing warning and seven-day expiry are expected. Do not paste a password or token into BHG chat or a terminal. After returning to BHG, verify the displayed account and scope, then review the bounded time/label window, maximum thread count, and attachment policy before choosing a sample. BHG must not read message content before that selection is confirmed.

Then use the application walkthrough to open one actual thread, select a passage, write or correct the context item, inspect its linked source, restart BHG, re-verify with Windows Hello/FIDO, and confirm the item and source recover. Finally use BHG's separate disconnect and delete controls and inspect their readback. Deleting a BHG copy will not delete the original Gmail message.

## Private pilot versus public release

An External Testing project is appropriate only for the owner/test-user pilot and carries the seven-day consent expiry. Publishing to **In production** can trigger Google's verification requirements for the restricted scope. Google lists personal use and development/testing/staging among possible exceptions, but applicability must be checked for BHG's actual audience and data flow. If restricted Gmail data is accessible from or through a third-party server, Google requires an independent security assessment for the applicable public verification path. No public status change or verification submission is authorized by this checklist.

Official references: [Desktop OAuth and PKCE](https://developers.google.com/identity/protocols/oauth2/native-app), [Gmail scope classifications](https://developers.google.com/workspace/gmail/api/auth/scopes), [Testing audience and seven-day authorization expiry](https://support.google.com/cloud/answer/15549945), and [restricted-scope verification and security assessment](https://developers.google.com/identity/protocols/oauth2/production-readiness/restricted-scope-verification).
