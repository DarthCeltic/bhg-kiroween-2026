# Agent wake recipient preview design

`WakeCoordinator.PreviewRecipients` validates the event kind, reads registered profiles under the coordinator read lock, and returns their state and current subscription match in stable profile ID order. `Receive` and preview share the same subscription predicate. The preview does not inspect or retain event content. The receive path resolves the match set again when routing.

`POST /api/v1/events/preview` accepts a strict object with only `kind`, uses the existing loopback write boundary, returns 400 for an unsupported kind, and does not mutate the coordinator. The route returns the current profile list for user transparency without exposing context scope or event content.

The event form adds a separate "Preview matching profiles" action. It lists each profile as subscribed/not subscribed along with its current state, clearly labels the card as non-persistent, and only enables route after a preview for the selected kind. Selecting another kind or saving subscription changes clears the preview. Routing still re-evaluates subscriptions; the returned wake receipt is the actual result.

Context and API tests verify current match behavior, stable ordering, no state changes, strict JSON, origin refusal, and unsupported-kind rejection. UI review uses synthetic event metadata on an isolated loopback core; any generated wake requests are cancelled before the review ends.
