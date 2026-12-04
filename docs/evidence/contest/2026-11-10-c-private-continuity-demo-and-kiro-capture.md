# C private Continuity demo draft and Kiro evidence checklist

**Status:** private working material only. This is not a Devpost submission, public description, eligibility decision, new recording, or evidence of an installed or service-backed journey.

## Source basis and claims boundary

- Current C branch: `codex/20261110-c-judge-refresh-44516afc`; latest app-source commit `a7d6a67d500c0d70c90ee42ed261e64a7abd3637` (the branch tip may include later documentation-only commits).
- Codex-authored commit `0c7e005f100b72879fe16f34c78d8550d1fdff23` adds a state-aware next-step prompt and labels the Continuity synthetic preview's save, reopen, and forget actions as browser-profile operations. It did not change persistence or call the protected API.
- Codex-authored commit `a7d6a67d500c0d70c90ee42ed261e64a7abd3637` adds shared workbench-link resolution for the strict local Vite port pairs and the embedded host's app paths. Commitments' source home links to the normal Continuity workbench; Continuity links back to the normal Commitments workbench. These links do not bypass the protected 409 and do not replace the separate synthetic-preview URLs.
- Inline seasonal art source was introduced separately in commit `353703dd715a47e111d9bf90f17a4e1e8cc33f59`. Its source module hash is `48C5B258CD1BBF1B476029C4BA6CC943F12883AFDA60B7EC16ADF753A10F4AC1`; `SeasonalExperience.tsx` hash is `72E37808A988D3F57783EBDB9A315810EB8BDFDFD1322C7C736069A4738A9037`.
- This C checkout has not built or rendered those changes. Its embedded app trees still contain the five legacy seasonal PNGs in each application; no current-package or current-art screenshot claim is supported.
- The normal protected Continuity route remains owner-gated. The latest private host handback recorded `GET /api/v1/continuity/items` returning HTTP 409 on runtime `6f52ccccdac2a353a466151f6dec990bd37599a6`. A source preview without its API core can instead return 502. Neither outcome is a successful service save, restart recovery, fresh login, or secure erase.
- Genuine Kiro use is **NOT CAPTURED**. The `0c7e` UI change was made in the Codex C worktree. Do not attribute it to Kiro retroactively.

## Private description draft

**Working title:** Continuity: Keep a note beside the words it came from

**Draft description:** Continuity's synthetic browser preview starts with one fixed fabricated passage. It shows the citation, saves a fixed note in the current browser profile, adds a prewritten correction while retaining the earlier wording, and lets a reviewer reload the page to inspect the same browser-profile history. The normal Continuity workbench remains blocked at its protected-service owner-verification boundary. This preview does not demonstrate service persistence, installed recovery, or secure deletion.

Keep this wording private until the source and bundle are aligned, the current UI is rendered and reviewed, artwork and brand rights are resolved, and Owner approves eligibility and public release. It describes the browser-preview implementation only; it is not an effectiveness or durable-storage claim.

## Proposed private demo storyboard

This is a shot plan, not a recorded or rehearsed demo. The latest C source route is `http://127.0.0.1:5174/?view=workbench&mode=synthetic-preview` when a root-approved source checkout has been served through the guarded local preview. No such current-source render was performed for this draft. The `18983` host is a separate older runtime and does not prove the current C labels or seasonal art rendered.

1. Show **Community room planning note** and the fixed quote: `The community room is booked for Thursday at 4:00 for the planning session.` Point out the source and quote hashes/offsets; this is fabricated fixture text.
2. Click **Save cited note to this browser profile**. The page labels the saved V1 as browser-profile state.
3. Click **Correct this note**. Show the fixed V2 wording and both V1/V2 entries in the open history.
4. Click **Reload and reopen browser-profile sample**. Point out `REOPENED FROM THIS BROWSER PROFILE` and the retained history. This reloads a page and reads `localStorage`; it does not restart or recover the Go service.
5. Click **Forget browser-profile sample**. The preview removes the fixed key from this browser profile. Do not claim secure erasure.
6. If separately showing the normal workbench, record its actual first protected GET status and stop at 409 or 502. Do not follow a blocked read with a mutation.

No mailbox, provider credential, model, paid AI, real person, or external write is part of this preview. The sample is fixed; do not enter private or arbitrary text.

## Asset and capture disposition

Current app source has no references to the five PNG paths or the earlier `assets/brand/seasons/svg-replacements/*.svg` paths. `SeasonalExperience.tsx` obtains its `edition.image` values from the five in-repository inline geometric SVG data scenes in `apps/shared/seasonal-artwork.ts`. The Commitments `BrandEmblem` receives that same `edition.image`. Static inspection also confirms both apps use the shared `BrandIdentity`, `BHGActionIcon`, tab-icon installer, and local system-font tokens. This proves source linkage only, not built rendering or public clearance.

The following source PNGs remain as historical files. In each embedded app static tree, all five PNG copies hash-match the corresponding source PNG. These bundles are stale relative to the inline-scene source change:

