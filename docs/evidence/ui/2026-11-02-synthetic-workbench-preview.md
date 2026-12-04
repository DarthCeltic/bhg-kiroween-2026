# Synthetic workbench preview QA

- Date: 2026-11-02
- Checkout parent: `486763597705b112ea4817c807b80bf5e95c151d`
- QA target: Commitments Vite production preview at `http://127.0.0.1:4173/?view=workbench&mode=synthetic-preview`
- Data class: static synthetic workflow descriptions only
- Provider calls: none
- Private-data API calls from the preview component: none by source inspection

## Results

- `npm.cmd run build:commitments` passed and emitted the embedded Commitments bundle.
- The preview URL returned HTTP 200. Its hashed JavaScript and CSS assets each returned HTTP 200.
- Final served assets were `assets/index-CWmIW7QN.js` and `assets/index-BdFYUkh1.css`; the JavaScript contained the revised BHG-private-data disclosure and the Veterans emblem asset name.
- The served JavaScript contained the preview headline and the Veterans emblem asset name. The route chooses its emblem through the shared current-date edition function; on November 2, 2026, that edition is the Veterans bolt.
- The normal development lockout links to this separate route. The route returns the preview component directly instead of mounting `Workbench`, so its API polling effects do not run.
- `SyntheticWorkbenchPreview.tsx` contains no `fetch`, `requestJSON`, `XMLHttpRequest`, or WebSocket client. Its cards open read-only detail popouts; the normal private APIs, provider dispatch, model, MCP, and connector paths are not invoked by this route.
- The CUA browser access host was unavailable, including when opening an isolated `iab` tab. No live rendered screenshot or keyboard interaction test is claimed. The server was stopped after HTTP asset checks.

## Limits

This is a UI preview, not a functional data workspace or an isolation qualification. All card text is explanatory and does not report live BHG status. The app's shared stylesheet still references Google Fonts, so the statement that this preview makes no requests is scoped to BHG private-data and provider APIs; full network isolation was not tested.

The two owner-supplied PayPal submission screenshots remained untracked and were not read or modified during this QA.
