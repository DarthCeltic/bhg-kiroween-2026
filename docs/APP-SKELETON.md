# BHG two-app skeleton (Skeleton Crew ready)

BHG has two independent browser app entry points over shared UI and one Go service host.
The app folders are separate user experiences; apps/shared is the reusable core.

| Layer | Current extension point | Responsibility |
|---|---|---|
| Commitments | apps/commitments/src/main.tsx, apps/commitments/src/Workbench.tsx | Agreements, evidence, money plans, and the Commitments navigation shell. |
| Continuity | apps/continuity/src/main.tsx, apps/continuity/src/ContinuityWorkbench.tsx | Cited continuity items, household plan, storage/recovery, and the Continuity navigation shell. |
| Shared browser core | apps/shared/ (ConnectionsWorkspace.tsx, LifePulsePanel.tsx, TodayPlanningPartnerPanel.tsx) | Common navigation, source consent/status, calendar and planning logic, components, and API clients. |
| Embedded web assets | apps/commitments/vite.config.ts, apps/continuity/vite.config.ts -> internal/experience/ui/static/{commitments,continuity} | Separate Vite builds; embedded in Go host. |
| Go host | internal/experience/ui/handler.go, cmd/bhg/ | Serves /commitments/ and /continuity/ plus shared API. |

The root package.json defines workspaces. npm run build invokes the scripts for each workspace.

## Adding a third app (the complete path)

This is the exact workflow used to add Commitments and Continuity, generalized for a new app:

1. Add the new workspace to the root package.json workspaces array, alongside the existing
   apps/commitments and apps/continuity entries: add apps/your-new-app.

2. Create the app directory structure:
   - apps/your-new-app/src/main.tsx (entry point)
   - apps/your-new-app/src/App.tsx (main component)
   - apps/your-new-app/vite.config.ts (build config; outDir set in step 5)

3. Run npm install at the repo root. This regenerates package-lock.json so the new
   workspace is recorded for every future install.

4. Add the new app to the root build script in package.json. The existing build script
   chains build:commitments and build:continuity; extend it to also run a new
   build:your-new-app script, and add that script pointing at the new workspace
   (npm run build --workspace @bhg/your-new-app).

5. Configure Vite in apps/your-new-app/vite.config.ts so build.outDir resolves to
   internal/experience/ui/static/your-new-app using the same fileURLToPath(new URL(...))
   pattern as the existing two apps, with emptyOutDir set to true.

6. Update the Go embed directive in internal/experience/ui/handler.go to also embed the
   new static/your-new-app directory alongside the existing static/commitments and
   static/continuity paths.

7. Add a route handler in internal/experience/ui/handler.go that serves the new app under
   its own URL prefix, following the same fileServer pattern already used for the two
   shipped apps.

8. Build and verify: run npm run build, then rebuild the Go binary, then open the new
   app's route in a browser alongside the two existing app routes to confirm all three
   serve correctly from the same build.

The two shipped apps (Commitments and Continuity) are the contest entries. A third app
added by following this guide demonstrates that the starter is reusable by someone who
has not seen the BHG codebase before.

See KIROWEEN-PORTABLE-JUDGE-QUICKSTART.md for evidence boundaries.
