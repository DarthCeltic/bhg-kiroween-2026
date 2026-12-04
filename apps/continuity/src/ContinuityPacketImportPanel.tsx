import { useEffect, useReducer, useRef } from "react";
import type { ChangeEvent } from "react";
import type { ContinuityPreviewPacket } from "./continuity-packet";
import { readContinuityPreviewPacketFile } from "./continuity-packet-import";
import { ContinuityProvenanceReference } from "./ContinuityProvenanceReference";
import "./continuity-workbench.css";

type ReviewProps = {
  packet: ContinuityPreviewPacket | null;
  error: string;
  loading: boolean;
  onFileChange: (event: ChangeEvent<HTMLInputElement>) => void;
  onClear: () => void;
  onClose: () => void;
};

type ImportState = { packet: ContinuityPreviewPacket | null; error: string; loading: boolean };
type ImportAction =
  | { type: "reading" }
  | { type: "loaded"; packet: ContinuityPreviewPacket }
  | { type: "failed"; error: string }
  | { type: "clear" };

export const emptyContinuityImportState: ImportState = { packet: null, error: "", loading: false };

export function continuityPacketImportReducer(_state: ImportState, action: ImportAction): ImportState {
  switch (action.type) {
    case "reading": return { packet: null, error: "", loading: true };
    case "loaded": return { packet: action.packet, error: "", loading: false };
    case "failed": return { packet: null, error: action.error, loading: false };
    case "clear": return emptyContinuityImportState;
  }
}

export function ContinuityPacketImportReview({ packet, error, loading, onFileChange, onClear, onClose }: ReviewProps) {
  return <section className="cw-import" aria-label="Local Continuity packet inspector">
    <header className="cw-import-header">
      <div><p className="cw-eyebrow">LOCAL FILE INSPECTION</p><h3>Inspect a Continuity preview</h3></div>
      <button type="button" className="cw-close" onClick={onClose} aria-label="Close packet inspection">×</button>
    </header>
    <p className="cw-import-boundary">Choose a JSON preview file to inspect it in this tab. The file is not sent to BHG or another service and is not saved. Closing this inspector clears the preview.</p>
    <label className="cw-import-file"><span>Choose a preview packet</span><input type="file" accept=".json,application/json" onChange={onFileChange} aria-label="Choose a Continuity preview JSON file" /></label>
    {loading && <p className="cw-import-status" role="status">Reading the selected file locally…</p>}
    {error && <div className="cw-import-error" role="alert"><strong>Packet not opened</strong><p>{error}</p><p>Choose another file or close this inspector. Existing Continuity data was not changed.</p></div>}
    {packet && <div className="cw-import-result">
      <div className="cw-import-untrusted"><strong>UNTRUSTED IMPORT · INSPECTION ONLY</strong><p>Every displayed value below came from the selected file and is untrusted, including wording, dates, IDs, digests, model labels, and review labels. This preview does not merge or adopt anything.</p></div>
      <dl className="cw-import-packet-meta">
        <div><dt>Untrusted format</dt><dd>{packet.format}</dd></div>
        <div><dt>Untrusted generated time</dt><dd>{packet.generated_at}</dd></div>
        <div><dt>Untrusted packet scope</dt><dd>{packet.scope}</dd></div>
        <div><dt>Untrusted packet origin</dt><dd>{packet.origin}</dd></div>
        <div><dt>Untrusted declared redaction</dt><dd>{packet.redaction.enabled ? "Enabled" : "Disabled"} · {packet.redaction.method}</dd></div>
        <div><dt>Untrusted redaction note</dt><dd>{packet.redaction.limitation}</dd></div>
        <div><dt>Untrusted reference redaction</dt><dd>{packet.redaction.reference_metadata}</dd></div>
        <div><dt>Untrusted item count</dt><dd>{packet.items.length}</dd></div>
      </dl>
      <p className="cw-import-exclusions">This preview contains only the packet's selected current wording and reference metadata. Source and message bodies, raw source bytes, credentials, grants, identity, connector permissions, and provider authority are excluded from this format.</p>
      <div className="cw-import-items" aria-label="Untrusted imported wording and references">
        {packet.items.map((item) => <article className="cw-import-item" key={item.id}>
          <div className="cw-import-item-heading"><span>UNTRUSTED {item.kind.toUpperCase()} · VERSION {item.version}</span></div>
          <dl className="cw-import-item-meta">
            <div><dt>Untrusted saved at</dt><dd>{item.saved_at}</dd></div>
            <div><dt>Untrusted item ID</dt><dd>{item.id}</dd></div>
            <div><dt>Untrusted title</dt><dd>{item.title}</dd></div>
            <div><dt>Untrusted topic</dt><dd>{item.topic || "None"}</dd></div>
            <div><dt>Untrusted valid dates</dt><dd>{item.valid_from || "No start"} to {item.valid_until || "No end"}</dd></div>
          </dl>
          <section className="cw-import-wording" aria-label="Untrusted current wording"><strong>UNTRUSTED CURRENT WORDING</strong><p>{item.body}</p></section>
          <section className="cw-import-provenance" aria-label="Untrusted provenance references"><strong>UNTRUSTED REFERENCE METADATA</strong><ContinuityProvenanceReference provenance={item.provenance ?? undefined} expanded /></section>
        </article>)}
      </div>
    </div>}
    {(packet || error) && <button type="button" className="cw-button quiet cw-import-clear" onClick={onClear}>Clear preview</button>}
    <div className="cw-dialog-actions"><button type="button" className="cw-button quiet" onClick={onClose}>Close inspection</button></div>
  </section>;
}

export function ContinuityPacketImportPanel({ onClose }: { onClose: () => void }) {
  const [state, dispatch] = useReducer(continuityPacketImportReducer, emptyContinuityImportState);
  const requestSequence = useRef(0);

  useEffect(() => () => { requestSequence.current += 1; }, []);

  async function handleFileChange(event: ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = "";
    if (!file) return;
    const sequence = ++requestSequence.current;
    dispatch({ type: "reading" });
    try {
      const nextPacket = await readContinuityPreviewPacketFile(file);
      if (sequence !== requestSequence.current) return;
      dispatch({ type: "loaded", packet: nextPacket });
    } catch (cause) {
      if (sequence !== requestSequence.current) return;
      dispatch({ type: "failed", error: cause instanceof Error ? cause.message : "File could not be opened. Choose another packet." });
    }
  }

  function clearPreview() {
    requestSequence.current += 1;
    dispatch({ type: "clear" });
  }

  function closePreview() {
    clearPreview();
    onClose();
  }

  return <ContinuityPacketImportReview packet={state.packet} error={state.error} loading={state.loading} onFileChange={(event) => void handleFileChange(event)} onClear={clearPreview} onClose={closePreview} />;
}
