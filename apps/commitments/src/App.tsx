import { SeasonalExperience } from "../../shared/SeasonalExperience";
import SyntheticWorkbenchPreview from "./SyntheticWorkbenchPreview";
import PassportRestartAcceptanceSurface from "./components/PassportRestartAcceptanceSurface";
import InvoiceComparisonScreen from "./components/InvoiceComparisonScreen";
import Workbench from "./Workbench";
import { MAX_RATE_CENTS, MIN_RATE_CENTS, ORIGINAL_RATE_CENTS } from "./SyntheticPaperlessPreview";

export type AppRoute = "seasonal" | "workbench" | "synthetic-preview" | "passport-acceptance" | "invoice-comparison";
export type SyntheticPreviewDemo = "documents-watch" | null;

export function resolveAppRoute(search: string): AppRoute {
  const params = new URLSearchParams(search);
  const view = params.get("view");
  if (view === "seasonal" || (view !== null && view !== "workbench")) return "seasonal";
  if (view === "workbench") {
    if (params.get("mode") === "synthetic-preview") return "synthetic-preview";
    if (params.get("mode") === "passport-acceptance") return "passport-acceptance";
    if (params.get("mode") === "invoice-comparison") return "invoice-comparison";
  }
  return "workbench";
}

export function resolveSyntheticPreviewDemo(search: string): SyntheticPreviewDemo {
  return new URLSearchParams(search).get("demo") === "documents-watch" ? "documents-watch" : null;
}

export function resolveSyntheticPreviewRateCents(search: string): number {
  const raw = new URLSearchParams(search).get("rate_cents");
  if (!raw || !/^\d{1,6}$/.test(raw)) return ORIGINAL_RATE_CENTS;
  const cents = Number(raw);
  return Number.isSafeInteger(cents) && cents >= MIN_RATE_CENTS && cents <= MAX_RATE_CENTS ? cents : ORIGINAL_RATE_CENTS;
}

export default function App() {
  const route = resolveAppRoute(window.location.search);
  if (route === "synthetic-preview") {
    return <SyntheticWorkbenchPreview
      initialDemo={resolveSyntheticPreviewDemo(window.location.search)}
      initialRateCents={resolveSyntheticPreviewRateCents(window.location.search)}
    />;
  }
  if (route === "passport-acceptance") {
    return <PassportRestartAcceptanceSurface />;
  }
  if (route === "invoice-comparison") {
    return <InvoiceComparisonScreen />;
  }
  if (route === "workbench") {
    return <Workbench />;
  }
  return <SeasonalExperience app="commitments" />;
}
