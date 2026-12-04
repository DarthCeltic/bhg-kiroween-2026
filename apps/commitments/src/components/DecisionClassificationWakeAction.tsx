import { lazy, Suspense, useState } from "react";

const DecisionClassificationClientPanel = lazy(() => import("./DecisionClassificationClientPanel").then((module) => ({ default: module.DecisionClassificationClientPanel })));

export type DecisionClassificationWakeActionProps = {
  wakeID: string;
  eventKind: string;
  hasText: boolean;
  referenceOnly: boolean;
  queued: boolean;
};

export function shouldOfferDecisionClassification(input: Pick<DecisionClassificationWakeActionProps, "eventKind" | "hasText" | "referenceOnly" | "queued">): boolean {
  return input.queued && input.hasText && !input.referenceOnly && input.eventKind.trim() !== "" && input.eventKind !== "source.snapshot_comparison.changed";
}

export function DecisionClassificationWakeAction({ wakeID, eventKind, hasText, referenceOnly, queued }: DecisionClassificationWakeActionProps) {
  const [open, setOpen] = useState(false);
  if (!shouldOfferDecisionClassification({ eventKind, hasText, referenceOnly, queued })) return null;

  return (
    <>
      <button type="button" className="wb-button secondary text-button" aria-expanded={open} onClick={() => setOpen((current) => !current)}>
        {open ? "Close fixed-choice review" : "Review for agreement change"}
      </button>
      {open && <section className="wb-event-review-panel" aria-label={`Fixed-choice review for ${eventKind}`}>
        <div className="wb-card-heading">
          <div><span className="wb-overline">F09 · OWNER-TRIGGERED LOCAL REVIEW</span><h3>Check this event for an agreement change</h3></div>
          <button type="button" className="wb-button text-button" onClick={() => setOpen(false)}>Close</button>
        </div>
        <p>The event remains untrusted. BHG will show the exact packet, fixed task, selected model, digest, and local destination before separate consent. A result is a session-only proposal; it cannot change an assertion, save memory, approve an operation, or contact a provider.</p>
        <Suspense fallback={<p className="wb-fineprint" role="status">Loading the exact local review…</p>}>
          <DecisionClassificationClientPanel wakeID={wakeID} />
        </Suspense>
      </section>}
    </>
  );
}

export default DecisionClassificationWakeAction;
