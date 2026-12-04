import { useCallback, useEffect, useState, type FormEvent } from "react";
import "./watch-session-registry-panel.css";

export type WatchImportedSource = {
  id: string;
  filename: string;
  byte_length: number;
  sha256: string;
  created_at: string;
};

type WatchSourceVersion = {
  number: number;
  source_id: string;
  sha256: string;
  filename: string;
  byte_length: number;
  imported_at: string;
  recorded_at: string;
};

export type WatchState = "active" | "paused" | "revoked";

type SessionWatch = {
  id: string;
  label: string;
  state: WatchState;
  revision: number;
  current_version: number;
  last_classification: "baseline" | "changed" | "unchanged";
  versions: WatchSourceVersion[];
  created_at: string;
  updated_at: string;
  retention: "process_session_only";
  wake_status: string;
  queued_wake_count: number;
};

type RegistryReply = {
  retention: "process_session_only";
  watches?: SessionWatch[];
  watch?: SessionWatch;
  created?: boolean;
  version_added?: boolean;
};

type Props = {
  sources: WatchImportedSource[];
  onReviewVersions: (baselineSourceID: string, comparisonSourceID: string) => void;
};

async function requestRegistry<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    credentials: "same-origin",
    cache: "no-store",
    ...init,
    headers: { "Content-Type": "application/json", ...init?.headers },
  });
  const payload = await response.json() as T & { error?: string };
  if (!response.ok) throw new Error(payload.error || `Watch registry request failed (${response.status}).`);
  return payload;
}

export function watchClassificationLabel(classification: SessionWatch["last_classification"]): string {
  switch (classification) {
    case "changed": return "Digest changed";
    case "unchanged": return "Digest unchanged";
    default: return "Baseline registered";
  }
}

export function watchCanRecordVersion(state: WatchState): boolean {
  return state === "active";
}

export function watchIntakeStatusText(state: WatchState): string {
  if (state === "paused") return "Paused. No imported source is read until this Watch entry is resumed.";
  if (state === "revoked") return "Revoked. Future source reads are permanently blocked for this Watch entry.";
  return "Active. New snapshots are read only after you select and record a version.";
}

export function watchWakeStatusText(status: string, queuedWakeCount: number): string {
  if (status === "queued") return `${queuedWakeCount} exact-change wake request${queuedWakeCount === 1 ? "" : "s"} queued. This does not start an agent.`;
  if (status === "pending_retry") return "The exact digest change is recorded and ready to queue after a profile opts in.";
  if (status === "no_subscribers") return "No profile is opted into watch.source.changed. Enable this trigger in Events & Agents; no wake was created.";
  if (status === "unavailable") return "The wake coordinator is unavailable. The exact digest change remains recorded.";
  if (status === "cancelled") return "The queued change wake was cancelled. Replaying this version will not create another.";
  if (status === "paused") return "Paused. No further source read or change wake is allowed.";
  if (status === "revoked") return "Revoked. No further source read or change wake is allowed.";
  if (status === "paused_wake_pending_cancellation" || status === "revoked_wake_pending_cancellation") {
    return `${queuedWakeCount} wake request${queuedWakeCount === 1 ? " is" : "s are"} still queued for cancellation; inspect Events & Agents.`;
  }
  return "No changed-digest wake applies to the current version.";
}

export function WatchWakeQueueStatus({ status, queuedWakeCount }: { status: string; queuedWakeCount: number }) {
  return <p className={`wsrc-wake-status wsrc-wake-${status}`} role="status" aria-live="polite">
    {watchWakeStatusText(status, queuedWakeCount)}
  </p>;
}

export function WatchIntakeStatus({ state }: { state: WatchState }) {
  if (state === "active") return null;
  return <p className="wsrc-intake-status" role="status">{watchIntakeStatusText(state)}</p>;
}

