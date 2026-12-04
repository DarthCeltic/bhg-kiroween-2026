export type ContinuityView = "workbench" | "seasonal";

export function resolveContinuityView(search: string): ContinuityView {
  return new URLSearchParams(search).get("view") === "seasonal" ? "seasonal" : "workbench";
}
