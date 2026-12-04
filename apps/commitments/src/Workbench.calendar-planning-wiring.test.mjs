import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import test from "node:test";

const filename = fileURLToPath(new URL("./Workbench.tsx", import.meta.url));
const sourceText = readFileSync(filename, "utf8");
const count = (expression) => [...sourceText.matchAll(expression)].length;

test("Commitments publishes one Life Pulse calendar projection to Home and every Plans mount", () => {
  assert.match(sourceText, /useState<LifePulseCalendarEvent\[\]\s*\|\s*null\s*\|\s*undefined>\(undefined\)/u, "the shared projection starts unset so local .ics import remains available on first open");
  assert.equal(count(/<LifePulsePanel\b/gu), 2, "safe preview and normal Life Pulse mounts are both covered");
  assert.equal(count(/onCalendarEventsChange=\{setCalendarEvents\}/gu), 2, "both Life Pulse mounts publish sanitized projections to shared in-memory state");
  assert.equal(count(/onGoogleCalendarDisconnected=\{onGoogleCalendarDisconnected\}/gu), 2, "both Life Pulse mounts clear provider data on disconnect");
  assert.equal(count(/compactCalendarView=\{focusGoogleCalendar\}/gu), 2, "both Life Pulse mounts use the compact first-viewport Calendar destination when requested");
  assert.equal(count(/onReturnToConnections=\{safeReturnTo\(\) \? closeWorkspace : undefined\}/gu), 2, "both Life Pulse mounts retain an explicit URL-backed return control");
  assert.equal(count(/<TodayPlanningPartnerPanel\b/gu), 3, "Home, Plans, and the Connections return mount all use the same source set");
  assert.equal(count(/calendarEvents=\{calendarEvents\}/gu), 3, "all planning panels receive the shared Life Pulse projection");
  assert.equal(count(/calendarDisconnectGeneration=\{calendarDisconnectGeneration\}/gu), 3, "all planning panels observe provider disconnect and purge account-backed data");
});

test("Commitments Calendar shortcut persists the Life Pulse destination and requests Calendar focus", () => {
  assert.match(sourceText, /calendarFocusedHref\("commitments", window\.location\.href\)/u, "the route carries a same-app Connections return path across refresh");
  assert.match(sourceText, /setFocusGoogleCalendar\(true\)/u, "the in-app Connections shortcut updates focus state before the panel mounts");
  assert.match(sourceText, /calendarFocusRequested\(typeof window === "undefined" \? "" : window\.location\.href\)/u);
  assert.match(sourceText, /focusCalendarOnMount=\{focusGoogleCalendar\}/u);
  assert.match(sourceText, /focusGoogleCalendar \? "Return to Connections"/u);
  assert.match(sourceText, /sourceAppReturn && activePanel !== "connections"/u, "Return uses the URL-backed destination after the component remounts");
});

test("Home opens an accurately named Plans workspace while Money stays dedicated to cashflow", () => {
  assert.match(sourceText, /function openPlanWorkspace\(tripID\?: string\)[\s\S]*setActivePanel\("plans"\)/u);
  assert.match(sourceText, /onOpenPlans=\{openPlanWorkspace\}/u);
  assert.match(sourceText, /Plans · work, home, travel and goals/u);
  assert.match(sourceText, /Money · cashflow and sources/u);
  assert.match(sourceText, /const plansWorkspace = <TodayPlanningPartnerPanel/u);
  assert.match(sourceText, /const moneyWorkspace = <>[\s\S]*<AdaptiveBudgetPlannerPanel/u);
  assert.match(sourceText, /"plans", "money", "pulse"/u, "the Plans destination can also be opened through its workspace route");
});

test("saved trip summaries route to the matching funding section and retain Home focus return", () => {
  assert.match(sourceText, /function openPlanWorkspace\(tripID\?: string\)[\s\S]*workspaceReturnFocusRef\.current = activeElement instanceof HTMLElement \? activeElement : null;[\s\S]*pendingTripPlanTargetIDRef\.current = tripID \?\? null;[\s\S]*setActivePanel\("plans"\)/u);
  assert.match(sourceText, /onOpenTripPlan=\{openPlanWorkspace\}/u);
  assert.match(sourceText, /pendingTripPlanTargetIDRef\.current/u);
  assert.match(sourceText, /document\.getElementById\(`trip-funding-\$\{tripID\}`\)/u);
  assert.match(sourceText, /target\.scrollIntoView\?\.\(\{ block: "start", inline: "nearest" \}\);[\s\S]*target\.focus\(\{ preventScroll: true \}\)/u);
  assert.match(sourceText, /workspaceReturnFocusRef\.current \?\? dashboardHeadingRef\.current/gu);
});