| Legacy PNG | Source and each embedded copy SHA-256 |
|---|---|
| `bhg-classic.png` | `0D87A114F8A0280F7FEF97BD2CB4197913F3D2ECB1A619AE21C313C3C152D2BC` |
| `bhg-halloween-mist.png` | `4423BFC9B5556796A3B17F8A38E7051624E9DC05C5BD77AC680A2940CF77C67D` |
| `bhg-veterans-bolt.png` | `DDA0F22BCA4D31FF3C4070B186A5D113B4193CBC92674AAD18E767594D859724` |
| `bhg-thanksgiving-autumn.png` | `34A049AB3C55C33CAEE4A621B4ECB00604D9F21C78E583FC7C9CE3003920ADE9` |
| `bhg-christmas-evergreen.png` | `BBED6E95E7F53F9F497D160AF5FBA29416DD59A82EBBCE8E07AF7EDFEBE72ECA` |

The current embedded entry JavaScript hashes are Commitments `index-BQrdtzv3.js` `70D085664A8A711A7EB21CDAF13FF2B13D17569C6533105A5270C3533B5BB7D3` and Continuity `index-CPFIGOvZ.js` `DF8063A2208B5844770C564A6750238912542BDE021CA4CA2B1065FD14C04211`. These identify the retained stale source bundles, not a freshly built or served candidate.

`THIRD_PARTY.md` records generation from the retained drawing script, while an earlier intake referred to an OpenArt archive/source folder. The archive was absent when checked; that does not resolve the conflicting provenance. The new inline SVG source is traceable in-repository geometry with no linked raster, remote font, or external image, but that does not establish independent originality, BHG mark approval, redistribution rights, or contest eligibility. Keep the old PNGs, old SVG alternatives, embedded PNG bundles, and historical captures private. Owner owns public art/brand and release decisions. Dependency notice/package closure also remains open.

All seven files below are unchanged legacy review captures dated November 1, 2026. They contain no Kiro-use evidence and are not current-art captures. Their SHA-256 hashes were read in this C worktree for preservation:

| Private capture | SHA-256 |
|---|---|
| `commitments-workbench-overview.jpg` | `A4ACE90464AC52B06ACBEE70C333FE65D06254B064FF989E48BCB500D5CE8216` |
| `watch-snapshot-comparison.jpg` | `9F548552177B0893575D562F28FF0AD20CEA4F0F5C53388B64FA3695CB053034` |
| `commitments-halloween.jpg` | `7F9D60D1FE5D8683A810D918C2EF79A3D6AB120D916D9A5E740B3BC072B2630D` |
| `commitments-veterans.jpg` | `7602FE5B27F4B4D323AA9E247E7D2C74071806C1CF9EF2A538BBB973F5084896` |
| `commitments-thanksgiving.jpg` | `3F28F6064D5BA7764181A142A6DC48DECF8874168C45C8AFFEE2750E03D83120` |
| `commitments-christmas.jpg` | `0D074BD82A0DEB2B8CFE8ACF7359A3CB5297DCE4924B8DA9EFDD3E071735C333` |
| `paired-halloween.jpg` | `B8D1065234EEBBA7BDDFACA0B8B929A75487407AA17EB43203A45A968D6F040A` |

Do not alter or reuse these captures as screenshots of the inline-art source or current Continuity flow. After a guarded build is admitted, regenerate both embedded trees, verify their source/bundle hashes, and capture new private images tied to the exact serving SHA before any rights or release review.

## Genuine Kiro evidence checklist

**Status: NOT CAPTURED.** This checklist is prospective; it is not itself Kiro evidence. The prior search found no retained visible Kiro session/action tied to the C worktree, changed file, and resulting SHA. Workspace registration, a screenshot of the product, a Codex diff, or this document cannot fill that gap.

If Owner later authorizes a genuine Kiro capture:

1. Open a visible Kiro window on the exact approved C worktree path and record the branch, full starting SHA, and clean status. Do not change workspace trust or system policy.
2. Perform an actual Kiro action on an identified source or documentation file in that worktree. Capture the Kiro UI/session evidence that shows the action and its target. A product screenshot by itself is not Kiro evidence.
3. Record the before/after diff, changed paths, resulting full SHA, timestamp, and any model/tool identity that is actually visible. Do not attribute the existing Codex commits `0c7e005f` or `a7d6a67d`, or art commit `353703dd`, to Kiro.
4. If real verification is performed later, retain its actual output and guarded job/log identity separately. Do not run tests/builds as part of this checklist; current task evidence has none.
5. If the Kiro window/session record is unavailable, a trust change is required, or the action would cause unapproved spend or external sharing, stop and keep Kiro use marked **NOT CAPTURED**.

Other owner gates remain unchanged: approved second machine/person, a qualified service/package for restart recovery, signer/Hello decision, art/brand and package notices, eligibility/prior-work disclosure, and any public action.
