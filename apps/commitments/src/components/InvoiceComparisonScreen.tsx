import { useState } from "react";
import { BrandIdentity } from "../../../shared/BrandIdentity";
import PayPalInvoiceReadPanel from "./PayPalInvoiceReadPanel";
import { syntheticPaperlessFixture } from "../SyntheticPaperlessPreview";

type SelectedApprovalReadiness = {
  approval_id: string;
  operation_id: string;
  status: "current" | "missing" | "expired" | "revoked" | "stale" | "consumed" | "mismatched" | "unverified";
  current: boolean;
  owner_proof_verified: boolean;
  checked_at: string;
  blockers: string[];
  read_only: true;
  provider_writes_enabled: false;
};
import "./invoice-comparison.css";

const invoiceComparison = {
  sourceID: "paperless-synthetic-contractor-agreement",
  v1: {
    reference: `fixture://paperless/${syntheticPaperlessFixture.documentID}/v1`,
    quote: syntheticPaperlessFixture.versions.v1.quote,
    hours: 4,
    rate: 100,
    total: 400,
  },
  v2: {
    reference: `fixture://paperless/${syntheticPaperlessFixture.documentID}/v2`,
    quote: syntheticPaperlessFixture.versions.v2.quote,
    hours: 4,
    rate: 95,
    total: 380,
  },
} as const;

const sandboxInvoiceIDPattern = /^[A-Za-z0-9_-]{1,128}$/;
const approvalIDPattern = /^apr_[a-f0-9]{32}$/;

