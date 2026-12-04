import { Suspense, lazy } from "react";
import { BrandIdentity } from "../../../shared/BrandIdentity";
import { getEditionForDate } from "../../../shared/SeasonalExperience";

const PackagedPassportRestartAcceptancePanel = lazy(() =>
  import("./PackagedPassportRestartAcceptancePanel").then((module) => ({ default: module.PackagedPassportRestartAcceptancePanel })),
);

type PassportRestartAcceptanceSurfaceProps = {
  pathname?: string;
};

export function PassportRestartAcceptanceSurface({ pathname }: PassportRestartAcceptanceSurfaceProps) {
  const currentPath = pathname ?? (typeof window === "undefined" ? "/" : window.location.pathname);
  const ownerSetupHref = `${currentPath}?view=workbench#owner-verification`;
  const edition = getEditionForDate(new Date());

  return <main className="wb-page" data-theme={edition.id}>
    <header className="wb-header">
      <BrandIdentity className="wb-brand" href={ownerSetupHref} label="OWNER-VERIFIED PASSPORT" ariaLabel="Return to BHG owner verification" />
      <div className="wb-header-state">
        <span className="wb-live-dot" />
        FIXED SYNTHETIC FLOW
        <a href={ownerSetupHref}>Owner setup</a>
      </div>
    </header>
    <div className="wb-shell">
      <section className="wb-intro" aria-labelledby="passport-acceptance-title">
        <p className="wb-kicker">FIRST SERVICE-BACKED PASSPORT JOURNEY</p>
        <h1 id="passport-acceptance-title">Save one cited item. Recover the same item after restart.</h1>
        <p>This focused screen is available from the installed BHG broker for one fixed synthetic agreement excerpt. It does not unlock the general workspace, real Passport data, Gmail, models, or PayPal operations.</p>
        <div className="wb-boundary-strip">
          <span>Fixed synthetic source</span>
          <span>Service-owned SQLCipher candidate</span>
          <span>Fresh owner verification</span>
          <span>General workspace stays locked</span>
        </div>
      </section>
      <section className="wb-card wb-passport-primary-workflow" aria-label="Service-backed synthetic Passport acceptance">
        <p className="wb-fineprint">If no owner credential is enrolled yet, return to BHG owner verification, set up Windows Hello or a security key, then continue here. The Passport save itself asks for a second, action-bound confirmation.</p>
        <Suspense fallback={<p className="wb-fineprint" role="status">Loading the service-backed Passport workflow...</p>}>
          <PackagedPassportRestartAcceptancePanel />
        </Suspense>
      </section>
      <footer className="wb-footer">
        <span>BHG | SEMPER MEMORIA</span>
        <span>ONE FIXED SYNTHETIC ITEM | NO PROVIDER WRITES</span>
        <a href={ownerSetupHref}>Return to owner verification</a>
      </footer>
    </div>
  </main>;
}

export default PassportRestartAcceptanceSurface;
