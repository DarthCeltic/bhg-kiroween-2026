import { useEffect, useMemo, useState } from "react";
import ProtectorTwinPersistedHistoryPanel, {
  type ProtectorTwinPersistedStoreContext,
} from "./ProtectorTwinPersistedHistoryPanel";

export type ProtectorTwinAcceptedAssertion = { id: string; version: number; predicate: string };

type StoreContextResponse = {
  schema_version: "bhg.protector-twin-history-store.v1";
  store_id: string;
  revision: number;
  data_boundary: "synthetic_privatepersonal_candidate";
  retention: "privatepersonal_candidate_unqualified";
  recovery: "candidate_only_restart_recovery_unqualified";
  vault_qualification: "not_qualified";
  erasure_guarantee: "not_securely_erased";
  real_data_import_allowed: false;
  provider_writes_enabled: false;
};

function exactKeys(value: Record<string, unknown>, expected: string[]): boolean {
  const keys = Object.keys(value);
  return keys.length === expected.length && expected.every((key) => Object.hasOwn(value, key));
}

export function parseProtectorTwinStoreContext(value: unknown): ProtectorTwinPersistedStoreContext {
  if (!value || typeof value !== "object" || Array.isArray(value)) return { status: "unavailable" };
  const response = value as Record<string, unknown>;
  if (!exactKeys(response, [
    "schema_version", "store_id", "revision", "data_boundary", "retention", "recovery", "vault_qualification",
    "erasure_guarantee", "real_data_import_allowed", "provider_writes_enabled",
  ]) || response.schema_version !== "bhg.protector-twin-history-store.v1" ||
      typeof response.store_id !== "string" || !/^pp-[a-f0-9]{32}$/.test(response.store_id) ||
      !Number.isSafeInteger(response.revision) || Number(response.revision) < 0 ||
      response.data_boundary !== "synthetic_privatepersonal_candidate" ||
      response.retention !== "privatepersonal_candidate_unqualified" ||
      response.recovery !== "candidate_only_restart_recovery_unqualified" ||
      response.vault_qualification !== "not_qualified" || response.erasure_guarantee !== "not_securely_erased" ||
      response.real_data_import_allowed !== false || response.provider_writes_enabled !== false) {
    return { status: "unqualified" };
  }
  const exact = response as StoreContextResponse;
  return { status: "ready", storeID: exact.store_id, revision: exact.revision };
}

export async function loadProtectorTwinStoreContext(fetcher: typeof fetch = fetch): Promise<ProtectorTwinPersistedStoreContext> {
  try {
    const response = await fetcher("/api/v1/twin/persisted-history/store", {
      method: "GET", credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" },
    });
    if (!response.ok) return { status: response.status === 503 ? "unavailable" : "unqualified" };
    return parseProtectorTwinStoreContext(await response.json());
  } catch {
    return { status: "unavailable" };
  }
}

