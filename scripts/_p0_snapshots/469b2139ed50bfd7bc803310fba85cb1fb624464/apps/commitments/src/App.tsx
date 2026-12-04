import { SeasonalExperience } from "../../shared/SeasonalExperience";
import SyntheticWorkbenchPreview from "./SyntheticWorkbenchPreview";
import Workbench from "./Workbench";

export default function App() {
  const params = new URLSearchParams(window.location.search);
  if (params.get("view") === "workbench" && params.get("mode") === "synthetic-preview") {
    return <SyntheticWorkbenchPreview />;
  }
  if (params.get("view") === "workbench") {
    return <Workbench />;
  }
  return <SeasonalExperience app="commitments" />;
}