export function WatchSessionRegistryPanel({ sources, onReviewVersions }: Props) {
  const [watches, setWatches] = useState<SessionWatch[]>([]);
  const [label, setLabel] = useState("");
  const [baselineSourceID, setBaselineSourceID] = useState("");
  const [nextSourceByWatch, setNextSourceByWatch] = useState<Record<string, string>>({});
  const [confirmRevokeID, setConfirmRevokeID] = useState("");
  const [loading, setLoading] = useState(true);
  const [busyID, setBusyID] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const refresh = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const reply = await requestRegistry<RegistryReply>("/api/v1/watch/session-sources");
      if (reply.retention !== "process_session_only" || !Array.isArray(reply.watches)) {
        throw new Error("BHG returned an invalid session Watch registry.");
      }
      setWatches(reply.watches);
    } catch (cause) {
      setWatches([]);
      setError(cause instanceof Error ? cause.message : "Could not load the Watch session registry.");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void refresh(); }, [refresh]);
  useEffect(() => {
    if (!sources.some((source) => source.id === baselineSourceID)) setBaselineSourceID(sources[0]?.id ?? "");
  }, [baselineSourceID, sources]);

  async function registerWatch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const source = sources.find((item) => item.id === baselineSourceID);
    if (!source || busyID) return;
    setBusyID("new");
    setError("");
    setNotice("");
    try {
      const reply = await requestRegistry<RegistryReply>("/api/v1/watch/session-sources", {
        method: "POST",
        body: JSON.stringify({ label, source_id: source.id, expected_sha256: source.sha256 }),
      });
      if (!reply.watch || reply.retention !== "process_session_only") throw new Error("BHG did not return the registered source record.");
      setLabel("");
      setNotice(`Registered ${source.filename} as a session-only baseline. No source text was copied into Watch.`);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not register this imported snapshot.");
    } finally {
      setBusyID("");
    }
  }

  async function addVersion(watch: SessionWatch) {
    const source = sources.find((item) => item.id === nextSourceByWatch[watch.id]);
    if (!source || watch.state !== "active" || busyID) return;
    setBusyID(watch.id);
    setError("");
    setNotice("");
    try {
      const reply = await requestRegistry<RegistryReply>(`/api/v1/watch/session-sources/${encodeURIComponent(watch.id)}/versions`, {
        method: "POST",
        body: JSON.stringify({ expected_revision: watch.revision, source_id: source.id, expected_sha256: source.sha256 }),
      });
      if (!reply.watch || reply.retention !== "process_session_only") throw new Error("BHG did not return the updated Watch version.");
      setNotice(`${source.filename} was compared by exact digest and recorded as ${watchClassificationLabel(reply.watch.last_classification).toLowerCase()}. This is not a semantic review.`);
      await refresh();
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Could not add this imported snapshot.";
      await refresh();
      setError(message);
    } finally {
      setBusyID("");
    }
  }

  async function queueWake(watch: SessionWatch) {
    if (busyID || watch.state !== "active") return;
    setBusyID(watch.id);
    setError("");
    setNotice("");
    try {
      const reply = await requestRegistry<RegistryReply>(`/api/v1/watch/session-sources/${encodeURIComponent(watch.id)}/wake`, { method: "POST" });
      if (!reply.watch || reply.retention !== "process_session_only") throw new Error("BHG did not return the Watch queue status.");
      setNotice(watchWakeStatusText(reply.watch.wake_status, reply.watch.queued_wake_count));
      await refresh();
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Could not queue the Watch change notification.";
      await refresh();
      setError(message);
    } finally {
      setBusyID("");
    }
  }

  async function setWatchState(watch: SessionWatch, state: SessionWatch["state"]) {
    if (busyID) return;
    setBusyID(watch.id);
    setError("");
    setNotice("");
    try {
      const reply = await requestRegistry<RegistryReply>(`/api/v1/watch/session-sources/${encodeURIComponent(watch.id)}/state`, {
        method: "POST",
        body: JSON.stringify({ expected_revision: watch.revision, state }),
      });
      if (!reply.watch || reply.retention !== "process_session_only") throw new Error("BHG did not return the updated Watch state.");
      setConfirmRevokeID("");
      setNotice(state === "revoked" ? "Watch intake was revoked. Imported evidence remains unchanged." : `This Watch entry is ${state}.`);
      await refresh();
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Could not update this Watch entry.";
      await refresh();
      setError(message);
    } finally {
      setBusyID("");
    }
  }

  return <section className="wsrc-panel" aria-labelledby="wsrc-title">
    <header className="wsrc-heading">
      <div><span className="wb-overline">F19 · MANUAL SNAPSHOT REGISTRY</span><h3 id="wsrc-title">Track imported versions</h3></div>
      <span className="wsrc-retention">Session only</span>
    </header>
    <p className="wsrc-boundary">Watch indexes only snapshots already imported into this BHG session. It does not fetch a URL, run on a schedule, or inspect document meaning. A restart clears this session registry; source retention is governed by the Evidence shelf.</p>
    <form className="wsrc-register" onSubmit={(event) => void registerWatch(event)}>
      <label className="wb-field"><span>Watch label</span><input value={label} maxLength={120} onChange={(event) => setLabel(event.target.value)} placeholder="For example, vendor agreement" required /></label>
      <label className="wb-field"><span>Imported baseline</span><select value={baselineSourceID} onChange={(event) => setBaselineSourceID(event.target.value)} disabled={sources.length === 0 || loading} required>
        <option value="">Choose an imported snapshot</option>
        {sources.map((source) => <option key={source.id} value={source.id}>{source.filename} · {source.sha256.slice(0, 12)}</option>)}
      </select></label>
      <button className="wb-button secondary" type="submit" disabled={!label.trim() || !baselineSourceID || Boolean(busyID) || loading}>{busyID === "new" ? "Registering…" : "Register imported snapshot"}</button>
    </form>
    {error && <p className="wb-alert error" role="alert">{error}</p>}
    {notice && <p className="wb-alert" role="status" aria-live="polite">{notice}</p>}
    {loading && <p className="wsrc-empty" role="status">Loading this session’s Watch entries…</p>}
    {!loading && watches.length === 0 && <p className="wsrc-empty">No Watch entries in this session yet. Register an imported snapshot to set a baseline.</p>}
    {!loading && watches.length > 0 && <div className="wsrc-list" aria-label="Session Watch entries">
      {watches.map((watch) => {
        const availableSources = sources.filter((source) => !watch.versions.some((version) => version.source_id === source.id));
        const nextSourceID = nextSourceByWatch[watch.id] ?? "";
        return <article className="wsrc-entry" key={watch.id}>
          <div className="wsrc-entry-heading"><div><strong>{watch.label}</strong><span>{watch.state} · revision {watch.revision} · {watch.versions.length} source version{watch.versions.length === 1 ? "" : "s"}</span></div><span className={`wsrc-state wsrc-state-${watch.state}`}>{watch.state}</span></div>
          <WatchIntakeStatus state={watch.state} />
          <p className="wsrc-classification" role="status">{watchClassificationLabel(watch.last_classification)} · current v{watch.current_version}</p>
          <WatchWakeQueueStatus status={watch.wake_status} queuedWakeCount={watch.queued_wake_count} />
          <ol className="wsrc-versions">{watch.versions.map((version) => <li key={`${version.number}:${version.source_id}`}>
            <span><strong>v{version.number} · {version.filename}</strong><small>{version.byte_length} bytes · SHA-256 {version.sha256.slice(0, 16)}…</small></span>
          </li>)}</ol>
          {watch.state === "active" && (watch.wake_status === "pending_retry" || watch.wake_status === "unavailable") && <button className="wb-button secondary" type="button" disabled={Boolean(busyID)} onClick={() => void queueWake(watch)}>{busyID === watch.id ? "Queueing..." : "Retry change wake"}</button>}
          {watchCanRecordVersion(watch.state) && <div className="wsrc-add-version">
            <label className="wb-field"><span>Add an imported version</span><select value={nextSourceID} onChange={(event) => setNextSourceByWatch((current) => ({ ...current, [watch.id]: event.target.value }))} disabled={availableSources.length === 0 || Boolean(busyID)}>
              <option value="">Choose a new imported snapshot</option>
              {availableSources.map((source) => <option key={source.id} value={source.id}>{source.filename} · {source.sha256.slice(0, 12)}</option>)}
            </select></label>
            <button className="wb-button secondary" type="button" disabled={!nextSourceID || Boolean(busyID)} onClick={() => void addVersion(watch)}>{busyID === watch.id ? "Comparing digests…" : "Record version"}</button>
          </div>}
          {watch.versions.length >= 2 && <button className="wb-button text-button" type="button" onClick={() => onReviewVersions(watch.versions[0].source_id, watch.versions[watch.versions.length - 1].source_id)}>Load first and latest in snapshot comparison</button>}
          <div className="wsrc-state-actions">
            {watch.state !== "revoked" && <button className="wb-button text-button" type="button" disabled={Boolean(busyID) || watch.state === "active"} onClick={() => void setWatchState(watch, "active")}>Resume</button>}
            {watch.state === "active" && <button className="wb-button text-button" type="button" disabled={Boolean(busyID)} onClick={() => void setWatchState(watch, "paused")}>Pause intake</button>}
            {watch.state !== "revoked" && <button className="wb-button text-button" type="button" disabled={Boolean(busyID)} onClick={() => setConfirmRevokeID(watch.id)}>Revoke</button>}
          </div>
          {confirmRevokeID === watch.id && <div className="wsrc-revoke" role="group" aria-label={`Revoke ${watch.label} watch intake`}>
            <p>Revoke future snapshot intake for this Watch entry? Its session history stays visible, and imported evidence is untouched.</p>
            <button className="wb-button secondary" type="button" disabled={Boolean(busyID)} onClick={() => setConfirmRevokeID("")}>Keep active</button>
            <button className="wb-button danger" type="button" disabled={Boolean(busyID)} onClick={() => void setWatchState(watch, "revoked")}>Confirm revocation</button>
          </div>}
        </article>;
      })}
    </div>}
  </section>;
}

export default WatchSessionRegistryPanel;