function validAssertions(assertions: ProtectorTwinAcceptedAssertion[]): ProtectorTwinAcceptedAssertion[] {
  const seen = new Set<string>();
  return assertions.filter((assertion) => {
    if (!assertion || typeof assertion.id !== "string" || assertion.id.length < 1 || assertion.id.length > 128 ||
        !Number.isSafeInteger(assertion.version) || assertion.version < 1 || typeof assertion.predicate !== "string" ||
        assertion.predicate.length > 256) return false;
    const key = `${assertion.id}:${assertion.version}`;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

export function parseProtectorTwinExactSelection(assertionID: string, versionText: string): { id: string; version: number } | null {
  if (typeof assertionID !== "string" || assertionID.length < 1 || assertionID.length > 128 ||
      assertionID.trim() !== assertionID || [...assertionID].some((character) => character <= " " || character.charCodeAt(0) === 127) ||
      typeof versionText !== "string" || !/^[1-9][0-9]*$/.test(versionText)) return null;
  const version = Number(versionText);
  return Number.isSafeInteger(version) ? { id: assertionID, version } : null;
}

export function ProtectorTwinPersistedHistoryWorkspace({ assertions }: { assertions: ProtectorTwinAcceptedAssertion[] }) {
  const choices = useMemo(() => validAssertions(assertions), [assertions]);
  const [selectedKey, setSelectedKey] = useState("");
  const [manualID, setManualID] = useState("");
  const [manualVersion, setManualVersion] = useState("");
  const [manualSelection, setManualSelection] = useState<{ id: string; version: number } | null>(null);
  const [manualError, setManualError] = useState("");
  const [storeContext, setStoreContext] = useState<ProtectorTwinPersistedStoreContext | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const manualDraft = manualID !== "" || manualVersion !== "";
  const selected = manualSelection ?? (manualDraft ? null : choices.find((assertion) => `${assertion.id}:${assertion.version}` === selectedKey) ?? choices[0] ?? null);

  useEffect(() => {
    if (choices.length === 0) {
      setSelectedKey("");
      return;
    }
    if (!choices.some((assertion) => `${assertion.id}:${assertion.version}` === selectedKey)) {
      setSelectedKey(`${choices[0].id}:${choices[0].version}`);
    }
  }, [choices, selectedKey]);

  useEffect(() => {
    let current = true;
    setStoreContext(null);
    void loadProtectorTwinStoreContext().then((context) => {
      if (current) setStoreContext(context);
    });
    return () => { current = false; };
  }, [reloadKey]);

  return (
    <section className="wb-card" aria-labelledby="protector-twin-persisted-workspace-title">
      <header className="wb-card-heading">
        <div><span className="wb-overline">F12 · SYNTHETIC PERSISTED CANDIDATE</span><h3 id="protector-twin-persisted-workspace-title">Recover exact Twin history</h3></div>
        <button className="wb-button secondary" type="button" onClick={() => setReloadKey((key) => key + 1)}>Refresh store status</button>
      </header>
      <p>Choose an exact assertion version from this session or enter its ID and version from a prior review receipt after reopening. Switching exact versions refreshes the store identity and revision before another read, including after a forget. BHG reads only redacted persisted event metadata. This privatepersonal store is unqualified; it does not establish current source authority, a recovered product vault, or secure erasure.</p>
      {choices.length === 0 ? <p role="status">No assertion versions are available in this session. Enter the exact ID and version from a prior synthetic review receipt to inspect the active candidate; there is no persisted search index.</p> : <>
        <label htmlFor="protector-twin-persisted-assertion">Exact assertion version</label>
        <select id="protector-twin-persisted-assertion" value={selectedKey || `${choices[0].id}:${choices[0].version}`} onChange={(event) => { setSelectedKey(event.currentTarget.value); setManualID(""); setManualVersion(""); setManualSelection(null); setManualError(""); setStoreContext(null); setReloadKey((key) => key + 1); }}>
          {choices.map((assertion) => <option key={`${assertion.id}:${assertion.version}`} value={`${assertion.id}:${assertion.version}`}>{assertion.predicate} · {assertion.id} / v{assertion.version}</option>)}
        </select>
      </>}
      <form onSubmit={(event) => {
        event.preventDefault();
        const exact = parseProtectorTwinExactSelection(manualID, manualVersion);
        setManualSelection(exact);
        setManualError(exact ? "" : "Enter the exact assertion ID and a positive whole-number version from a prior synthetic review receipt.");
        if (exact) { setStoreContext(null); setReloadKey((key) => key + 1); }
      }}>
        <label htmlFor="protector-twin-reopen-assertion-id">Prior exact assertion ID</label>
        <input id="protector-twin-reopen-assertion-id" type="text" maxLength={128} autoComplete="off" value={manualID} onChange={(event) => { setManualID(event.currentTarget.value); setManualSelection(null); setManualError(""); }} />
        <label htmlFor="protector-twin-reopen-assertion-version">Prior exact version</label>
        <input id="protector-twin-reopen-assertion-version" type="text" inputMode="numeric" maxLength={16} autoComplete="off" value={manualVersion} onChange={(event) => { setManualVersion(event.currentTarget.value); setManualSelection(null); setManualError(""); }} />
        <button className="wb-button secondary" type="submit">Review prior exact version</button>
      </form>
      {manualError && <p className="wb-alert error" role="alert">{manualError}</p>}
      {manualSelection && <p role="status">Exact prior selection: <code>{manualSelection.id}</code> / version {manualSelection.version}. Read persisted history to verify its current active-candidate state; no source or session authority is inferred.</p>}
      {selected && <ProtectorTwinPersistedHistoryPanel
        key={`${selected.id}:${selected.version}:${storeContext?.status ?? "loading"}:${storeContext?.status === "ready" ? `${storeContext.storeID}:${storeContext.revision}` : ""}`}
        assertionID={selected.id}
        assertionVersion={selected.version}
        storeContext={storeContext}
      />}
      {storeContext?.status === "unqualified" && <p className="wb-alert error" role="status">The service response did not match the exact synthetic-only store contract; the persisted-history controls remain unavailable.</p>}
    </section>
  );
}
