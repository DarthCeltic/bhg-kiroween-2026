import { useEffect, useMemo, useRef, useState } from "react";
import { CONNECTION_CAPABILITIES, connectionReadinessLabel, type ConnectionCapability } from "./connection-capability";
import { calendarConnectionHref, connectionsReturnPath, type ConnectionWorkspaceApp } from "./connection-navigation";
import { loadGoogleCalendarReadiness, type GoogleCalendarReadiness } from "./google-calendar";
import "./connections-workspace.css";

export type ConnectionSourceReference = { id: string; filename: string; sha256: string };
export type ConnectionTask = "money" | "watch" | "paypal" | "gmail" | "context" | "models" | "calendar";

export type ConnectionsWorkspaceProps = {
  app: ConnectionWorkspaceApp;
  focusOnMount?: boolean;
  onClose?: () => void;
  onOpenTask?: (task: ConnectionTask) => void;
  onImportLocalFile?: (file: File) => Promise<ConnectionSourceReference | null>;
  onOpenImportedSource?: (sourceID: string) => void;
  localImportBlockedReason?: string;
};

const MAX_LOCAL_FILE_BYTES = 1 << 20;

function isSupportedTextFile(file: File): boolean {
  return /\.(txt|md)$/iu.test(file.name) && file.size <= MAX_LOCAL_FILE_BYTES;
}

export function connectionTaskHref(task: ConnectionTask, returnTo: string): string {
  if (task === "calendar") return calendarConnectionHref(returnTo);
  const params = new URLSearchParams({ view: "workbench", panel: task, return_to: returnTo });
  return `/commitments/?${params.toString()}`;
}

function readinessClass(capability: ConnectionCapability): string {
  return `connection-readiness is-${capability.readiness}`;
}

type GoogleCalendarReadinessView =
  | { kind: "checking" }
  | { kind: "unavailable" }
  | { kind: "loaded"; readiness: GoogleCalendarReadiness };

function googleCalendarReadinessLabel(view: GoogleCalendarReadinessView): string {
  if (view.kind === "checking") return "Checking BHG setup";
  if (view.kind === "unavailable") return "BHG status unavailable";
  if (view.readiness.ready_to_connect) return "Ready · owner consent separate";
  const blocker = view.readiness.first_blocker === "protected_storage_qualification"
    ? "protected owner storage"
    : "approved Desktop OAuth client";
  return `Blocked · ${blocker}`;
}

function googleCalendarReadinessClass(view: GoogleCalendarReadinessView): string {
  if (view.kind === "checking") return "connection-readiness is-google-calendar-checking";
  if (view.kind === "unavailable") return "connection-readiness is-google-calendar-unavailable";
  return view.readiness.ready_to_connect
    ? "connection-readiness is-google-calendar-ready"
    : "connection-readiness is-blocked";
}

function googleCalendarBlockerDetail(readiness: GoogleCalendarReadiness): string {
  if (readiness.ready_to_connect) {
    return "BHG setup is ready for owner review. This catalog has not looked up an account, opened consent, or read provider events.";
  }
  const blockerID = readiness.first_blocker === "protected_storage_qualification"
    ? "protected_storage"
    : "desktop_oauth_client";
  const blocker = readiness.steps.find((step) => step.id === blockerID && step.state === "blocked")
    ?? readiness.steps.find((step) => step.state === "blocked");
  return blocker?.detail ?? "Review the current Google Calendar setup steps in Life Pulse.";
}

async function readUTF8File(file: File): Promise<string> {
  if (!isSupportedTextFile(file)) throw new Error("Choose one .txt or .md file no larger than 1 MiB.");
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
  } catch {
    throw new Error("The selected file is not valid UTF-8 text. No source was imported.");
  }
}

