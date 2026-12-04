import { useMemo, useRef, useState } from "react";
import {
  CATALYST_RECORD_MAX_BYTES,
  importLiveCatalystInventoryResult,
  importCatalystInventoryPair,
  parseCatalystInventoryRecordText,
  SYNTHETIC_CATALYST_INVENTORY_RECORD_TEXTS,
  type CatalystInventoryReadReceipt,
  type CatalystInventoryObservation,
  type ImportedCatalystLiveRead,
  type ImportedCatalystPair,
} from "./catalyst-inventory-synthetic-fixture";
import "./catalyst-inventory-panel.css";

type LoadState = "idle" | "ready" | "denied" | "disconnected" | "invalid";
type CatalystPanelState = {
  loadState: LoadState;
  lastGood: ImportedCatalystPair | null;
  lastGoodLive: ImportedCatalystLiveRead | null;
  latestLiveRead: ImportedCatalystLiveRead | null;
  message: string;
};

export function catalystSampleStatusMessage(state: LoadState, message = ""): string {
  if (state === "denied") return `Read denied. The last good source result remains available; no automatic retry was sent.${message ? ` ${message}` : ""}`;
  if (state === "disconnected") return `Read disconnected. The last good source result remains available; no automatic retry was sent.${message ? ` ${message}` : ""}`;
  if (state === "invalid") return `Selected input was rejected before import. The last good source result remains available.${message ? ` ${message}` : ""}`;
  if (state === "ready" && message) return message;
  if (state === "ready") return "Two normalized synthetic records were imported and compared through the normal BHG session source contract.";
  return "No inventory pair is loaded. Nothing has been read from Cisco.";
}

export function catalystCenterReadFailureMessage(status: number, payload: unknown): string {
  const providerError = typeof payload === "object" && payload !== null && !Array.isArray(payload) &&
    typeof (payload as { error?: unknown }).error === "string" ? (payload as { error: string }).error : "";
  if (status === 502 && providerError.includes("TLS certificate") && providerError.includes("before authentication") && providerError.includes("no credentials or inventory request were sent")) {
    return "BHG could not verify Cisco's TLS certificate before authentication. No credentials or inventory request were sent; check the connection and certificate before another attempt.";
  }
  if (status === 502 && providerError.includes("TLS") && providerError.includes("authentication already succeeded")) {
    return "BHG authenticated with Cisco, then could not verify TLS for the inventory read. Credentials were already sent in the preceding authentication step; the inventory request was not sent over the unverified connection. Check the certificate before another attempt.";
  }
  return `BHG Catalyst Center read was refused (HTTP ${status}); the last good result remains available.`;
}

export function preserveCatalystLastGood(current: CatalystPanelState, attempt: {
  pair?: ImportedCatalystPair;
  liveRead?: ImportedCatalystLiveRead;
  state: LoadState;
  message?: string;
}): CatalystPanelState {
  return {
    loadState: attempt.state,
    lastGood: attempt.pair ?? current.lastGood,
    lastGoodLive: attempt.liveRead?.observation ? attempt.liveRead : current.lastGoodLive,
    latestLiveRead: attempt.liveRead ?? current.latestLiveRead,
    message: attempt.message ?? "",
  };
}

async function readSelectedRecord(file: File): Promise<string> {
  if (file.size > CATALYST_RECORD_MAX_BYTES) throw new Error("Each selected inventory record is limited to 4 KiB.");
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
  } catch {
    throw new Error("A selected file is not valid UTF-8.");
  }
}

function fieldLabel(field: string): string {
  if (field === "family") return "Product family";
  if (field === "softwareVersion") return "Software version";
  if (field === "observedAt") return "Observation time";
  return "Source scope";
}

function fieldLine(observation: CatalystInventoryObservation, field: string): string {
  const starts: Record<string, string> = {
    family: "Product family (family): ",
    softwareVersion: "Software version (softwareVersion): ",
    observedAt: "Observed at (UTC): ",
    sourceScope: "Source scope: ",
  };
  const prefix = starts[field];
  return observation.sourceText.split("\n").find((line) => line.startsWith(prefix)) ?? "Field was not present in the exact source text.";
}