export default function InvoiceComparisonScreen() {
  const [sandboxInvoiceID, setSandboxInvoiceID] = useState("");
  const [readConsentPrepared, setReadConsentPrepared] = useState(false);
  const [selectedApprovalID, setSelectedApprovalID] = useState("");
  const [approvalReadiness, setApprovalReadiness] = useState<SelectedApprovalReadiness | null>(null);
  const [approvalReadinessError, setApprovalReadinessError] = useState("");
  const [approvalReadinessBusy, setApprovalReadinessBusy] = useState(false);
  const validSandboxInvoiceID = sandboxInvoiceIDPattern.test(sandboxInvoiceID.trim());
  const normalizedApprovalID = selectedApprovalID.trim();
  const validApprovalID = approvalIDPattern.test(normalizedApprovalID);
  const workbenchURL = `${window.location.pathname}?view=workbench#paypal-draft-form`;
  const homeURL = `${window.location.pathname}?view=workbench&mode=synthetic-preview`;

  const checkOldApprovalReadiness = async () => {
    if (!validApprovalID) return;
    setApprovalReadinessBusy(true);
    setApprovalReadiness(null);
    setApprovalReadinessError("");
    try {
      const response = await fetch(`/api/v1/execution/approvals/${encodeURIComponent(normalizedApprovalID)}/readiness`, {
        method: "GET",
        credentials: "same-origin",
        cache: "no-store",
        headers: { Accept: "application/json" },
      });
      const payload = await response.json().catch(() => null) as SelectedApprovalReadiness | { error?: string } | null;
      if (!response.ok) {
        const message = payload && typeof payload === "object" && "error" in payload && typeof payload.error === "string"
          ? payload.error
          : `The local approval check returned HTTP ${response.status}.`;
        throw new Error(message);
      }
      if (!payload || !("approval_id" in payload) || payload.approval_id !== normalizedApprovalID ||
        !approvalIDPattern.test(payload.approval_id) || !("operation_id" in payload) ||
        !/^op_[a-f0-9]{32}$/.test(payload.operation_id) || !("status" in payload) ||
        !["current", "missing", "expired", "revoked", "stale", "consumed", "mismatched", "unverified"].includes(payload.status) ||
        typeof payload.current !== "boolean" || typeof payload.owner_proof_verified !== "boolean" ||
        typeof payload.checked_at !== "string" || !Number.isFinite(Date.parse(payload.checked_at)) ||
        !Array.isArray(payload.blockers) || !payload.blockers.every((blocker) => typeof blocker === "string") ||
        payload.read_only !== true || payload.provider_writes_enabled !== false) {
        throw new Error("The local ledger returned an invalid approval-ID readiness response.");
      }
      setApprovalReadiness(payload as SelectedApprovalReadiness);
    } catch (cause) {
      setApprovalReadinessError(cause instanceof Error ? cause.message : "The local approval status could not be checked.");
    } finally {
      setApprovalReadinessBusy(false);
    }
  };

  return (
    <main className="bhg-page synthetic-preview-page invoice-comparison-page">
      <header className="synthetic-preview-header">
        <BrandIdentity className="synthetic-preview-brand" href={homeURL} label="COMMITMENTS" ariaLabel="BHG Commitments" />
        <div className="synthetic-preview-header-state"><span className="synthetic-preview-dot" />SYNTHETIC COMPARISON</div>
        <a className="synthetic-preview-return" href={workbenchURL}>Open Workbench <span aria-hidden="true">↗</span></a>
      </header>

      <section className="invoice-comparison-shell" aria-labelledby="invoice-comparison-title">
        <div className="invoice-comparison-hero">
          <div>
            <span className="synthetic-preview-kicker">PAYPAL INVOICING · READ-ONLY REVIEW</span>
            <h1 id="invoice-comparison-title">One source change. One approval goes stale.</h1>
            <p>Compare the exact cited terms, see why the USD 400 approval cannot carry forward, then inspect the local invoice-read contract.</p>
          </div>
          <aside className="invoice-comparison-boundary" aria-label="Current provider boundary">
            <span className="synthetic-preview-overline">CURRENT PROVIDER BOUNDARY</span>
            <strong>No Sandbox request from this screen</strong>
            <span>External reads need qualified same-user isolation and a separate owner read consent.</span>
            <span>All six provider-write gates remain closed.</span>
          </aside>
        </div>

        <div className="invoice-comparison-disclosure" role="note">
          <strong>Synthetic business terms.</strong> Both passages are fixed sample text. The comparison is a local review surface; it does not create an invoice or contact PayPal.
        </div>

        <section className="invoice-comparison-pair" aria-label="Exact source passages and invoice calculations">
          <article className="invoice-comparison-source invoice-comparison-source--original">
            <header><span>V1 · ORIGINAL TERMS</span><strong>Current only before amendment</strong></header>
            <p className="invoice-comparison-reference">Source: <code>{invoiceComparison.v1.reference}</code></p>
            <blockquote>{invoiceComparison.v1.quote}</blockquote>
            <dl>
              <div><dt>Hours</dt><dd>{invoiceComparison.v1.hours}</dd></div>
              <div><dt>Rate</dt><dd>USD {invoiceComparison.v1.rate.toFixed(2)} / hour</dd></div>
              <div><dt>Total</dt><dd>USD {invoiceComparison.v1.total.toFixed(2)}</dd></div>
            </dl>
          </article>
          <article className="invoice-comparison-source invoice-comparison-source--amended">
            <header><span>V2 · AMENDMENT</span><strong>Fresh evidence basis</strong></header>
            <p className="invoice-comparison-reference">Source: <code>{invoiceComparison.v2.reference}</code></p>
            <blockquote>{invoiceComparison.v2.quote}</blockquote>
            <dl>
              <div><dt>Hours</dt><dd>{invoiceComparison.v2.hours}</dd></div>
              <div><dt>Rate</dt><dd>USD {invoiceComparison.v2.rate.toFixed(2)} / hour</dd></div>
              <div><dt>Total</dt><dd>USD {invoiceComparison.v2.total.toFixed(2)}</dd></div>
            </dl>
          </article>
        </section>

        <section className="invoice-comparison-stale" aria-labelledby="invoice-comparison-stale-title">
          <div>
            <span className="invoice-comparison-status">APPROVAL-ID-BOUND LEDGER READ · READ ONLY</span>
            <h2 id="invoice-comparison-stale-title">Check the old $400 approval.</h2>
            <p>Paste the exact approval ID from the saved V1 synthetic draft. BHG reads readiness for that approval ID and displays the ledger’s returned status and blocker; it does not infer staleness from this comparison.</p>
          </div>
          <dl>
            <div><dt>Provider create calls from this page</dt><dd>0</dd></div>
            <div><dt>Fresh V2 approval</dt><dd>Required</dd></div>
            <div><dt>Six write gates</dt><dd>Not qualified</dd></div>
          </dl>
          <div className="invoice-comparison-approval-check">
            <label htmlFor="old-v1-approval-id">Selected V1 approval ID
              <input id="old-v1-approval-id" type="text" value={selectedApprovalID} onChange={(event) => {
                setSelectedApprovalID(event.target.value);
                setApprovalReadiness(null);
                setApprovalReadinessError("");
              }} maxLength={36} autoComplete="off" spellCheck={false} placeholder="apr_…" />
            </label>
            <button type="button" onClick={() => void checkOldApprovalReadiness()} disabled={!validApprovalID || approvalReadinessBusy}>
              {approvalReadinessBusy ? "Checking the saved approval…" : "Check the old $400 approval"}
            </button>
            {approvalReadinessError && <p role="alert">{approvalReadinessError}</p>}
            {approvalReadiness && approvalReadiness.approval_id === normalizedApprovalID && (
              <div role={approvalReadiness.status === "stale" ? "alert" : "status"}>
                <strong>Ledger status: {approvalReadiness.status.replaceAll("_", " ")}.</strong>
                <p>Approval <code>{approvalReadiness.approval_id}</code> · operation <code>{approvalReadiness.operation_id}</code> · owner-proof history {approvalReadiness.owner_proof_verified ? "verified" : "not verified"} · checked {new Date(approvalReadiness.checked_at).toLocaleString()}.</p>
                {approvalReadiness.blockers.length > 0 && <ul>{approvalReadiness.blockers.map((blocker, index) => <li key={`${approvalReadiness.approval_id}-${index}`}>{blocker}</li>)}</ul>}
              </div>
            )}
          </div>
          <p className="invoice-comparison-claim-boundary">This calls only the owner-verified, read-only local approval-readiness route. It does not call PayPal. The corrected USD 380 draft still needs fresh exact owner approval and all six current execution gates.</p>
        </section>

        <section className="invoice-comparison-read-prep" aria-labelledby="invoice-read-prep-title">
          <div className="invoice-comparison-section-heading">
            <div><span className="synthetic-preview-overline">ONE OWNER-SELECTED READ · PREPARED ONLY</span><h2 id="invoice-read-prep-title">Prepare a same-ID Sandbox invoice read</h2></div>
            <span className="invoice-comparison-status invoice-comparison-status--blocked">BLOCKED · NO PROVIDER CALL</span>
          </div>
          <p>Enter the exact invoice ID only when Owner selects an existing synthetic Sandbox invoice. The consent checkbox below stays in this page and is not sent or saved. The read action is disabled until protected same-user isolation and the seller/app evidence chain are available.</p>
          <div className="invoice-comparison-read-fields">
            <label htmlFor="sandbox-invoice-id">Selected Sandbox invoice ID
              <input id="sandbox-invoice-id" type="text" value={sandboxInvoiceID} onChange={(event) => { setSandboxInvoiceID(event.target.value); setReadConsentPrepared(false); }} maxLength={128} autoComplete="off" spellCheck={false} placeholder="Owner-selected invoice ID" />
            </label>
            <label className="invoice-comparison-consent">
              <input type="checkbox" checked={readConsentPrepared} onChange={(event) => setReadConsentPrepared(event.target.checked)} disabled={!validSandboxInvoiceID} />
              <span>Prepare one read-only GET for this exact ID in a later qualified run. This page does not record or consume consent.</span>
            </label>
            <button type="button" disabled>Read this Sandbox invoice</button>
          </div>
          <p className="invoice-comparison-blocker"><strong>First blocker:</strong> the packaged service has no qualified external-read capability on this runtime. The selected seller/app composite also lacks a protected persisted dashboard receipt producer and verified-history loader. No credentials are loaded and no provider request is made here.</p>
        </section>

        <section className="invoice-comparison-local-read" aria-labelledby="synthetic-invoice-fixture-title">
          <div className="invoice-comparison-section-heading">
            <div><span className="synthetic-preview-overline">LOCAL EXECUTION FIXTURE · NOT PAYPAL SANDBOX</span><h2 id="synthetic-invoice-fixture-title">Exercise the existing read-only backend</h2></div>
            <span>Deterministic synthetic data</span>
          </div>
          <p>This separate local fixture panel lists synthetic invoice IDs, then sends the selected same ID to BHG's detail route. The backend returns redacted fixture data and a response-only receipt; it never contacts PayPal.</p>
          <PayPalInvoiceReadPanel />
        </section>

        <footer className="invoice-comparison-footer">
          <span>NO INVOICE SEND · NO PAYMENT RECORDING · NO PROVIDER WRITE</span>
          <a href={workbenchURL}>Open the Workbench draft review <span aria-hidden="true">→</span></a>
        </footer>
      </section>
    </main>
  );
}