export function ConnectionsWorkspace({
  app,
  focusOnMount = false,
  onClose,
  onOpenTask,
  onImportLocalFile,
  onOpenImportedSource,
  localImportBlockedReason,
}: ConnectionsWorkspaceProps) {
  const [query, setQuery] = useState("");
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [scopeReviewOpen, setScopeReviewOpen] = useState(false);
  const [localPaused, setLocalPaused] = useState(false);
  const [localPreview, setLocalPreview] = useState("");
  const [localReceipt, setLocalReceipt] = useState<ConnectionSourceReference | null>(null);
  const [localError, setLocalError] = useState("");
  const [localBusy, setLocalBusy] = useState(false);
  const [expandedID, setExpandedID] = useState("");
  const [googleCalendarReadiness, setGoogleCalendarReadiness] = useState<GoogleCalendarReadinessView>({ kind: "checking" });
  const [googleCalendarRefresh, setGoogleCalendarRefresh] = useState(0);
  const fileInput = useRef<HTMLInputElement>(null);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const returnTo = connectionsReturnPath(app, typeof window === "undefined" ? "" : window.location.href);
  useEffect(() => {
    if (!focusOnMount) return;
    const heading = headingRef.current;
    if (!heading) return;
    heading.focus({ preventScroll: true });
    heading.scrollIntoView?.({ block: "start" });
  }, [focusOnMount]);
  useEffect(() => {
    let active = true;
    setGoogleCalendarReadiness({ kind: "checking" });
    void loadGoogleCalendarReadiness().then((readiness) => {
      if (active) setGoogleCalendarReadiness({ kind: "loaded", readiness });
    }).catch(() => {
      if (active) setGoogleCalendarReadiness({ kind: "unavailable" });
    });
    return () => { active = false; };
  }, [googleCalendarRefresh]);
  const visibleCapabilities = useMemo(() => {
    const normalized = query.trim().toLocaleLowerCase();
    if (!normalized) return CONNECTION_CAPABILITIES;
    return CONNECTION_CAPABILITIES.filter((entry) =>
      [entry.provider, entry.family, entry.operation, entry.reason ?? ""].join(" ").toLocaleLowerCase().includes(normalized));
  }, [query]);

  function clearLocalSelection() {
    setSelectedFile(null);
    setScopeReviewOpen(false);
    setLocalPreview("");
    setLocalReceipt(null);
    setLocalError("");
    setLocalPaused(false);
    if (fileInput.current) fileInput.current.value = "";
  }

  async function acceptLocalScope() {
    if (!selectedFile || localPaused || localBusy) return;
    setLocalError("");
    if (!isSupportedTextFile(selectedFile)) {
      setLocalError("Choose one .txt or .md file no larger than 1 MiB. No source was imported.");
      return;
    }
    setLocalBusy(true);
    try {
      if (app === "commitments" && onImportLocalFile) {
        const receipt = await onImportLocalFile(selectedFile);
        if (!receipt) {
          setLocalError(localImportBlockedReason ?? "BHG did not confirm a session import. The selected file remains local to this page.");
          return;
        }
        setLocalReceipt(receipt);
        setLocalPreview("");
        setScopeReviewOpen(false);
      } else {
        const text = await readUTF8File(selectedFile);
        setLocalPreview(text);
        setLocalReceipt(null);
        setScopeReviewOpen(false);
      }
    } catch (cause) {
      setLocalError(cause instanceof Error ? cause.message : "The selected file could not be read.");
    } finally {
      setLocalBusy(false);
    }
  }

  function openTask(task: ConnectionTask) {
    if (onOpenTask) {
      onOpenTask(task);
      return;
    }
    window.location.assign(connectionTaskHref(task, returnTo));
  }

  return (
    <section className={`bhg-connections bhg-connections-${app}`} aria-labelledby="bhg-connections-title" id="bhg-connections">
      <header className="bhg-connections-header">
        <div>
          <p className="bhg-connections-eyebrow">BHG · SOURCE ACCESS</p>
          <h2 id="bhg-connections-title" ref={headingRef} tabIndex={-1}>Connections</h2>
          <p>Choose one source for a specific task. Nothing is connected by opening this directory.</p>
        </div>
        {onClose && <button className="bhg-connections-close" type="button" onClick={onClose}>Return to this task</button>}
      </header>

      <div className="bhg-connections-boundary" role="note">
        <strong>Current candidate:</strong> local and synthetic paths are available for review. Real bank linking, real PayPal calls, and protected personal-data storage are not enabled here. Opening a source does not grant model use, sharing, sending, payment, or device control.
      </div>

      <div className="bhg-connection-examples" aria-label="Account-free source examples">
        <article className="bhg-connection-example">
          <div className="bhg-connection-example-heading"><span>01 · LOCAL FILE</span><span className={localPaused ? "is-paused" : ""}>{localPaused ? "PAUSED" : localReceipt ? "SESSION SOURCE" : localPreview ? "PAGE PREVIEW" : "NO ACCESS"}</span></div>
          <h3>Review one selected document</h3>
          <p>Choose a single UTF-8 text or Markdown file. BHG will not crawl its folder or send the bytes to a model or provider.</p>
          <label className="bhg-file-select" htmlFor="bhg-connections-file">Choose one document</label>
          <input
            ref={fileInput}
            id="bhg-connections-file"
            type="file"
            accept=".txt,.md,text/plain,text/markdown"
            disabled={localPaused || localBusy}
            onChange={(event) => {
              setLocalPreview("");
              setLocalReceipt(null);
              setLocalError("");
              setSelectedFile(event.currentTarget.files?.[0] ?? null);
              setScopeReviewOpen(false);
            }}
          />
          {selectedFile && <div className="bhg-local-selected" aria-live="polite">
            <p><strong>{selectedFile.name}</strong> · {selectedFile.size.toLocaleString()} bytes · one-file scope</p>
            <button type="button" className="bhg-connections-button secondary" onClick={() => { setLocalError(""); setScopeReviewOpen(true); }}>Review access</button>
          </div>}
          {scopeReviewOpen && selectedFile && <div className="bhg-scope-review" aria-label="Local document scope review">
            <strong>Review this exact access</strong>
            <dl>
              <div><dt>Source</dt><dd>{selectedFile.name}</dd></div>
              <div><dt>Fields</dt><dd>UTF-8 text only · no folder or neighboring files</dd></div>
              <div><dt>Purpose</dt><dd>Open and review this source in the current BHG task</dd></div>
              <div><dt>Lifetime</dt><dd>{app === "commitments" && onImportLocalFile ? "Current BHG core session after you import" : "This page only; cleared on return or erase"}</dd></div>
              <div><dt>Recipient</dt><dd>{app === "commitments" && onImportLocalFile ? "The local BHG core" : "This local page"} · no external provider or model</dd></div>
            </dl>
            {localImportBlockedReason && app === "commitments" && <p className="bhg-connections-error" role="status">{localImportBlockedReason}</p>}
            <div className="bhg-connections-actions">
              <button type="button" className="bhg-connections-button secondary" onClick={clearLocalSelection} disabled={localBusy}>Cancel · no read</button>
              <button type="button" className="bhg-connections-button primary" onClick={() => void acceptLocalScope()} disabled={localBusy || Boolean(localImportBlockedReason && app === "commitments" && onImportLocalFile)}>{localBusy ? "Reading…" : app === "commitments" && onImportLocalFile ? "Import this one file" : "Read this one file locally"}</button>
            </div>
          </div>}
          {localPreview && <div className="bhg-local-result">
            <strong>Exact local preview · no BHG core import</strong>
            <p>{selectedFile?.name} · {selectedFile?.size.toLocaleString()} bytes · current page memory</p>
            <details><summary>Open selected source</summary><pre>{localPreview}</pre></details>
          </div>}
          {localReceipt && <div className="bhg-local-result" role="status">
            <strong>Imported into the current BHG session</strong>
            <p>{localReceipt.filename} · source <code>{localReceipt.id}</code> · SHA-256 <code>{localReceipt.sha256}</code></p>
            <p>Clearing this page view does not delete the BHG session source. This candidate does not expose exact deletion from the shared picker.</p>
            {onOpenImportedSource && <button type="button" className="bhg-connections-button secondary" onClick={() => onOpenImportedSource(localReceipt.id)}>Open source in Evidence</button>}
          </div>}
          {localError && <p className="bhg-connections-error" role="alert">{localError}</p>}
          {(localPreview || localReceipt) && <div className="bhg-connections-actions">
            <button type="button" className="bhg-connections-button secondary" onClick={() => setLocalPaused((paused) => !paused)}>{localPaused ? "Resume file picker" : "Pause file picker"}</button>
            <button type="button" className="bhg-connections-button quiet" onClick={clearLocalSelection}>Clear this page view</button>
          </div>}
        </article>

        <article className="bhg-connection-example">
          <div className="bhg-connection-example-heading"><span>02 · MONEY</span><span>SYNTHETIC ACCOUNT</span></div>
          <h3>Review account activity before payday</h3>
          <p>Try a bank-shaped sample with current and available balances, a pending-to-posted correction, and an explicit cashflow result. The source is synthetic and page-memory only.</p>
          <dl className="bhg-connection-facts">
            <div><dt>Provider</dt><dd>Sample Community Bank · fixture</dd></div>
            <div><dt>Reach</dt><dd>One selected checking account · 30-day example</dd></div>
            <div><dt>First connection</dt><dd>Scope review, empty first read, then a separate sample update</dd></div>
            <div><dt>Stop access</dt><dd>Pause, disconnect, and erase are separate controls</dd></div>
          </dl>
          <button type="button" className="bhg-connections-button primary" onClick={() => openTask("money")}>Open the cashflow plan and source review</button>
        </article>

        <article className="bhg-connection-example">
          <div className="bhg-connection-example-heading"><span>03 · WATCH</span><span>ONE READ ONLY</span></div>
          <h3>Review Cisco Catalyst inventory</h3>
          <p>Open the existing bounded adapter. It reads at most one device’s family and software version; it cannot configure a network device.</p>
          <dl className="bhg-connection-facts">
            <div><dt>Destination</dt><dd>Fixed sandboxdnac2.cisco.com:443</dd></div>
            <div><dt>Scope</dt><dd>Owner-started request · no scheduled reads</dd></div>
            <div><dt>Last check</dt><dd>ROG TLS preflight reported hostname and chain validation failure before HTTP; live read remains unverified</dd></div>
          </dl>
          <button type="button" className="bhg-connections-button secondary" onClick={() => openTask("watch")}>Open Cisco Watch</button>
        </article>
      </div>

      <section className="bhg-connection-directory" aria-labelledby="bhg-connection-directory-title">
        <div className="bhg-connection-directory-heading">
          <div><p className="bhg-connections-eyebrow">NO DEFAULT ACCESS</p><h3 id="bhg-connection-directory-title">Browse services and capabilities</h3></div>
          <label htmlFor="bhg-connection-search">Find an integration
            <input id="bhg-connection-search" type="search" value={query} onChange={(event) => setQuery(event.currentTarget.value)} placeholder="Plaid, Chime, calendar…" />
          </label>
        </div>
        <div className="bhg-connection-directory-list">
          {visibleCapabilities.map((entry) => <article className="bhg-connection-directory-item" data-capability-id={entry.id} key={entry.id}>
            <div className="bhg-connection-directory-summary">
              <span className="bhg-connection-family">{entry.family}</span>
              <h4>{entry.provider}</h4>
              <p>{entry.operation}</p>
            </div>
            <div className="bhg-connection-directory-status">
              <span className={entry.id === "google-calendar" ? googleCalendarReadinessClass(googleCalendarReadiness) : readinessClass(entry)}>
                {entry.id === "google-calendar" ? googleCalendarReadinessLabel(googleCalendarReadiness) : connectionReadinessLabel(entry.readiness)}
              </span>
              {entry.route && entry.id !== "google-calendar" && <button type="button" className="bhg-connections-button quiet" onClick={() => openTask(entry.route!)}>Open workspace</button>}
              <button type="button" className="bhg-connections-button quiet" aria-expanded={expandedID === entry.id} onClick={() => setExpandedID((current) => current === entry.id ? "" : entry.id)}>{expandedID === entry.id ? "Hide scope" : "Review scope"}</button>
            </div>
            {entry.id === "google-calendar" && <div className="bhg-connection-calendar-status">
              <p role="status" aria-live="polite">{googleCalendarReadiness.kind === "checking"
                ? "Checking current BHG Google Calendar setup readiness…"
                : googleCalendarReadiness.kind === "unavailable"
                  ? "BHG could not refresh Google Calendar setup status. No account lookup or provider request was started."
                  : googleCalendarReadiness.readiness.ready_to_connect
                    ? "Google Calendar setup is ready for an owner to review consent. No account lookup, consent handoff, or event read starts from this directory."
                    : `Google Calendar setup is blocked at: ${googleCalendarReadiness.readiness.first_blocker === "protected_storage_qualification" ? "protected owner storage" : "approved Desktop OAuth client"}. ${googleCalendarBlockerDetail(googleCalendarReadiness.readiness)}`}</p>
              <div className="bhg-connections-actions">
                <button type="button" className="bhg-connections-button quiet" disabled={googleCalendarReadiness.kind === "checking"} onClick={() => setGoogleCalendarRefresh((current) => current + 1)}>Refresh Google status</button>
                <button type="button" className="bhg-connections-button quiet" onClick={() => openTask("calendar")}>Open Google Calendar in Life Pulse</button>
              </div>
            </div>}
            {expandedID === entry.id && <div className="bhg-connection-directory-detail">
              <dl>
                <div><dt>Descriptor</dt><dd><code>{entry.contractVersion}</code> · capability v{entry.capabilityVersion} · <code>{entry.adapterVersion}</code></dd></div>
                <div><dt>Default</dt><dd>No access until you choose a source and purpose</dd></div>
                <div><dt>Operation</dt><dd>{entry.operation}</dd></div>
                <div><dt>Provider or OS permission</dt><dd>{entry.providerPermission}</dd></div>
                <div><dt>Requested fields</dt><dd>{entry.requestedFields}</dd></div>
                <div><dt>Resource and history</dt><dd>{entry.scope} · {entry.historyWindow}</dd></div>
                <div><dt>Purpose</dt><dd>{entry.purpose}</dd></div>
                <div><dt>Recipient</dt><dd>{entry.recipient}</dd></div>
                <div><dt>Read frequency</dt><dd>{entry.frequency}</dd></div>
                <div><dt>Freshness</dt><dd>{entry.freshness}</dd></div>
                <div><dt>Custody and retention</dt><dd>{entry.retention}</dd></div>
                <div><dt>Offline path</dt><dd>{entry.offlineFallback}</dd></div>
                <div><dt>Fixtures</dt><dd>{entry.fixtureIDs.length > 0 ? entry.fixtureIDs.join("; ") : "No fixture is loaded for this source"}</dd></div>
                <div><dt>Conformance</dt><dd>{entry.conformance}</dd></div>
                <div><dt>Phase receipt</dt><dd>{entry.phaseReceipt}</dd></div>
                <div><dt>Stop or remove</dt><dd>{entry.revoke}</dd></div>
              </dl>
              {entry.reason && <p className="bhg-connection-unavailable"><strong>Current reason:</strong> {entry.reason}</p>}
              {(entry.id === "google-calendar" || entry.id === "microsoft-calendar") && entry.nextStep && <p className="bhg-connection-unavailable"><strong>Next step:</strong> {entry.nextStep}</p>}
            </div>}
          </article>)}
          {visibleCapabilities.length === 0 && <p className="bhg-connections-empty">No integration matches that search.</p>}
        </div>
      </section>

      <footer className="bhg-connections-footer">
        <span>Every operation starts with no access.</span>
        <span>Pause, provider disconnect, and erasure have different effects; provider controls are not offered while no provider is connected.</span>
        <span>The local and synthetic controls apply only to the exact source shown in their task.</span>
      </footer>
    </section>
  );
}

export default ConnectionsWorkspace;