function ObservationCard({ observation, retainedAfterFailure, liveReceipt }: {
  observation: CatalystInventoryObservation;
  retainedAfterFailure: boolean;
  liveReceipt?: CatalystInventoryReadReceipt;
}) {
  return <article className="catalyst-watch-observation" id={`catalyst-source-${observation.revision.toLowerCase()}`} aria-label={`Last good observation ${observation.revision}`}>
    <div className="catalyst-watch-last-good-heading">
      <strong>Observation {observation.revision}{retainedAfterFailure ? " · retained last good" : " · imported"}</strong>
      <span>session source · {observation.source.sha256.slice(0, 12)}…</span>
    </div>
    <dl>
      <div><dt>Product family · family</dt><dd>{observation.family}</dd></div>
      <div><dt>Software version · softwareVersion</dt><dd>{observation.softwareVersion}</dd></div>
      <div><dt>Observed at · UTC</dt><dd>{new Date(observation.observedAt).toLocaleString("en-US", { timeZone: "UTC", dateStyle: "medium", timeStyle: "short" })} UTC</dd></div>
      <div><dt>Source scope</dt><dd>{observation.sourceScope}</dd></div>
    </dl>
    <details className="catalyst-watch-citation">
      <summary>Inspect exact imported source and local provenance</summary>
      <p><strong>{observation.source.filename}</strong> · session source ID <code>{observation.source.id}</code> · SHA-256 <code>{observation.source.sha256}</code></p>
      <pre>{observation.sourceText}</pre>
      <dl>
        <div><dt>Local record schema</dt><dd>{observation.schemaVersion}</dd></div>
        <div><dt>Documented API contract</dt><dd>{observation.apiVersion}</dd></div>
        <div><dt>Operation</dt><dd><code>{observation.operation}</code></dd></div>
        <div><dt>Retained input fields</dt><dd>family, softwareVersion, observedAt, sourceScope</dd></div>
      </dl>
      <a href={observation.citationURL} target="_blank" rel="noreferrer">Cisco API reference: Get Device List</a>
      {observation.origin === "live" && liveReceipt ? <dl>
        <div><dt>Read receipt · SHA-256</dt><dd><code>{liveReceipt.result_sha256}</code></dd></div>
        <div><dt>Read boundary</dt><dd>One GET · at most one projected record · read only · credentials and raw response not retained</dd></div>
        <div><dt>Provider response version field</dt><dd>{liveReceipt.provider_response_version || "Not reported"}</dd></div>
      </dl> : <p>The citation describes the API contract. It does not verify this selected synthetic record's origin.</p>}
    </details>
  </article>;
}

export default function CatalystInventoryPanel() {
  const [panel, setPanel] = useState<CatalystPanelState>({
    loadState: "idle", lastGood: null, lastGoodLive: null, latestLiveRead: null, message: "",
  });
  const [selectedFiles, setSelectedFiles] = useState<File[]>([]);
  const [confirmedSynthetic, setConfirmedSynthetic] = useState(false);
  const [confirmedLive, setConfirmedLive] = useState(false);
  const [busy, setBusy] = useState(false);
  const usernameInput = useRef<HTMLInputElement>(null);
  const passwordInput = useRef<HTMLInputElement>(null);
  const comparison = useMemo(() => panel.lastGood?.comparison ?? null, [panel.lastGood]);
  const pair = panel.lastGood?.observations ?? null;

  async function importTexts(texts: readonly [string, string]) {
    if (busy || !confirmedSynthetic) return;
    setBusy(true);
    setPanel((current) => ({ ...current, message: "" }));
    try {
      // Validate the entire pair before the first session import call.
      parseCatalystInventoryRecordText(texts[0]);
      parseCatalystInventoryRecordText(texts[1]);
      const result = await importCatalystInventoryPair(texts);
      setPanel((current) => preserveCatalystLastGood(current, { state: "ready", pair: result }));
      setSelectedFiles([]);
    } catch (cause) {
      const detail = cause instanceof Error ? cause.message : "The selected pair could not be imported.";
      const failureState: LoadState = /HTTP (401|403|409)/.test(detail) ? "denied" : /HTTP 5\d\d|fetch|network|disconnected/i.test(detail) ? "disconnected" : "invalid";
      setPanel((current) => preserveCatalystLastGood(current, { state: failureState, message: detail }));
    } finally {
      setBusy(false);
    }
  }

  function simulateFailure(state: "denied" | "disconnected") {
    setPanel((current) => preserveCatalystLastGood(current, {
      state,
      message: "Simulated locally; this control sent no request.",
    }));
  }

  async function importSelectedPair() {
    if (selectedFiles.length !== 2) return;
    try {
      const texts = await Promise.all(selectedFiles.map(readSelectedRecord)) as [string, string];
      await importTexts(texts);
      const input = document.getElementById("catalyst-record-files") as HTMLInputElement | null;
      if (input) input.value = "";
    } catch (cause) {
      const detail = cause instanceof Error ? cause.message : "The selected files could not be read.";
      setPanel((current) => preserveCatalystLastGood(current, { state: "invalid", message: detail }));
      setSelectedFiles([]);
      const input = document.getElementById("catalyst-record-files") as HTMLInputElement | null;
      if (input) input.value = "";
    }
  }

  async function readLiveInventory() {
    if (busy || !confirmedLive) return;
    const username = usernameInput.current?.value ?? "";
    const password = passwordInput.current?.value ?? "";
    if (!username || !password) {
      setPanel((current) => preserveCatalystLastGood(current, { state: "invalid", message: "Enter the sandbox credentials for this one read." }));
      return;
    }
    setBusy(true);
    setPanel((current) => ({ ...current, message: "" }));
    try {
      const response = await fetch("/api/v1/catalyst/inventory-read", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username, password }),
        cache: "no-store",
      });
      if (usernameInput.current) usernameInput.current.value = "";
      if (passwordInput.current) passwordInput.current.value = "";
      let payload: unknown;
      try { payload = await response.json(); } catch { payload = null; }
      if (!response.ok) throw new Error(catalystCenterReadFailureMessage(response.status, payload));
      const imported: ImportedCatalystLiveRead = await importLiveCatalystInventoryResult(payload);
      const message = imported.observation
        ? "One redacted family/version observation from a direct BHG Cisco read was imported and read back. No temporal device comparison was inferred."
        : "BHG completed one read and Cisco returned zero inventory records. No source was imported; the last good observation remains available if one was previously loaded.";
      setPanel((current) => preserveCatalystLastGood(current, {
        state: "ready",
        liveRead: imported,
        message,
      }));
      setSelectedFiles([]);
      const fileInput = document.getElementById("catalyst-record-files") as HTMLInputElement | null;
      if (fileInput) fileInput.value = "";
    } catch (cause) {
      const detail = cause instanceof Error ? cause.message : "The BHG Catalyst Center read could not be verified.";
      const failureState: LoadState = /HTTP (401|403|409)/.test(detail) ? "denied" : /HTTP 5\d\d|fetch|network|disconnected|could not verify/i.test(detail) ? "disconnected" : "invalid";
      setPanel((current) => preserveCatalystLastGood(current, { state: failureState, message: detail }));
    } finally {
      if (usernameInput.current) usernameInput.current.value = "";
      if (passwordInput.current) passwordInput.current.value = "";
      setConfirmedLive(false);
      setBusy(false);
    }
  }

  const detailMessage = panel.message;
  const badge = panel.latestLiveRead?.observation === null ? "LIVE READ · ZERO RECORDS" : panel.lastGoodLive ? "DIRECT CISCO · REDACTED" : "SYNTHETIC · NOT LIVE";
  const failedRead = panel.loadState === "denied" || panel.loadState === "disconnected" || panel.loadState === "invalid";

  return <section className="catalyst-watch-panel" aria-labelledby="catalyst-watch-title">
    <header className="catalyst-watch-heading">
      <div>
        <span className="wb-overline">WATCH · CISCO INVENTORY EXAMPLE</span>
        <h3 id="catalyst-watch-title">Catalyst Center inventory</h3>
      </div>
      <span className="catalyst-watch-badge">{badge}</span>
    </header>
    <p className="catalyst-watch-intro">Import two original synthetic timepoints for the Watch comparison, or authorize one bounded read-only request through BHG to Cisco Catalyst Center Always On. The live path requests at most one inventory record and projects only family and softwareVersion, plus BHG observation metadata. It imports that one exact normalized source and reads it back; it does not compare different devices as if they were timepoints. Credentials are sent only in the local request body and are not retained.</p>
    <p className="catalyst-watch-status" role="status" aria-live="polite">{catalystSampleStatusMessage(panel.loadState, detailMessage)}</p>
    {!panel.lastGoodLive && <p className="catalyst-watch-help" role="status">No live inventory observation has been successfully imported in this session.</p>}
    <fieldset className="catalyst-watch-confirm">
      <legend>Confirm this synthetic import</legend>
      <label><input type="checkbox" checked={confirmedSynthetic} onChange={(event) => setConfirmedSynthetic(event.target.checked)} /> I selected original synthetic records for this session-only example.</label>
    </fieldset>
    <label className="catalyst-watch-file-label" htmlFor="catalyst-record-files">Choose two JSON records</label>
    <input id="catalyst-record-files" className="catalyst-watch-file" type="file" accept="application/json,.json" multiple onChange={(event) => {
      const files = Array.from(event.currentTarget.files ?? []);
      if (files.length !== 2) {
        setSelectedFiles([]);
        if (files.length > 0) {
          setPanel((current) => preserveCatalystLastGood(current, { state: "invalid", message: "Select exactly two record files." }));
          event.currentTarget.value = "";
        }
        return;
      }
      setSelectedFiles(files);
    }} disabled={busy} aria-describedby="catalyst-file-help" />
    <p id="catalyst-file-help" className="catalyst-watch-help">Exactly two files are required. Each record contains family, softwareVersion, observedAt, and sourceScope and is limited to {CATALYST_RECORD_MAX_BYTES / 1024} KiB. Unknown or repeated JSON fields are rejected before import.</p>
    <div className="catalyst-watch-actions">
      <button className="wb-button secondary" type="button" onClick={() => void importSelectedPair()} disabled={busy || !confirmedSynthetic || selectedFiles.length !== 2}>{busy ? "Importing and comparing…" : "Import selected pair"}</button>
      <button className="wb-button secondary" type="button" onClick={() => void importTexts(SYNTHETIC_CATALYST_INVENTORY_RECORD_TEXTS)} disabled={busy || !confirmedSynthetic}>Import original synthetic pair</button>
      <button className="wb-button text-button" type="button" disabled={(!pair && !panel.lastGoodLive) || busy} onClick={() => simulateFailure("denied")}>Simulate a denied read</button>
      <button className="wb-button text-button" type="button" disabled={(!pair && !panel.lastGoodLive) || busy} onClick={() => simulateFailure("disconnected")}>Simulate a disconnect</button>
    </div>
    <fieldset className="catalyst-watch-live-read">
      <legend>One read-only Cisco sandbox request</legend>
      <label>Sandbox username<input ref={usernameInput} type="text" autoComplete="off" spellCheck={false} disabled={busy} /></label>
      <label>Sandbox password<input ref={passwordInput} type="password" autoComplete="new-password" disabled={busy} /></label>
      <label className="catalyst-watch-live-confirm"><input type="checkbox" checked={confirmedLive} onChange={(event) => setConfirmedLive(event.target.checked)} disabled={busy} /> I authorize one BHG inventory GET to the fixed Cisco Always On sandbox. BHG requests at most one record, keeps only family and softwareVersion, and does not retry.</label>
      <button className="wb-button secondary" type="button" onClick={() => void readLiveInventory()} disabled={busy || !confirmedLive}>{busy ? "Reading through BHG…" : "Read once through BHG"}</button>
      <p className="catalyst-watch-help">The credentials are cleared from these fields after the attempt. The response is projected in the BHG execution plane; device IDs, hostnames, addresses, serials, credentials, tokens, and raw response text are discarded.</p>
    </fieldset>
    {comparison && pair && <section className="catalyst-watch-comparison" aria-label="Catalyst inventory source comparison">
      <div className="catalyst-watch-comparison-title">
        <strong>Synthetic timepoint A → B · {comparison.contentStatus} · BHG source compare confirmed</strong>
        <span>These two synthetic timepoints do not establish a real device update or compare two live devices.</span>
      </div>
      <dl>
        {(["family", "softwareVersion", "observedAt", "sourceScope"] as const).map((field) => {
          const before = pair[0][field];
          const after = pair[1][field];
          const changed = before !== after;
          return <div key={field}>
            <dt>{fieldLabel(field)} · {changed ? "changed" : "unchanged"}</dt>
            <dd>{changed ? `${before} → ${after}` : before}</dd>
            <dd><a href="#catalyst-source-a">Open A source</a> · <a href="#catalyst-source-b">Open B source</a></dd>
            <dd className="catalyst-watch-exact-fields"><blockquote>{fieldLine(pair[0], field)}</blockquote><blockquote>{fieldLine(pair[1], field)}</blockquote></dd>
          </div>;
        })}
      </dl>
    </section>}
    {pair && <section className="catalyst-watch-observations" aria-label="Last good Catalyst inventory pair">
      <ObservationCard observation={pair[0]} retainedAfterFailure={failedRead} />
      <ObservationCard observation={pair[1]} retainedAfterFailure={failedRead} />
    </section>}
    {panel.lastGoodLive?.observation && <section className="catalyst-watch-observations" aria-label="Last good direct Cisco observation">
      <ObservationCard observation={panel.lastGoodLive.observation} retainedAfterFailure={failedRead || panel.latestLiveRead?.observation === null} liveReceipt={panel.lastGoodLive.receipt} />
    </section>}
    {panel.latestLiveRead?.observation === null && <section className="catalyst-watch-observations" aria-label="Empty direct Cisco inventory read receipt">
      <article className="catalyst-watch-observation">
        <div className="catalyst-watch-last-good-heading"><strong>Latest BHG read · zero inventory records</strong><span>one read-only inventory GET</span></div>
        <p className="catalyst-watch-help">Cisco returned an empty inventory list. BHG imported no source and retains any prior last-good observation separately.</p>
        <dl>
          <div><dt>Observed at · UTC</dt><dd>{panel.latestLiveRead.receipt.observed_at}</dd></div>
          <div><dt>Documented API contract</dt><dd>{panel.latestLiveRead.receipt.documented_api_version}</dd></div>
          <div><dt>Provider response version field</dt><dd>{panel.latestLiveRead.receipt.provider_response_version || "Not reported"}</dd></div>
          <div><dt>Projected observations</dt><dd>{panel.latestLiveRead.receipt.projected_observations}</dd></div>
          <div><dt>Redacted receipt · SHA-256</dt><dd><code>{panel.latestLiveRead.receipt.result_sha256}</code></dd></div>
        </dl>
      </article>
    </section>}
    <p className="catalyst-watch-boundary">Storage scope: normalized sources are held by the normal BHG session evidence store. This panel keeps the last good synthetic pair and direct observation in page memory and does not persist either in browser storage. A denied or disconnected attempt leaves the last good result visible and sends no automatic retry. Synthetic origin is owner-declared rather than verified; direct Cisco origin appears only after the BHG execution-plane read and exact source readback succeed.</p>
  </section>;
}
