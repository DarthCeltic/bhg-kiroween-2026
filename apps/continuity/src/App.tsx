import { SeasonalExperience } from "../../shared/SeasonalExperience";
import ContinuityWorkbench from "./ContinuityWorkbench";
import ContinuitySyntheticPreview from "./ContinuitySyntheticPreview";
import { resolveContinuityView } from "./continuity-route";

export default function App() {
  if (resolveContinuityView(window.location.search) === "workbench") {
    if (new URLSearchParams(window.location.search).get("mode") === "synthetic-preview") {
      return <ContinuitySyntheticPreview />;
    }
    return <ContinuityWorkbench />;
  }
  return <SeasonalExperience app="continuity" />;
}
