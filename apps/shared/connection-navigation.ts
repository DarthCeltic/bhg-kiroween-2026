export type ConnectionWorkspaceApp = "commitments" | "continuity";
export type ConnectionWorkbenchPanel =
  | "roadmap" | "evidence" | "continuity" | "gmail" | "context" | "watch" | "dream"
  | "family-scope" | "models" | "paypal" | "agents" | "mcp" | "connections" | "plans" | "money" | "pulse" | null;

export const GOOGLE_CALENDAR_FOCUS_TARGET = "google-calendar";

const RETURN_PANEL = "connections";

function relativeLocation(url: URL): string {
  return `${url.pathname}${url.search}${url.hash}`;
}

function fallbackConnectionsPath(app: ConnectionWorkspaceApp): string {
  return `/${app}/?view=workbench&panel=${RETURN_PANEL}`;
}

export function connectionsReturnPath(app: ConnectionWorkspaceApp, currentHref: string): string {
  const fallback = fallbackConnectionsPath(app);
  try {
    const url = new URL(currentHref, "http://bhg.invalid");
    if (url.pathname !== `/${app}` && url.pathname !== `/${app}/`) return fallback;
    url.searchParams.set("view", "workbench");
    url.searchParams.set("panel", RETURN_PANEL);
    url.searchParams.delete("focus");
    return relativeLocation(url);
  } catch {
    return fallback;
  }
}

export function calendarConnectionHref(returnTo: string): string {
  const params = new URLSearchParams({
    view: "workbench",
    panel: "pulse",
    focus: GOOGLE_CALENDAR_FOCUS_TARGET,
    return_to: returnTo,
  });
  return `/commitments/?${params.toString()}`;
}

export function calendarFocusedHref(app: ConnectionWorkspaceApp, currentHref: string): string {
  const returnTo = connectionsReturnPath(app, currentHref);
  if (app !== "commitments") return calendarConnectionHref(returnTo);
  const url = new URL(currentHref, "http://bhg.invalid");
  url.searchParams.set("view", "workbench");
  url.searchParams.set("panel", "pulse");
  url.searchParams.set("focus", GOOGLE_CALENDAR_FOCUS_TARGET);
  url.searchParams.set("return_to", returnTo);
  return relativeLocation(url);
}

export function workbenchPanelHref(
  currentHref: string,
  panel: ConnectionWorkbenchPanel,
  focus?: string,
): string {
  const url = new URL(currentHref, "http://bhg.invalid");
  url.searchParams.set("view", "workbench");
  if (panel) url.searchParams.set("panel", panel);
  else url.searchParams.delete("panel");
  if (focus) url.searchParams.set("focus", focus);
  else url.searchParams.delete("focus");
  return relativeLocation(url);
}

export function calendarFocusRequested(currentHref: string): boolean {
  try {
    return new URL(currentHref, "http://bhg.invalid").searchParams.get("focus") === GOOGLE_CALENDAR_FOCUS_TARGET;
  } catch {
    return false;
  }
}

export function connectionsPanelRequested(currentHref: string): boolean {
  try {
    const url = new URL(currentHref, "http://bhg.invalid");
    return url.searchParams.get("view") === "workbench" && url.searchParams.get("panel") === RETURN_PANEL;
  } catch {
    return false;
  }
}
