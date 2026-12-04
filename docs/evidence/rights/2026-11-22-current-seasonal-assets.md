# Current seasonal asset byte and rights review

- Checked: 2026-11-22, from the active BHG integration worktree.
- Scope: five tracked seasonal PNG masters plus their copies in both embedded Vite app trees.
- Result: all five master hashes match the values labeled “Former OpenArt SHA-256” in the earlier `THIRD_PARTY.md` inventory. Each image also has a byte-identical copy in Commitments and Continuity (10/10 embedded copies matched their master).
- Later owner-provided archive reconciliation: the image-only OpenArt export ZIP has SHA-256 `F70C45C8A3FB7FD220A9394BA2FA0911D58E5AAE1716CE2B015E8F2BF246657F`. It contains nine PNG members; all nine match the recovered extracted copies, and five match the current BHG masters listed below. Retained download and archive evidence dates the export to 2026-10-16. The four other archive images are not part of the current app artwork.
- Separate software chronology: Owner confirms that work before 2026-10-30 was planning only and BHG software implementation began 2026-10-31. The dates describe distinct events and do not establish artwork creation or authorship.
- Source wiring: `apps/shared/seasonal-artwork.ts` imports all five PNG masters; `apps/shared/BrandIdentity.tsx` imports `bhg-classic.png`. The current build therefore includes the masters in both app bundles.
- This supersedes statements that the current PNG bytes were hand-authored replacements, matched the substitute-art hashes, or were absent from the active app source/bundles. The generator and SVG records remain historical.

| Source file | Current SHA-256 | Commitments copy | Continuity copy |
|---|---|---|---|
| `assets/brand/seasons/bhg-classic.png` | `73E4DD77DEFC34A51305DF60EF5DFEE3FDA47F77B8D6000B56D48DE118864C62` | `73E4DD77DEFC34A51305DF60EF5DFEE3FDA47F77B8D6000B56D48DE118864C62` | `73E4DD77DEFC34A51305DF60EF5DFEE3FDA47F77B8D6000B56D48DE118864C62` |
| `assets/brand/seasons/bhg-halloween-mist.png` | `2B84B65BB5B059401C619980798FAD36C5B1EA35E2E444A62DB14B4AFB350838` | `2B84B65BB5B059401C619980798FAD36C5B1EA35E2E444A62DB14B4AFB350838` | `2B84B65BB5B059401C619980798FAD36C5B1EA35E2E444A62DB14B4AFB350838` |
| `assets/brand/seasons/bhg-veterans-bolt.png` | `9CB913A7877AA049C0017B5181C9F45B5E5A256687A72BDCCFBF9CBFE496CCF4` | `9CB913A7877AA049C0017B5181C9F45B5E5A256687A72BDCCFBF9CBFE496CCF4` | `9CB913A7877AA049C0017B5181C9F45B5E5A256687A72BDCCFBF9CBFE496CCF4` |
| `assets/brand/seasons/bhg-thanksgiving-autumn.png` | `B7BAFCCB977C8D3BE6FB8FF661FF4704D5C6A4CC012C4EB4CB1FD9BF377A9A6F` | `B7BAFCCB977C8D3BE6FB8FF661FF4704D5C6A4CC012C4EB4CB1FD9BF377A9A6F` | `B7BAFCCB977C8D3BE6FB8FF661FF4704D5C6A4CC012C4EB4CB1FD9BF377A9A6F` |
| `assets/brand/seasons/bhg-christmas-evergreen.png` | `2BDCA040BD4E5010FC0A53A0403789071F16B9BB80D8AE60489B7172A06B35E5` | `2BDCA040BD4E5010FC0A53A0403789071F16B9BB80D8AE60489B7172A06B35E5` | `2BDCA040BD4E5010FC0A53A0403789071F16B9BB80D8AE60489B7172A06B35E5` |

## Permission boundary

OpenArt's [Terms of Service](https://openart.ai/terms/) were retrieved on 2026-11-22 and state a last-updated date of July 30, 2026. Section 4.1 makes commercial use conditional on a Plus-or-higher subscription and applicable law. Section 4.5 says free-plan output may carry a watermark and restricts removing, cropping, obscuring, hiding, or altering it unless the output was generated under an eligible paid plan or OpenArt gave prior written permission.

The recovered archive and matching hashes establish archive integrity and the recorded export chronology, not who generated the images or whether the owner had rights to the prompts, inputs, or resulting files. The generating account, subscription tier at generation, and watermark status are not established here. No public redistribution, commercial use, trademark permission, or contest clearance is claimed. Keep these images and Owner's marks private until Owner confirms the applicable rights. This note authorizes no public upload or submission.
