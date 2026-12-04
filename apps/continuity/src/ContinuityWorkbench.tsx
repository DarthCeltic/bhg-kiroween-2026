import { useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent } from "react";
import { BHGActionIcon, BrandIdentity, getBHGWorkbenchHref } from "../../shared/BrandIdentity";
import { getEditionForDate } from "../../shared/SeasonalExperience";
import { buildContinuityPreviewPacket, redactCommonContact } from "./continuity-packet";
import type { ContinuityProvenance } from "./continuity-packet";
import { buildSyntheticContinuityProvenance, CONTINUITY_SYNTHETIC_NOTE_BODY_V1, CONTINUITY_SYNTHETIC_NOTE_BODY_V2, CONTINUITY_SYNTHETIC_NOTE_TITLE, CONTINUITY_SYNTHETIC_SOURCE } from "./continuity-synthetic-source";
import { ContinuityPacketImportPanel } from "./ContinuityPacketImportPanel";
import { ContinuityProvenanceReference } from "./ContinuityProvenanceReference";
import { findContinuityTemporalReviews } from "./continuity-temporal";
import { ConnectionsWorkspace } from "../../shared/ConnectionsWorkspace";
import { connectionsPanelRequested, workbenchPanelHref } from "../../shared/connection-navigation";
import { TodayPlanningPartnerPanel } from "../../shared/TodayPlanningPartnerPanel";
import { LifePulsePanel } from "../../shared/LifePulsePanel";
import type { LifePulseCalendarEvent } from "../../shared/life-pulse-calendar";
import { StorageWorkspacePanel } from "../../shared/StorageWorkspacePanel";
import { PortableRecoveryPanel } from "../../shared/PortableRecoveryPanel";
import { ContinuitySessionPlanning } from "./ContinuitySessionPlanning";
import "./continuity-workbench.css";

type ItemKind = "note" | "plan";
type Version = { number: number; title: string; body: string; topic: string; validFrom: string; validUntil: string; savedAt: number; provenance?: ContinuityProvenance };
type ContinuityItem = { id: string; kind: ItemKind; versions: Version[] };
type APIContinuityVersion = { number: number; title: string; body: string; topic?: string; valid_from?: string; valid_until?: string; saved_at: string; provenance?: ContinuityProvenance };
type APIContinuityItem = { id: string; kind: ItemKind; versions: APIContinuityVersion[] };
type APIContinuityList = { items: APIContinuityItem[]; retention: string; recovery: string; vault_qualification: string };
type APIContinuityListResult = { notModified: true; etag: string } | { notModified: false; items: APIContinuityItem[]; etag: string; retention: string; recovery: string; vault: string };
type APIContinuityClear = { removed: number };
type APIContinuityCorrection = { item_id: string; kind: ItemKind; current_version: APIContinuityVersion };
type APIContinuityForget = { item_id: string; absent_from_current_session: boolean; retention: string; recovery: string; vault_qualification: string };
type APIOwnerVerificationStatus = { service_started_at?: string };
type APIHostCapabilities = {
  host_os: string;
  host_architecture: string;
  execution_location: string;
  core_scope: string;
  same_user_process_isolation: string;
  owner_verification: string;
  protected_storage: string;
  background_execution: string;
  paired_device_approval: string;
  remote_execution: string;
};
type APISecurityBoundary = { host_capabilities?: APIHostCapabilities };
type Dialog = "note" | "plan" | "share" | "detail" | "forget" | "clear" | null;

class ContinuityAPIError extends Error {
  constructor(readonly status: number, message: string) {
    super(message);
    this.name = "ContinuityAPIError";
  }
}

function describeHostCapability(value?: string) {
  return value ? value.replaceAll(/[-_]/g, " ") : "unknown";
}

async function continuityRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (init?.body) headers.set("Content-Type", "application/json");
  const response = await fetch(path, { ...init, headers, cache: "no-store" });
  if (!response.ok) {
    let message = `Continuity core returned ${response.status}.`;
    try {
      const body = await response.json() as { error?: string };
      if (body.error) message = body.error;
    } catch {
      // Keep the status-based message when the core response is not JSON.
    }
    throw new ContinuityAPIError(response.status, message);
  }
  if (response.status === 204) return undefined as T;
  return await response.json() as T;
}

async function listContinuityItems(etag: string): Promise<APIContinuityListResult> {
  const headers = new Headers();
  if (etag) headers.set("If-None-Match", etag);
  const response = await fetch("/api/v1/continuity/items", { headers, cache: "no-store" });
  if (response.status === 304) {
    return { notModified: true, etag: response.headers.get("ETag") ?? etag };
  }
  if (!response.ok) {
    let message = `Continuity core returned ${response.status}.`;
    try {
      const body = await response.json() as { error?: string };
      if (body.error) message = body.error;
    } catch {
      // Keep the status-based message when the core response is not JSON.
    }
    throw new ContinuityAPIError(response.status, message);
  }
  const result = await response.json() as APIContinuityList;
  return {
    notModified: false,
    items: result.items,
    etag: response.headers.get("ETag") ?? "",
    retention: result.retention,
    recovery: result.recovery,
    vault: result.vault_qualification,
  };
}

function fromAPIVersion(version: APIContinuityVersion): Version {
  return {
    number: version.number,
    title: version.title,
    body: version.body,
    topic: version.topic ?? "",
    validFrom: version.valid_from ?? "",
    validUntil: version.valid_until ?? "",
    savedAt: Date.parse(version.saved_at),
    provenance: version.provenance,
  };
}

function fromAPIItem(item: APIContinuityItem): ContinuityItem {
  return {
    id: item.id,
    kind: item.kind,
    versions: item.versions.map(fromAPIVersion),
  };
}

function currentVersion(item: ContinuityItem): Version {
  return item.versions[item.versions.length - 1];
}

function sameProvenance(left?: ContinuityProvenance, right?: ContinuityProvenance): boolean {
  if (!left || !right) return left === right;
  return left.source_id === right.source_id
    && left.source_kind === right.source_kind
    && left.source_ref === right.source_ref
    && left.message_ref === right.message_ref
    && left.source_sha256 === right.source_sha256
    && left.message_sha256 === right.message_sha256
    && left.start_byte === right.start_byte
    && left.end_byte === right.end_byte
    && left.quote_sha256 === right.quote_sha256
    && left.capture_mode === right.capture_mode
    && left.review_state === right.review_state
    && left.model_name === right.model_name
    && left.model_digest === right.model_digest
    && left.model_qualification_status === right.model_qualification_status;
}

function sameVersion(left: Version, right: Version): boolean {
  return left.number === right.number
    && left.title === right.title
    && left.body === right.body
    && left.topic === right.topic
    && left.validFrom === right.validFrom
    && left.validUntil === right.validUntil
    && left.savedAt === right.savedAt
    && sameProvenance(left.provenance, right.provenance);
}

function sameCurrentVersion(left: ContinuityItem, right: ContinuityItem): boolean {
  if (left.versions.length === 0 || right.versions.length === 0) return false;
  return left.id === right.id && left.kind === right.kind && sameVersion(currentVersion(left), currentVersion(right));
}

function isFixedSyntheticContinuityItem(item: ContinuityItem, provenance: ContinuityProvenance): boolean {
  if (item.kind !== "note" || item.versions.length < 1 || item.versions.length > 2) return false;
  return item.versions.every((version, index) => {
    const expectedBody = index === 0 ? CONTINUITY_SYNTHETIC_NOTE_BODY_V1 : CONTINUITY_SYNTHETIC_NOTE_BODY_V2;
    const expectedReviewState = index === 0 ? "owner_reviewed" : "owner_corrected";
    return version.number === index + 1
      && version.title === CONTINUITY_SYNTHETIC_NOTE_TITLE
      && version.body === expectedBody
      && version.topic === ""
      && version.validFrom === ""
      && version.validUntil === ""
      && sameProvenance(version.provenance, { ...provenance, review_state: expectedReviewState });
  });
}

function sameItemHistory(left: ContinuityItem, right: ContinuityItem): boolean {
  return left.id === right.id && left.kind === right.kind && left.versions.length === right.versions.length
    && left.versions.every((version, index) => sameVersion(version, right.versions[index]));
}

function storageReadbackDisclosure(retention: string, recovery: string): string {
  if (retention === "process_session_only" || recovery === "not_recovered_after_restart") {
    return "The core reports process-session-only retention; it does not recover after restart.";
  }
  if (retention === "persistent_database_candidate_unqualified" || recovery === "restart_readback_unqualified") {
    return "The core reports a persistent database candidate; restart readback remains unqualified.";
  }
  return "The core has not supplied a qualified retention or restart-recovery status.";
}

function storagePlaceDisclosure(retention: string): string {
  if (retention === "process_session_only") return "the running core's shared process memory";
  if (retention === "persistent_database_candidate_unqualified") return "the current local database candidate";
  return "the currently configured Continuity store";
}

function restartReadbackMessage(previous: ContinuityItem[], current: ContinuityItem[], retention: string, recovery: string): string {
  const restored = previous.filter((item) => current.some((candidate) => sameItemHistory(item, candidate))).length;
  if (restored === previous.length) {
    return `Fresh read after core restart returned the same ${restored} item${restored === 1 ? "" : "s"} and version histor${restored === 1 ? "y" : "ies"}. ${storageReadbackDisclosure(retention, recovery)}`;
  }
  return `Fresh read after core restart returned ${restored} of ${previous.length} prior item histories exactly. Inspect the current list before relying on any item. ${storageReadbackDisclosure(retention, recovery)}`;
}

function formatValidWindow(version: Version): string {
  if (!version.validFrom && !version.validUntil) return "";
  return `${version.validFrom || "Any start"} to ${version.validUntil || "Open-ended"}`;
}

export function ProtectedContinuityWorkbench() {
  const [calendarEvents, setCalendarEvents] = useState<LifePulseCalendarEvent[] | null | undefined>(undefined);
  const [calendarDisconnectGeneration, setCalendarDisconnectGeneration] = useState(0);
  const onGoogleCalendarDisconnected = () => {
    setCalendarEvents((current) => current?.filter((event) => event.sourceProvider !== "google_calendar"));
    setCalendarDisconnectGeneration((current) => current + 1);
  };
  const [connectionsOpen, setConnectionsOpen] = useState(() => connectionsPanelRequested(window.location.href));
  const connectionsEntryRef = useRef<HTMLButtonElement>(null);
  const [items, setItems] = useState<ContinuityItem[]>([]);
  const [libraryQuery, setLibraryQuery] = useState("");
  const [storeState, setStoreState] = useState<"loading" | "ready" | "error">("loading");
  const [hostCapabilities, setHostCapabilities] = useState<APIHostCapabilities | null>(null);
  const [hostCapabilitiesState, setHostCapabilitiesState] = useState<"loading" | "ready" | "error">("loading");
  const [hostCapabilitiesError, setHostCapabilitiesError] = useState("");
  const [hostCapabilitiesRefresh, setHostCapabilitiesRefresh] = useState(0);
  const [busy, setBusy] = useState(false);
  const [writeOutcomeUnknown, setWriteOutcomeUnknown] = useState(false);
  const [writeRejectionAwaitingRead, setWriteRejectionAwaitingRead] = useState(false);
  const [apiError, setAPIError] = useState("");
  const [apiErrorStatus, setAPIErrorStatus] = useState<number | null>(null);
  const [retentionStatus, setRetentionStatus] = useState("unknown");
  const [syntheticFixtureProvenance, setSyntheticFixtureProvenance] = useState<ContinuityProvenance | null>(null);
  const [syntheticFixtureError, setSyntheticFixtureError] = useState("");
  const [recoveryStatus, setRecoveryStatus] = useState("unknown");
  const [vaultStatus, setVaultStatus] = useState("unknown");
  const [serviceStartedAt, setServiceStartedAt] = useState("");
  const [dialog, setDialog] = useState<Dialog>(null);
  const [activeItemID, setActiveItemID] = useState("");
  const [draftTitle, setDraftTitle] = useState("");
  const [draftBody, setDraftBody] = useState("");
  const [draftTopic, setDraftTopic] = useState("");
  const [draftValidFrom, setDraftValidFrom] = useState("");
  const [draftValidUntil, setDraftValidUntil] = useState("");
  const [draftProvenance, setDraftProvenance] = useState<ContinuityProvenance | null>(null);
  const [syntheticSourceConfirmed, setSyntheticSourceConfirmed] = useState(false);
  const [correctionMode, setCorrectionMode] = useState(false);
  const [correctionConfirmed, setCorrectionConfirmed] = useState(false);
  const [forgetConfirmed, setForgetConfirmed] = useState(false);
  const [shareIDs, setShareIDs] = useState<string[]>([]);
  const [maskContact, setMaskContact] = useState(true);
  const [sharePreviewReady, setSharePreviewReady] = useState(false);
  const [importPreviewOpen, setImportPreviewOpen] = useState(false);
  const [packetStatus, setPacketStatus] = useState("");
  const [notice, setNotice] = useState("");
  const dialogRef = useRef<HTMLElement | null>(null);
  const refreshSequence = useRef(0);
  const etagRef = useRef("");
  const serviceStartedAtRef = useRef("");
  const observedItemsRef = useRef<ContinuityItem[]>([]);
  const restartSnapshotRef = useRef<ContinuityItem[] | null>(null);
  const edition = getEditionForDate(new Date());
  const activeItem = items.find((item) => item.id === activeItemID) ?? null;
  const visibleItems = useMemo(() => {
    const query = libraryQuery.trim().toLocaleLowerCase();
    return [...items]
      .filter((item) => {
        if (!query) return true;
        const version = currentVersion(item);
        return [version.title, version.body, version.topic ?? ""].some((value) => value.toLocaleLowerCase().includes(query));
      })
      .sort((a, b) => currentVersion(b).savedAt - currentVersion(a).savedAt);
  }, [items, libraryQuery]);
  const currentStoreCount = storeState === "ready" ? items.length.toString().padStart(2, "0") : "—";
  const currentStoreCountLabel = storeState === "loading" ? "checking list" : storeState === "error" ? "list unavailable" : items.length === 1 ? "saved item" : "saved items";
  const sameUserPrivacyLock = apiError.toLowerCase().includes("same-user process isolation");
  const ownerVerificationLock = apiErrorStatus === 409;
  const protectedListLocked = storeState === "error" && (ownerVerificationLock || sameUserPrivacyLock) && !writeOutcomeUnknown;
  const selectedForShare = useMemo(
    () => items.filter((item) => shareIDs.includes(item.id)),
    [items, shareIDs],
  );
  const temporalReviews = useMemo(() => findContinuityTemporalReviews(items), [items]);
  const syntheticPersistentMode = retentionStatus === "persistent_database_candidate_unqualified"
    || recoveryStatus === "restart_readback_unqualified";
  const fixedSyntheticItem = syntheticPersistentMode && syntheticFixtureProvenance && items.length === 1
    && isFixedSyntheticContinuityItem(items[0], syntheticFixtureProvenance) ? items[0] : null;
  const fixedSyntheticStateInvalid = syntheticPersistentMode && syntheticFixtureProvenance !== null
    && (items.length > 1 || (items.length === 1 && fixedSyntheticItem === null));

  useEffect(() => {
    let current = true;
    void buildSyntheticContinuityProvenance()
      .then((provenance) => { if (current) setSyntheticFixtureProvenance(provenance); })
      .catch((error: unknown) => { if (current) setSyntheticFixtureError(error instanceof Error ? error.message : "The fixed synthetic citation could not be prepared."); });
    return () => { current = false; };
  }, []);

  function applyItems(nextItems: ContinuityItem[]) {
    observedItemsRef.current = nextItems;
    setItems(nextItems);
    setShareIDs((existing) => existing.filter((id) => nextItems.some((item) => item.id === id)));
    setActiveItemID((existing) => nextItems.some((item) => item.id === existing) ? existing : "");
  }

  function applyListStatus(response: Extract<APIContinuityListResult, { notModified: false }>) {
    setRetentionStatus(response.retention || "unknown");
    setRecoveryStatus(response.recovery || "unknown");
    setVaultStatus(response.vault || "unknown");
  }

  function recordRestartReadback(nextItems: ContinuityItem[], retention = retentionStatus, recovery = recoveryStatus) {
    const previousItems = restartSnapshotRef.current;
    if (!previousItems) return;
    setNotice(restartReadbackMessage(previousItems, nextItems, retention, recovery));
    restartSnapshotRef.current = null;
  }

  async function readFreshItems(): Promise<ContinuityItem[]> {
    const response = await listContinuityItems("");
    if (response.notModified) throw new Error("The core did not return a fresh Continuity list.");
    if (response.etag) etagRef.current = response.etag;
    applyListStatus(response);
    const nextItems = response.items.map(fromAPIItem);
    recordRestartReadback(nextItems, response.retention, response.recovery);
    return nextItems;
  }

  async function loadItems() {
    const requestSequence = ++refreshSequence.current;
    setStoreState("loading");
    setAPIError("");
    try {
      const response = await listContinuityItems(etagRef.current);
      if (requestSequence !== refreshSequence.current) return;
      if (response.etag) etagRef.current = response.etag;
      if (response.notModified) {
        setAPIErrorStatus(null);
        setStoreState("ready");
        setWriteRejectionAwaitingRead(false);
        return;
      }
      applyListStatus(response);
      const nextItems = response.items.map(fromAPIItem);
      applyItems(nextItems);
      recordRestartReadback(nextItems, response.retention, response.recovery);
      setAPIErrorStatus(null);
      setStoreState("ready");
      setWriteRejectionAwaitingRead(false);
    } catch (error) {
      if (requestSequence !== refreshSequence.current) return;
      etagRef.current = "";
      applyItems([]);
      setAPIError(error instanceof Error ? error.message : "Could not reach the BHG core.");
      setAPIErrorStatus(error instanceof ContinuityAPIError ? error.status : null);
      setStoreState("error");
    }
  }

  useEffect(() => {
    let current = true;
    let inFlight = false;
    async function refresh(initial = false) {
      if (!current || inFlight) return;
      inFlight = true;
      const requestSequence = ++refreshSequence.current;
      if (initial) setStoreState("loading");
      try {
        const response = await listContinuityItems(etagRef.current);
        if (!current || requestSequence !== refreshSequence.current) return;
        if (response.etag) etagRef.current = response.etag;
        if (response.notModified) {
          setAPIError("");
          setAPIErrorStatus(null);
          setStoreState("ready");
          setWriteRejectionAwaitingRead(false);
          return;
        }
        applyListStatus(response);
        const nextItems = response.items.map(fromAPIItem);
        applyItems(nextItems);
        recordRestartReadback(nextItems, response.retention, response.recovery);
        setAPIError("");
        setAPIErrorStatus(null);
        setStoreState("ready");
        setWriteRejectionAwaitingRead(false);
      } catch (error) {
        if (!current || requestSequence !== refreshSequence.current) return;
        etagRef.current = "";
        applyItems([]);
        setAPIError(error instanceof Error ? error.message : "Could not reach the BHG core.");
        setAPIErrorStatus(error instanceof ContinuityAPIError ? error.status : null);
        setStoreState("error");
      } finally {
        inFlight = false;
      }
    }
    void refresh(true);
    const interval = window.setInterval(() => {
      if (!document.hidden) void refresh();
    }, 5000);
    const onFocus = () => void refresh();
    const onVisibility = () => { if (!document.hidden) void refresh(); };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      current = false;
      window.clearInterval(interval);
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, []);

  useEffect(() => {
    let current = true;
    let inFlight = false;
    async function refreshCoreIdentity() {
      if (!current || inFlight || document.hidden) return;
      inFlight = true;
      try {
        const status = await continuityRequest<APIOwnerVerificationStatus>("/api/v1/owner-verification/status");
        if (!current || !status.service_started_at) return;
        const previousStart = serviceStartedAtRef.current;
        serviceStartedAtRef.current = status.service_started_at;
        setServiceStartedAt(status.service_started_at);
        if (!previousStart || previousStart === status.service_started_at) return;
        const previousItems = observedItemsRef.current;
        if (previousItems.length === 0) return;
        restartSnapshotRef.current = previousItems.slice();
        etagRef.current = "";
        setAPIError("");
        setAPIErrorStatus(null);
        setNotice("The BHG core restarted. Continuity is checking the previous item histories against a fresh read from the new process.");
        applyItems([]);
        void loadItems();
      } catch {
        // Owner-verification status is only used to detect core restarts; the protected list remains authoritative.
      } finally {
        inFlight = false;
      }
    }
    void refreshCoreIdentity();
    const interval = window.setInterval(() => void refreshCoreIdentity(), 5000);
    const onFocus = () => void refreshCoreIdentity();
    const onVisibility = () => { if (!document.hidden) void refreshCoreIdentity(); };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      current = false;
      window.clearInterval(interval);
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, []);

  useEffect(() => {
    let current = true;
    setHostCapabilitiesState("loading");
    void continuityRequest<APISecurityBoundary>("/api/v1/security-boundary")
      .then((boundary) => {
        if (!boundary.host_capabilities) throw new Error("The BHG core did not return its host capability profile.");
        if (!current) return;
        setHostCapabilities(boundary.host_capabilities);
        setHostCapabilitiesError("");
        setHostCapabilitiesState("ready");
      })
      .catch((error) => {
        if (!current) return;
        setHostCapabilitiesError(error instanceof Error ? error.message : "Could not read the BHG host profile.");
        setHostCapabilitiesState("error");
      });
    return () => { current = false; };
  }, [hostCapabilitiesRefresh]);

  useEffect(() => {
    if (!dialog) return;
    const previousOverflow = document.body.style.overflow;
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    document.body.style.overflow = "hidden";
    const panel = dialogRef.current;
    const focusable = () => panel?.querySelectorAll<HTMLElement>("button:not([disabled]), input:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex='-1'])");
    focusable()?.[0]?.focus();
    function handleKey(event: KeyboardEvent) {
      if (event.key === "Escape") setDialog(null);
      if (event.key !== "Tab") return;
      const controls = focusable();
      if (!controls || controls.length === 0) {
        event.preventDefault();
        panel?.focus();
        return;
      }
      const first = controls[0];
      const last = controls[controls.length - 1];
      if (!panel?.contains(document.activeElement) || (!event.shiftKey && document.activeElement === last)) {
        event.preventDefault();
        first.focus();
      } else if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      }
    }
    window.addEventListener("keydown", handleKey);
    return () => {
      document.body.style.overflow = previousOverflow;
      window.removeEventListener("keydown", handleKey);
      previousFocus?.focus();
    };
  }, [dialog]);

  useEffect(() => {
    if (dialog === "detail" && activeItemID && !items.some((item) => item.id === activeItemID)) {
      setActiveItemID("");
      setDialog(null);
    }
  }, [activeItemID, dialog, items]);

  function openComposer(kind: ItemKind, item?: ContinuityItem, correction = false) {
    if (writeOutcomeUnknown) return;
    setActiveItemID(item?.id ?? "");
    const version = item ? currentVersion(item) : null;
    const fixedSyntheticCorrection = syntheticPersistentMode && correction;
    setDraftTitle(fixedSyntheticCorrection ? CONTINUITY_SYNTHETIC_NOTE_TITLE : version?.title ?? "");
    setDraftBody(fixedSyntheticCorrection ? CONTINUITY_SYNTHETIC_NOTE_BODY_V2 : version?.body ?? "");
    setDraftTopic(version?.topic ?? "");
    setDraftValidFrom(version?.validFrom ?? "");
    setDraftValidUntil(version?.validUntil ?? "");
    setDraftProvenance(null);
    setSyntheticSourceConfirmed(false);
    setCorrectionMode(correction);
    setCorrectionConfirmed(false);
    setNotice("");
    setDialog(kind);
  }

  async function openSyntheticSourceDraft(kind: ItemKind) {
    if (writeOutcomeUnknown || storeState !== "ready" || busy) return;
    if (syntheticPersistentMode && (kind !== "note" || items.length !== 0 || fixedSyntheticStateInvalid)) {
      setNotice("The protected synthetic store accepts only the fixed cited V1 note when no sample is present. Review the saved item to use its one fixed correction.");
      return;
    }
    setBusy(true);
    try {
      const provenance = syntheticFixtureProvenance ?? await buildSyntheticContinuityProvenance();
      setSyntheticFixtureProvenance(provenance);
      openComposer(kind);
      setDraftTitle(kind === "note" ? CONTINUITY_SYNTHETIC_NOTE_TITLE : "Prepare the planning session");
      setDraftBody(kind === "note"
        ? CONTINUITY_SYNTHETIC_NOTE_BODY_V1
        : "1. Confirm the room setup.\n2. Draft a two-part agenda.\n3. Check the materials before Thursday at 4:00.");
      setDraftTopic(syntheticPersistentMode ? "" : "community room planning");
      setDraftProvenance(provenance);
      setSyntheticSourceConfirmed(false);
    } catch (error) {
      setNotice(error instanceof Error ? error.message : "The synthetic source citation could not be prepared.");
    } finally {
      setBusy(false);
    }
  }

  function openDetails(item: ContinuityItem) {
    setActiveItemID(item.id);
    setForgetConfirmed(false);
    setNotice("");
    setDialog("detail");
  }

  async function saveItem(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (writeOutcomeUnknown) return;
    const title = draftTitle.trim();
    const body = draftBody.trim();
    if (!title || !body || (dialog !== "note" && dialog !== "plan") || storeState !== "ready" || busy) return;
    if (syntheticPersistentMode) {
      const exactCommonFields = title === CONTINUITY_SYNTHETIC_NOTE_TITLE
        && draftTopic.trim() === "" && draftValidFrom === "" && draftValidUntil === "";
      const fixedCreate = dialog === "note" && !activeItem && !correctionMode && items.length === 0
        && syntheticFixtureProvenance !== null && draftProvenance !== null
        && sameProvenance(draftProvenance, syntheticFixtureProvenance)
        && body === CONTINUITY_SYNTHETIC_NOTE_BODY_V1;
      const fixedCorrection = dialog === "note" && correctionMode && !!activeItem && !!fixedSyntheticItem
        && activeItem.id === fixedSyntheticItem.id && fixedSyntheticItem.versions.length === 1
        && currentVersion(fixedSyntheticItem).body === CONTINUITY_SYNTHETIC_NOTE_BODY_V1
        && body === CONTINUITY_SYNTHETIC_NOTE_BODY_V2;
      if (fixedSyntheticStateInvalid || !exactCommonFields || (!fixedCreate && !fixedCorrection)) {
        setNotice("This protected candidate accepts only the exact fixed synthetic V1 note and its one fixed V2 correction. No arbitrary note or plan was sent.");
        return;
      }
    }
    if (!etagRef.current) {
      setNotice("Reload the current Continuity list before making a change. No item was written.");
      return;
    }
    if (correctionMode && !correctionConfirmed) {
      setNotice("Review the current version and confirm this exact correction before saving.");
      return;
    }
    if (draftProvenance && !syntheticSourceConfirmed) {
      setNotice("Review the fabricated source passage and confirm its exact citation before saving.");
      return;
    }
    if (draftValidFrom && draftValidUntil && draftValidFrom > draftValidUntil) {
      setNotice("The start date must be on or before the end date.");
      return;
    }
    setBusy(true);
    setNotice("");
    setWriteRejectionAwaitingRead(false);
    let writeAccepted = false;
    let writeAttempted = false;
    try {
      refreshSequence.current += 1;
      const versionPayload = {
        title,
        body,
        topic: draftTopic.trim(),
        valid_from: draftValidFrom,
        valid_until: draftValidUntil,
      };
      let saved: ContinuityItem;
      let exactHistoryPredecessor: ContinuityItem | null = null;
      if (activeItem && correctionMode) {
        exactHistoryPredecessor = activeItem;
        writeAttempted = true;
        const correction = await continuityRequest<APIContinuityCorrection>(`/api/v1/continuity/items/${encodeURIComponent(activeItem.id)}/correction`, {
          method: "POST",
          headers: { "If-Match": etagRef.current },
          body: JSON.stringify({
            expected_version: currentVersion(activeItem).number,
            confirm_exact_version: true,
            ...versionPayload,
          }),
        });
        saved = { id: correction.item_id, kind: correction.kind, versions: [fromAPIVersion(correction.current_version)] };
      } else if (activeItem) {
        writeAttempted = true;
        saved = fromAPIItem(await continuityRequest<APIContinuityItem>(`/api/v1/continuity/items/${encodeURIComponent(activeItem.id)}`, {
          method: "PUT",
          headers: { "If-Match": etagRef.current },
          body: JSON.stringify(versionPayload),
        }));
      } else {
        writeAttempted = true;
        saved = fromAPIItem(await continuityRequest<APIContinuityItem>("/api/v1/continuity/items", {
          method: "POST",
          headers: { "If-Match": etagRef.current },
          body: JSON.stringify({
            kind: dialog,
            ...versionPayload,
            ...(draftProvenance ? { provenance: { ...draftProvenance, review_state: "owner_reviewed" } } : {}),
          }),
        }));
      }
      writeAccepted = true;
      etagRef.current = "";
      const nextItems = await readFreshItems();
      const readBack = nextItems.find((item) => item.id === saved.id);
      refreshSequence.current += 1;
      applyItems(nextItems);
      setAPIError("");
      setAPIErrorStatus(null);
      setStoreState("ready");
      const currentMatches = !!readBack && sameCurrentVersion(saved, readBack);
      const previousVersion = exactHistoryPredecessor ? currentVersion(exactHistoryPredecessor) : null;
      const historyMatches = !exactHistoryPredecessor || (!!readBack
        && previousVersion !== null
        && readBack.versions.length === exactHistoryPredecessor.versions.length + 1
        && currentVersion(saved).number === previousVersion.number + 1
        && exactHistoryPredecessor.versions.every((version, index) => sameVersion(version, readBack.versions[index]))
        && (!previousVersion.provenance || currentVersion(readBack).provenance?.review_state === "owner_corrected"));
      if (!currentMatches || !historyMatches) {
        setWriteOutcomeUnknown(true);
        setAPIError("A fresh protected-list read returned data but did not confirm the exact accepted version and preserved history.");
        setAPIErrorStatus(null);
        setNotice("The core returned a save response, but a fresh read did not confirm the exact current version and preserved history. No retry was sent. Reload this app to inspect the core before another write.");
        setDialog(null);
        return;
      }
      setWriteOutcomeUnknown(false);
      setNotice(activeItem
        ? `Updated and confirmed by a fresh read. Earlier wording remains in version history. ${storageReadbackDisclosure(retentionStatus, recoveryStatus)}`
        : `${dialog === "plan" ? "Plan" : "Note"} added and confirmed by a fresh read. ${storageReadbackDisclosure(retentionStatus, recoveryStatus)}`);
      setDialog(null);
      setDraftTitle("");
      setDraftBody("");
      setDraftTopic("");
      setDraftValidFrom("");
      setDraftValidUntil("");
      setDraftProvenance(null);
      setSyntheticSourceConfirmed(false);
      setCorrectionMode(false);
      setCorrectionConfirmed(false);
    } catch (error) {
      const reason = error instanceof Error ? error.message : "Could not verify the save in the BHG core.";
      const versionConflict = error instanceof ContinuityAPIError && (error.status === 409 || error.status === 412);
      const responseDetail = error instanceof ContinuityAPIError ? `HTTP ${error.status}: ${reason}` : reason;
      const responseStatus = error instanceof ContinuityAPIError ? error.status : null;
      const definitiveClientRejection = error instanceof ContinuityAPIError
        && error.status >= 400 && error.status < 500 && error.status !== 408 && error.status !== 429;

      if (!writeAccepted && versionConflict) {
        etagRef.current = "";
        setCorrectionConfirmed(false);
        setSyntheticSourceConfirmed(false);
        setDialog(null);
        setWriteRejectionAwaitingRead(true);
        setNotice(`The protected write was rejected because owner access or the reviewed list/item version could not be confirmed (HTTP ${responseStatus ?? "409/412"}). BHG did not accept this change. No retry was sent. Recheck protected access, reload the current list, and confirm the exact wording again.`);
        // A definitive conflict is followed only by a protected-list GET, never by resubmission.
        void loadItems();
      } else if (writeAccepted || (writeAttempted && !definitiveClientRejection)) {
        etagRef.current = "";
        applyItems([]);
        setWriteOutcomeUnknown(true);
        setAPIError(writeAccepted
          ? `The write endpoint returned success, but the fresh protected-list read failed: ${responseDetail}`
          : `The write result could not be verified: ${responseDetail}`);
        setAPIErrorStatus(error instanceof ContinuityAPIError ? error.status : null);
        setStoreState("error");
        setNotice(`The save outcome is unknown. ${responseDetail} BHG sent no retry. Reload this app to inspect the current protected list before another write.`);
        setDialog(null);
      } else {
        setNotice(reason);
      }
    } finally {
      setBusy(false);
    }
  }

  function openShare() {
    if (writeOutcomeUnknown) return;
    setShareIDs((existing) => existing.filter((id) => items.some((item) => item.id === id)));
    setSharePreviewReady(false);
    setImportPreviewOpen(false);
    setPacketStatus("");
    setNotice("");
    setDialog("share");
  }

  function toggleShare(id: string) {
    setShareIDs((existing) => existing.includes(id) ? existing.filter((candidate) => candidate !== id) : [...existing, id]);
    setSharePreviewReady(false);
    setPacketStatus("");
  }

  function downloadSharePacket() {
    if (!sharePreviewReady || selectedForShare.length === 0) return;
    const generatedAt = new Date();
    const packet = buildContinuityPreviewPacket(selectedForShare, maskContact, generatedAt);
    const link = document.createElement("a");
    let objectURL = "";
    try {
      const file = new Blob([JSON.stringify(packet, null, 2)], { type: "application/json;charset=utf-8" });
      objectURL = URL.createObjectURL(file);
      link.href = objectURL;
      link.download = `bhg-continuity-preview-${generatedAt.toISOString().slice(0, 10)}.json`;
      link.style.display = "none";
      document.body.append(link);
      link.click();
      setPacketStatus("Requested a JSON download on this device. Nothing was sent to a recipient or service.");
    } catch {
      setPacketStatus("The local packet could not be downloaded in this browser. Your notes were not changed.");
    } finally {
      link.remove();
      if (objectURL) window.setTimeout(() => URL.revokeObjectURL(objectURL), 60_000);
    }
  }

  async function removeItem(itemID: string) {
    if (writeOutcomeUnknown || busy || storeState !== "ready") return;
    const item = items.find((candidate) => candidate.id === itemID);
    if (!item) {
      setNotice("Reload the current Continuity list and review the exact item before forgetting it.");
      return;
    }
    if (!etagRef.current) {
      setNotice("Reload the current Continuity list before forgetting an item. No removal was requested.");
      return;
    }
    if (!forgetConfirmed) {
      setNotice("Review the exact item and confirm its current version before requesting forget.");
      return;
    }
    setBusy(true);
    let deleteAttempted = false;
    try {
      refreshSequence.current += 1;
      deleteAttempted = true;
      const outcome = await continuityRequest<APIContinuityForget>(`/api/v1/continuity/items/${encodeURIComponent(itemID)}/forget`, {
        method: "POST",
        headers: { "If-Match": etagRef.current },
        body: JSON.stringify({ expected_version: currentVersion(item).number, confirm_exact_item: true }),
      });
      setRetentionStatus(outcome.retention || "unknown");
      setRecoveryStatus(outcome.recovery || "unknown");
      setVaultStatus(outcome.vault_qualification || "unknown");
      const nextItems = await readFreshItems();
      if (nextItems.some((item) => item.id === itemID)) {
        throw new Error("The core accepted the forget request, but a fresh read still shows this item.");
      }
      refreshSequence.current += 1;
      applyItems(nextItems);
      setDialog(null);
      setAPIError("");
      setAPIErrorStatus(null);
      setStoreState("ready");
      setNotice(outcome.absent_from_current_session
        ? `Verified: the fresh read no longer contains this item. ${storageReadbackDisclosure(outcome.retention, outcome.recovery)} Secure erasure is not established.`
        : "The core did not confirm this item absent; inspect the fresh list before continuing.");
    } catch (error) {
      let reason = error instanceof Error ? error.message : "Could not verify the removal in the BHG core.";
      if (error instanceof ContinuityAPIError && (error.status === 409 || error.status === 412)) {
        etagRef.current = "";
        void loadItems();
      }
      if (deleteAttempted) {
        try {
          const currentItems = await readFreshItems();
          refreshSequence.current += 1;
          applyItems(currentItems);
          setAPIError("");
          setAPIErrorStatus(null);
          setStoreState("ready");
          if (!currentItems.some((item) => item.id === itemID)) {
            setDialog(null);
            setNotice(`Verified: the fresh read no longer contains this item. ${storageReadbackDisclosure(retentionStatus, recoveryStatus)} Secure erasure is not established.`);
            return;
          }
          reason = `${reason} The item is still present in the running core.`;
        } catch (readError) {
          const detail = readError instanceof Error ? readError.message : "the fresh list could not be read";
          reason = `${reason} The fresh list could not be verified: ${detail}`;
          etagRef.current = "";
          applyItems([]);
          setAPIError("The forget request may have reached the core, but BHG could not verify the current list. Retry the connection to inspect the session.");
          setAPIErrorStatus(readError instanceof ContinuityAPIError ? readError.status : null);
          setStoreState("error");
        }
        setDialog(null);
      }
      setNotice(deleteAttempted ? `Removal is not verified. ${reason}` : reason);
    } finally {
      setBusy(false);
    }
  }

  async function clearSession() {
    if (writeOutcomeUnknown || busy || storeState !== "ready") return;
    if (retentionStatus !== "process_session_only") {
      setNotice("Bulk clear is available only for the process-session store. Forget each exact item from the current repository instead.");
      return;
    }
    setBusy(true);
    let clearAttempted = false;
    let removedCount: number | null = null;
    try {
      refreshSequence.current += 1;
      clearAttempted = true;
      const result = await continuityRequest<APIContinuityClear>("/api/v1/continuity/items", { method: "DELETE" });
      removedCount = result.removed;
      const nextItems = await readFreshItems();
      if (nextItems.length > 0) {
        throw new Error("The core accepted the clear request, but a fresh read still contains items.");
      }
      refreshSequence.current += 1;
      applyItems(nextItems);
      setSharePreviewReady(false);
      setDialog(null);
      setAPIError("");
      setAPIErrorStatus(null);
      setStoreState("ready");
      setNotice(`Verified: the running core's current list is empty. ${result.removed} ${result.removed === 1 ? "item was" : "items were"} removed by this request. This does not guarantee secure erasure.`);
    } catch (error) {
      let reason = error instanceof Error ? error.message : "Could not verify the clear request in the BHG core.";
      if (clearAttempted) {
        try {
          const currentItems = await readFreshItems();
          refreshSequence.current += 1;
          applyItems(currentItems);
          setAPIError("");
          setAPIErrorStatus(null);
          setStoreState("ready");
          if (currentItems.length === 0) {
            setSharePreviewReady(false);
            setDialog(null);
            const count = removedCount === null ? "The response count is unavailable." : `${removedCount} ${removedCount === 1 ? "item was" : "items were"} removed by this request.`;
            setNotice(`Verified: the running core's current list is empty. ${count} This does not guarantee secure erasure.`);
            return;
          }
          reason = `${reason} ${currentItems.length} ${currentItems.length === 1 ? "item remains" : "items remain"} in the running core.`;
        } catch (readError) {
          const detail = readError instanceof Error ? readError.message : "the fresh list could not be read";
          reason = `${reason} The fresh list could not be verified: ${detail}`;
          etagRef.current = "";
          applyItems([]);
          setAPIError("The clear request may have reached the core, but BHG could not verify the current list. Retry the connection to inspect the session.");
          setAPIErrorStatus(readError instanceof ContinuityAPIError ? readError.status : null);
          setStoreState("error");
        }
        setDialog(null);
      }
      setNotice(clearAttempted ? `Clear is not verified. ${reason}` : reason);
    } finally {
      setBusy(false);
    }
  }

  const sessionStatusText = writeOutcomeUnknown
    ? "WRITE OUTCOME UNKNOWN"
    : storeState === "loading"
    ? "CONNECTING TO CORE"
    : storeState === "error"
      ? ownerVerificationLock ? "PROTECTED ACCESS BLOCKED" : "CORE UNAVAILABLE"
      : retentionStatus === "process_session_only"
        ? "CORE SESSION · RESTART CLEARS"
        : retentionStatus === "persistent_database_candidate_unqualified"
          ? "DATABASE CANDIDATE · RECOVERY UNQUALIFIED"
          : "CORE STORAGE · STATUS UNQUALIFIED";

  return (
    <main className="cw-page" data-theme={edition.id}>
      <header className="cw-header">
        <BrandIdentity className="cw-brand" href="/continuity/" label="CONTINUITY" />
        <nav className="cw-app-switch" aria-label="BHG applications">
          <a href={getBHGWorkbenchHref("commitments")}>Commitments</a>
          <a href={getBHGWorkbenchHref("continuity")} aria-current="page">Continuity</a>
          <a href="#continuity-storage-workspace">Storage &amp; recovery</a>
          <button ref={connectionsEntryRef} type="button" className="cw-connections-entry" onClick={() => {
            window.history.replaceState(window.history.state, "", workbenchPanelHref(window.location.href, "connections"));
            setConnectionsOpen(true);
          }}>Connections</button>
          <a href={window.location.pathname + "?view=seasonal"}>Seasonal preview</a>
        </nav>
        {items.length > 0 && retentionStatus === "process_session_only" && <button type="button" className="cw-clear-session" onClick={() => setDialog("clear")} disabled={writeOutcomeUnknown || busy}>Clear core session</button>}
        <details className="cw-host-profile">
          <summary>{hostCapabilitiesState === "ready" && hostCapabilities
            ? `BHG HOST · ${describeHostCapability(hostCapabilities.host_os)} · ${describeHostCapability(hostCapabilities.execution_location)}`
            : hostCapabilitiesState === "loading" ? "BHG HOST · checking status" : "BHG HOST · status unavailable"}</summary>
          <div className="cw-host-profile-popout">
            <p className="cw-eyebrow">SHARED CORE · CURRENT HOST</p>
            {hostCapabilitiesState === "error" ? (
              <div className="cw-host-profile-error" role="status"><p>{hostCapabilitiesError}</p><button type="button" onClick={() => setHostCapabilitiesRefresh((value) => value + 1)}>Retry</button></div>
            ) : hostCapabilities ? (
              <>
                <p>Continuity uses the BHG core on this device. {storageReadbackDisclosure(retentionStatus, recoveryStatus)} Remote approval and execution are unavailable.</p>
                <dl>
                  <div><dt>Host</dt><dd>{hostCapabilities.host_os} · {hostCapabilities.host_architecture}</dd></div>
                  <div><dt>Execution</dt><dd>{describeHostCapability(hostCapabilities.execution_location)}</dd></div>
                  <div><dt>Shared core</dt><dd>{describeHostCapability(hostCapabilities.core_scope)}</dd></div>
                  <div><dt>Owner verification</dt><dd>{describeHostCapability(hostCapabilities.owner_verification)}</dd></div>
                  <div><dt>Same-user isolation</dt><dd>{describeHostCapability(hostCapabilities.same_user_process_isolation)}</dd></div>
                  <div><dt>Protected storage</dt><dd>{describeHostCapability(hostCapabilities.protected_storage)}</dd></div>
                  <div><dt>Vault qualification</dt><dd>{describeHostCapability(vaultStatus)}</dd></div>
                  <div><dt>Core process started</dt><dd>{serviceStartedAt || "Unavailable"}</dd></div>
                  <div><dt>Background execution</dt><dd>{describeHostCapability(hostCapabilities.background_execution)}</dd></div>
                  <div><dt>Paired-device approval</dt><dd>{describeHostCapability(hostCapabilities.paired_device_approval)}</dd></div>
                  <div><dt>Remote execution</dt><dd>{describeHostCapability(hostCapabilities.remote_execution)}</dd></div>
                </dl>
              </>
            ) : <p>Reading the active BHG host profile…</p>}
          </div>
        </details>
        <div className="cw-session-status"><span />{sessionStatusText}</div>
      </header>

      <div className="cw-shell">
        {protectedListLocked && <div className="cw-api-state cw-access-notice" role="status" aria-label="Protected items unavailable">
          <span className="cw-empty-mark">!</span>
          <div>
            <strong>Saved items are locked on this device.</strong>
            <p>No saved details are shown or changed. You can recheck access or try the synthetic example.</p>
            <details><summary>Technical details</summary><p>{apiError} {writeRejectionAwaitingRead
              ? "The protected list refresh after the rejected write also returned HTTP 409. No item data is shown or actionable. Recheck access before another write."
              : ownerVerificationLock
                ? "This owner-protected list read returned HTTP 409 before any item action. Continue after the approved owner-authenticated setup is ready, then inspect the protected list before another write."
                : "The protected item list remains unavailable until same-user isolation and owner verification are qualified."}</p></details>
          </div>
          <div className="cw-access-actions">
            <button type="button" onClick={() => void loadItems()} disabled={busy}>Recheck access</button>
            <a className="cw-button quiet" href="/continuity/?view=workbench&mode=synthetic-preview">Try synthetic example</a>
          </div>
        </div>}
        {writeOutcomeUnknown && <div className="cw-api-state error" role="alert">
          <span className="cw-empty-mark">!</span>
          <div><strong>Write outcome unknown.</strong><p>{apiError || "A previous Continuity write may have reached the core, but BHG could not confirm the exact current item and history."} No retry was sent. Reload to inspect the current protected list before making another change; restart recovery remains unqualified.</p></div>
          <button type="button" onClick={() => window.location.reload()} disabled={busy}>Reload and inspect</button>
        </div>}
        <section className="cw-intro">
          <div>
            <p className="cw-eyebrow">YOUR CONTEXT · YOUR CHOICE</p>
            <h1>Find something I saved.</h1>
            <p className="cw-intro-copy">Search your recent notes and plans, or add a note when you want to carry a detail forward.</p>
          </div>
          <div className="cw-count-card"><span>IN CURRENT STORE</span><strong>{currentStoreCount}</strong><small>{currentStoreCountLabel}</small></div>
        </section>

        <TodayPlanningPartnerPanel
          storageMode="protected-service"
          mode="plans"
          calendarEvents={calendarEvents}
          calendarDisconnectGeneration={calendarDisconnectGeneration}
          onOpenConnections={() => setConnectionsOpen(true)}
          otherAppHref="/commitments/?view=workbench&panel=money"
          otherAppLabel="Commitments"
        />

        <LifePulsePanel onCalendarEventsChange={setCalendarEvents} onGoogleCalendarDisconnected={onGoogleCalendarDisconnected} />

        <StorageWorkspacePanel forgetCandidates={storeState === "ready" ? items.map((item) => ({
          id: item.id,
          title: currentVersion(item).title,
          version: currentVersion(item).number,
        })) : []} onFullForgetCompleted={loadItems} />

        <PortableRecoveryPanel />

        {connectionsOpen && <ConnectionsWorkspace app="continuity" focusOnMount={connectionsOpen} onClose={() => {
          setConnectionsOpen(false);
          window.history.replaceState(window.history.state, "", workbenchPanelHref(window.location.href, null));
          window.requestAnimationFrame(() => connectionsEntryRef.current?.focus());
        }} />}

        <section className="cw-actions" aria-label="Continuity actions">
          {!syntheticPersistentMode && <>
            <button type="button" className="cw-action-card" onClick={() => openComposer("note")} disabled={writeOutcomeUnknown || storeState !== "ready" || busy}>
              <span className="cw-action-icon"><BHGActionIcon name="note" /></span><span><small>CAPTURE</small><strong>Add a note</strong><em>A thought or detail you want to keep nearby.</em></span><b aria-hidden="true"><BHGActionIcon name="arrow" /></b>
            </button>
            <button type="button" className="cw-action-card" onClick={() => openComposer("plan")} disabled={writeOutcomeUnknown || storeState !== "ready" || busy}>
              <span className="cw-action-icon"><BHGActionIcon name="plan" /></span><span><small>PREPARE</small><strong>Shape a plan</strong><em>Write steps that can change as life does.</em></span><b aria-hidden="true"><BHGActionIcon name="arrow" /></b>
            </button>
          </>}
          <button type="button" className="cw-action-card share" onClick={openShare} disabled={writeOutcomeUnknown || storeState !== "ready" || busy || (syntheticPersistentMode && fixedSyntheticStateInvalid)}>
            <span className="cw-action-icon"><BHGActionIcon name="share" /></span><span><small>CHOOSE WHAT TRAVELS</small><strong>Build a share preview</strong><em>Review selected context and common contact redactions.</em></span><b aria-hidden="true"><BHGActionIcon name="arrow" /></b>
          </button>
        </section>

        <section className="cw-library" aria-labelledby="cw-library-title">
          <div className="cw-section-heading"><div><p className="cw-eyebrow">{syntheticPersistentMode ? "PROTECTED SYNTHETIC CANDIDATE" : "YOUR SESSION SPACE · RECENT FIRST"}</p><h2 id="cw-library-title">{syntheticPersistentMode ? "Fixed cited note" : "Notes and plans"}</h2></div><span>{storeState === "ready" ? `${items.length} ${items.length === 1 ? "ITEM" : "ITEMS"}` : storeState === "loading" ? "CHECKING" : "UNAVAILABLE"}</span></div>
          {!syntheticPersistentMode && <label className="cw-library-search" htmlFor="cw-library-search"><span>Find something I saved</span><input id="cw-library-search" type="search" value={libraryQuery} onChange={(event) => setLibraryQuery(event.currentTarget.value)} placeholder="Search notes, plans, or topics" disabled={storeState !== "ready"} /></label>}
          {storeState === "loading" ? (
            <div className="cw-api-state" role="status"><span className="cw-empty-mark">···</span><div><strong>Connecting to the BHG core.</strong><p>Loading the current Continuity item list from the shared local core.</p></div></div>
          ) : storeState === "error" ? (
            ownerVerificationLock ? (
              <div className="cw-api-state" role="status"><span className="cw-empty-mark">!</span><div><strong>Protected list unavailable.</strong><p>No saved records are shown while device access is blocked. Use the notice above to recheck access.</p></div></div>
            ) : (
              <div className="cw-api-state error" role="alert">
                <span className="cw-empty-mark">!</span>
                <div>
                  <strong>{sameUserPrivacyLock ? "Private Continuity access is locked." : "Could not load the Continuity core."}</strong>
                  <p>{apiError} {writeOutcomeUnknown
                    ? "The previous write may have reached the core. No retry was sent; reload this app to inspect the current list before another change."
                    : sameUserPrivacyLock
                      ? "The protected item list remains unavailable until same-user isolation and owner verification are qualified."
                      : "No item data is shown. Reconnect the local BHG core, then inspect the protected list before making another change."}</p>
                </div>
                <button type="button" onClick={() => writeOutcomeUnknown ? window.location.reload() : void loadItems()} disabled={busy}>{writeOutcomeUnknown ? "Reload and inspect" : "Retry connection"}</button>
              </div>
            )
          ) : syntheticPersistentMode && !syntheticFixtureProvenance ? (
            <div className="cw-api-state" role="status"><span className="cw-empty-mark">...</span><div><strong>Checking the fixed sample.</strong><p>Preparing its exact citation before showing protected candidate data.</p></div></div>
          ) : syntheticPersistentMode && fixedSyntheticStateInvalid ? (
            <div className="cw-api-state error" role="alert"><span className="cw-empty-mark">!</span><div><strong>Unexpected protected sample state.</strong><p>BHG will not display or change items outside the fixed synthetic note and its one correction.</p></div></div>
          ) : items.length === 0 ? (
            syntheticPersistentMode
              ? <div className="cw-empty"><span className="cw-empty-mark">.</span><div><strong>No fixed note is in the protected list.</strong><p>Use the fixed synthetic note panel above to save V1. Browser storage is a separate preview. {storageReadbackDisclosure(retentionStatus, recoveryStatus)}</p></div></div>
              : <div className="cw-empty"><span className="cw-empty-mark">+</span><div><strong>Nothing here yet.</strong><p>Add a note or plan when the protected list is available. {storageReadbackDisclosure(retentionStatus, recoveryStatus)}</p></div><button type="button" onClick={() => openComposer("note")} disabled={writeOutcomeUnknown || busy || storeState !== "ready"}>Capture your first note <b aria-hidden="true">&gt;</b></button></div>
          ) : visibleItems.length === 0 ? (
            <div className="cw-empty"><span className="cw-empty-mark">?</span><div><strong>No matching notes or plans.</strong><p>Try another title, detail, or topic.</p></div><button type="button" onClick={() => setLibraryQuery("")}>Clear search <b aria-hidden="true">×</b></button></div>
          ) : (
            <div className="cw-item-grid">
              {visibleItems.map((item) => {
                const version = currentVersion(item);
                return <article className="cw-item-card" key={item.id}>
                  <button type="button" className="cw-item-main" onClick={() => openDetails(item)} aria-label={`Open ${version.title}`}>
                    <span className="cw-item-meta"><span>{item.kind === "plan" ? "PLAN" : "NOTE"}</span><small>v{version.number} · {new Date(version.savedAt).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}</small></span>
                    <strong>{version.title}</strong><p>{version.body}</p>{version.topic && <small className="cw-item-context">TOPIC · {version.topic}</small>}{formatValidWindow(version) && <small className="cw-item-context">DATES · {formatValidWindow(version)}</small>}<span className="cw-item-open">Open details <b aria-hidden="true">↗</b></span>
                  </button>
                  <label className="cw-item-share"><input type="checkbox" checked={shareIDs.includes(item.id)} onChange={() => toggleShare(item.id)} /><span>Include in share preview</span></label>
                </article>;
              })}
            </div>
          )}
        </section>

        <section className="cw-synthetic-source" aria-labelledby="cw-synthetic-source-title">
          <div className="cw-synthetic-source-copy">
            <p className="cw-eyebrow">{syntheticPersistentMode ? "FIXED SYNTHETIC SOURCE / PROTECTED CORE" : "FABRICATED SOURCE / LOCAL WORKBENCH"}</p>
            <h2 id="cw-synthetic-source-title">Start from one exact passage.</h2>
            <blockquote>{CONTINUITY_SYNTHETIC_SOURCE.quote}</blockquote>
            <p>This fixed demo passage is synthetic. Its citation records source and quote hashes plus byte offsets; it is not an external source or an authenticity claim. No Gmail, model, or provider is used.</p>
          </div>
          <div className="cw-synthetic-source-actions">
            <a className="cw-button secondary" href="/continuity/?view=workbench&mode=synthetic-preview"><BHGActionIcon name="arrow" /> Open browser-only preview</a>
            {!syntheticPersistentMode && <>
              <button type="button" className="cw-button secondary" onClick={() => void openSyntheticSourceDraft("note")} disabled={storeState !== "ready" || busy}>Use passage for a note</button>
              <button type="button" className="cw-button secondary" onClick={() => void openSyntheticSourceDraft("plan")} disabled={storeState !== "ready" || busy}>Draft a plan from it</button>
            </>}
          </div>
        </section>

        {syntheticPersistentMode && storeState === "ready" && <section className="cw-synthetic-source" aria-labelledby="cw-protected-synthetic-title">
          <div className="cw-synthetic-source-copy">
            <p className="cw-eyebrow">SYNTHETIC ONLY / DATABASE CANDIDATE</p>
            <h2 id="cw-protected-synthetic-title">One cited note, with a fixed correction.</h2>
            <p>This path reads and writes the fixed sample through the protected Continuity API. It accepts the bundled V1 wording and one fixed V2 correction only; arbitrary note and plan text are unavailable in this mode. {storageReadbackDisclosure(retentionStatus, recoveryStatus)}</p>
            {syntheticFixtureError && <p className="cw-api-state error" role="alert">{syntheticFixtureError}</p>}
            {!syntheticFixtureProvenance && !syntheticFixtureError && <p role="status">Preparing the exact synthetic citation...</p>}
            {fixedSyntheticStateInvalid && <p className="cw-api-state error" role="alert">The protected list contains an unexpected item or version. BHG blocked the synthetic demo controls and will not display or change that state.</p>}
            {!fixedSyntheticStateInvalid && syntheticFixtureProvenance && items.length === 0 && <div className="cw-source-review" aria-label="Fixed synthetic note source">
              <strong>FIXED SYNTHETIC PASSAGE</strong>
              <blockquote>{CONTINUITY_SYNTHETIC_SOURCE.quote}</blockquote>
              <ContinuityProvenanceReference provenance={syntheticFixtureProvenance} expanded />
              <p>No item is currently listed by the protected core. Save the fixed V1 sample to begin. After a forget readback, the same fixed sample may be saved again.</p>
              <button type="button" className="cw-button primary" onClick={() => void openSyntheticSourceDraft("note")} disabled={writeOutcomeUnknown || storeState !== "ready" || busy || !syntheticFixtureProvenance}>Save fixed cited note</button>
            </div>}
            {!fixedSyntheticStateInvalid && fixedSyntheticItem && <div className="cw-source-review" aria-label="Fixed synthetic note readback">
              <strong>EXACT PROTECTED LIST READBACK</strong>
              <p>{currentVersion(fixedSyntheticItem).title} | version {currentVersion(fixedSyntheticItem).number}</p>
              <p>{currentVersion(fixedSyntheticItem).body}</p>
              <ContinuityProvenanceReference provenance={currentVersion(fixedSyntheticItem).provenance} expanded />
              <p><strong>Protected readback reference (not a signed receipt):</strong> item <code>{fixedSyntheticItem.id}</code>, current version {currentVersion(fixedSyntheticItem).number}, {fixedSyntheticItem.versions.length} history version{fixedSyntheticItem.versions.length === 1 ? "" : "s"}. Current-list ETag: <code>{etagRef.current || "not returned"}</code>. The ETag is a state token; the item/version and citation hashes identify this synthetic readback.</p>
              <p>The item and version history above came from the protected API list, not browser storage. While this workbench stays open, it can compare a fresh protected read with its in-memory pre-restart snapshot after observing a changed core start time. Closing the app discards that comparison snapshot; for a cold relaunch, record the item ID, versions, citation hashes, and service identity before stopping. After an approved core restart and fresh owner login, choose Read again from protected core to compare this exact item and citation. A matching read is evidence for this synthetic record only; protected-storage and recovery qualification remain open until their full acceptance gates pass.</p>
              <div className="cw-dialog-actions">
                <button type="button" className="cw-button secondary" onClick={() => openDetails(fixedSyntheticItem)}>Inspect citation and history</button>
                <button type="button" className="cw-button secondary" onClick={() => writeOutcomeUnknown ? window.location.reload() : void loadItems()} disabled={busy}>{writeOutcomeUnknown ? "Reload and inspect" : "Read again from protected core"}</button>
              </div>
            </div>}
          </div>
        </section>}

        {temporalReviews.total > 0 && <section className="cw-temporal-review" aria-label="Timeline overlap review">
          <p className="cw-eyebrow">OWNER REVIEW · POSSIBLE TIMELINE OVERLAP</p>
          <details>
            <summary>{temporalReviews.total} shared-topic {temporalReviews.total === 1 ? "date window" : "date windows"} to review</summary>
            <p>BHG matched the topic you entered and overlapping dates. It cannot determine whether these notes or plans conflict.</p>
            <div className="cw-temporal-review-list">{temporalReviews.items.map((review) => <article key={`${review.first.id}:${review.second.id}`}>
              <span>{review.topic} · {review.overlapFrom || "Any start"} to {review.overlapUntil || "Open-ended"}</span>
              <div><button type="button" onClick={() => { const item = items.find((candidate) => candidate.id === review.first.id); if (item) openDetails(item); }}>{review.first.kind.toUpperCase()} · {review.first.title}</button><button type="button" onClick={() => { const item = items.find((candidate) => candidate.id === review.second.id); if (item) openDetails(item); }}>{review.second.kind.toUpperCase()} · {review.second.title}</button></div>
            </article>)}</div>
            {temporalReviews.total > temporalReviews.items.length && <small>Showing {temporalReviews.items.length} of {temporalReviews.total} overlaps. Add narrower topics or date ranges to focus this review.</small>}
          </details>
        </section>}

        <footer className="cw-footer"><span>{storageReadbackDisclosure(retentionStatus, recoveryStatus)}</span><span>NO MODEL · NO SERVICE SEND · OPTIONAL SELECTED LOCAL EXPORT</span><a href="/commitments/?view=workbench">Open Commitments <b aria-hidden="true">↗</b></a></footer>
      </div>

      {dialog && <div className="cw-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setDialog(null); }}>
        <section ref={dialogRef} className="cw-dialog" role="dialog" aria-modal="true" aria-labelledby="cw-dialog-title" tabIndex={-1}>
          <header className="cw-dialog-header"><div><p className="cw-eyebrow">{dialog === "share" ? "LOCAL REVIEW" : dialog === "detail" ? "CURRENT STORE ITEM" : dialog === "clear" || dialog === "forget" ? "EXACT ITEM CONTROL" : correctionMode ? "VERSION-BOUND CORRECTION" : draftProvenance ? "SYNTHETIC SOURCE REVIEW" : activeItem ? "NEW VERSION" : "LOCAL DRAFT"}</p><h2 id="cw-dialog-title">{dialog === "share" ? importPreviewOpen ? "Inspect a local packet" : "Review what would travel" : dialog === "detail" ? activeItem ? currentVersion(activeItem).title : "Item unavailable" : dialog === "forget" ? "Forget this item?" : dialog === "clear" ? "Clear this session?" : correctionMode ? "Correct this exact version" : activeItem ? "Revise this item" : dialog === "plan" ? "Shape a plan" : "Capture a note"}</h2></div><button type="button" className="cw-close" onClick={() => setDialog(null)} aria-label="Close">×</button></header>

          {(dialog === "note" || dialog === "plan") && <form className="cw-compose" onSubmit={saveItem}>
            {draftProvenance && <section className="cw-source-review" aria-label="Synthetic source passage and citation"><strong>SYNTHETIC SOURCE PASSAGE</strong><blockquote>{CONTINUITY_SYNTHETIC_SOURCE.quote}</blockquote><p>This fabricated text and its reference hashes are included with this new item. They do not establish an outside source or factual authenticity.</p><ContinuityProvenanceReference provenance={draftProvenance} expanded /><label className="cw-confirm"><input type="checkbox" checked={syntheticSourceConfirmed} onChange={(event) => setSyntheticSourceConfirmed(event.target.checked)} disabled={busy} /><span>I reviewed this exact synthetic passage and want its citation attached to the new item.</span></label></section>}
            <label><span>{dialog === "plan" ? "Plan name" : "Note title"}</span><input autoFocus maxLength={120} value={draftTitle} onChange={(event) => setDraftTitle(event.target.value)} readOnly={syntheticPersistentMode} placeholder={dialog === "plan" ? "A plan for a difficult morning" : "Something I want to remember"} required /></label>
            <label><span>{dialog === "plan" ? "Steps or details" : "Your note"}</span><textarea maxLength={8000} rows={7} value={draftBody} onChange={(event) => setDraftBody(event.target.value)} readOnly={syntheticPersistentMode} placeholder={dialog === "plan" ? "What helps? What is one small next step?" : "Write only what you want to carry forward."} required /></label>
            {!syntheticPersistentMode && <>
              <label><span>Topic (optional)</span><input maxLength={80} value={draftTopic} onChange={(event) => setDraftTopic(event.target.value)} placeholder="Use the same topic to compare related items" /></label>
              <div className="cw-date-fields"><label><span>Applies from (optional)</span><input type="date" value={draftValidFrom} onChange={(event) => setDraftValidFrom(event.target.value)} /></label><label><span>Applies until (optional)</span><input type="date" value={draftValidUntil} onChange={(event) => setDraftValidUntil(event.target.value)} min={draftValidFrom || undefined} /></label></div>
              <p className="cw-dialog-note">A matching topic and overlapping dates create an owner review prompt. BHG does not decide that the content contradicts.</p>
            </>}
            {syntheticPersistentMode && correctionMode && <section className="cw-source-review" aria-label="Fixed synthetic V2 correction preview"><strong>ONE ALLOWED CORRECTION</strong><p>{CONTINUITY_SYNTHETIC_NOTE_BODY_V2}</p><p>The protected candidate accepts this exact V2 wording only. Earlier wording remains visible in history.</p></section>}

            <p className="cw-dialog-note">{syntheticPersistentMode
              ? "This protected route writes only the fixed synthetic cited note and its one fixed correction. It does not accept arbitrary note or plan text. " + storageReadbackDisclosure(retentionStatus, recoveryStatus)
              : "This text goes to the local shared BHG core. " + storageReadbackDisclosure(retentionStatus, recoveryStatus) + " It is not sent to a model or external service."}</p>
            {correctionMode && activeItem && <label className="cw-confirm"><input type="checkbox" checked={correctionConfirmed} onChange={(event) => setCorrectionConfirmed(event.target.checked)} disabled={busy} /><span>I reviewed the current wording, version {currentVersion(activeItem).number}, and confirm this exact correction. Earlier wording should remain in history.</span></label>}
            <div className="cw-dialog-actions"><button type="button" className="cw-button quiet" onClick={() => setDialog(null)} disabled={busy}>Cancel</button><button type="submit" className="cw-button primary" disabled={writeOutcomeUnknown || busy || storeState !== "ready" || (correctionMode && !correctionConfirmed) || (!!draftProvenance && !syntheticSourceConfirmed)}>{busy ? "Saving..." : syntheticPersistentMode ? correctionMode ? "Save fixed V2 correction" : "Save fixed V1 note" : correctionMode ? "Correct this version" : activeItem ? "Save new version" : "Add to current store"}</button></div>
          </form>}

          {dialog === "detail" && activeItem && <div className="cw-detail">
            <div className="cw-detail-copy">
              <span className="cw-kind-chip">{activeItem.kind === "plan" ? "PLAN" : "NOTE"} · VERSION {currentVersion(activeItem).number}</span>
              <p>{currentVersion(activeItem).body}</p>
              <small>Current wording · {new Date(currentVersion(activeItem).savedAt).toLocaleString()}</small>
              {currentVersion(activeItem).topic && <small>Owner topic · {currentVersion(activeItem).topic}</small>}
              {formatValidWindow(currentVersion(activeItem)) && <small>Applies · {formatValidWindow(currentVersion(activeItem))}</small>}
              <ContinuityProvenanceReference provenance={currentVersion(activeItem).provenance} />
            </div>
            {activeItem.versions.length > 1 && <details className="cw-history" open>
              <summary>Earlier versions ({activeItem.versions.length - 1})</summary>
              {activeItem.versions.slice(0, -1).reverse().map((version) => <article key={version.number}>
                <span>VERSION {version.number} · {new Date(version.savedAt).toLocaleString()}</span>
                <strong>{version.title}</strong>
                <p>{version.body}</p>
                {version.topic && <small>TOPIC · {version.topic}</small>}
                {formatValidWindow(version) && <small>DATES · {formatValidWindow(version)}</small>}
                <ContinuityProvenanceReference provenance={version.provenance} />
              </article>)}
            </details>}
            <div className="cw-dialog-actions">
              <button type="button" className="cw-button quiet" onClick={() => { setForgetConfirmed(false); setDialog("forget"); }} disabled={writeOutcomeUnknown || busy}>Forget exact item</button>
              <button type="button" className="cw-button primary" onClick={() => openComposer(activeItem.kind, activeItem, true)} disabled={writeOutcomeUnknown || busy || (syntheticPersistentMode && currentVersion(activeItem).number !== 1)}>Correct this exact version</button>
            </div>
          </div>}

          {dialog === "forget" && activeItem && <div className="cw-detail cw-clear-confirm">
            <p>Forget “{currentVersion(activeItem).title}”, current version {currentVersion(activeItem).number}, and its {activeItem.versions.length === 1 ? "wording version" : `${activeItem.versions.length} wording versions`} from {storagePlaceDisclosure(retentionStatus)}?</p>
            <p className="cw-dialog-note">The protected core requires this exact item version and current-list ETag. BHG reads the current list back to check that the item is absent. This cannot promise secure erasure or remove any local export you already downloaded.</p>
            <label className="cw-confirm"><input type="checkbox" checked={forgetConfirmed} onChange={(event) => setForgetConfirmed(event.target.checked)} disabled={busy} /><span>I reviewed this exact item and confirm forgetting version {currentVersion(activeItem).number} from the current store.</span></label>
            <div className="cw-dialog-actions"><button type="button" className="cw-button quiet" onClick={() => setDialog("detail")} disabled={busy}>Keep item</button><button type="button" className="cw-button primary" onClick={() => void removeItem(activeItem.id)} disabled={writeOutcomeUnknown || busy || !forgetConfirmed}>{busy ? "Forgetting…" : "Forget this item"}</button></div>
          </div>}

          {dialog === "clear" && <div className="cw-detail cw-clear-confirm">
            <p>This clears {items.length} {items.length === 1 ? "note or plan" : "notes and plans"} from the running core's shared in-memory session, including version history. Other Continuity tabs will see the cleared state.</p>
            <p className="cw-dialog-note">BHG reads the current list back after clearing to check that no items remain. This only verifies the active core's list; it is not a secure-erasure guarantee and does not remove any local exports.</p>
            <div className="cw-dialog-actions"><button type="button" className="cw-button quiet" onClick={() => setDialog(null)} disabled={busy}>Keep items</button><button type="button" className="cw-button primary" onClick={() => void clearSession()} disabled={busy}>{busy ? "Clearing…" : `Clear ${items.length} ${items.length === 1 ? "item" : "items"}`}</button></div>
          </div>}

          {dialog === "share" && (importPreviewOpen
            ? <ContinuityPacketImportPanel onClose={() => setImportPreviewOpen(false)} />
            : <div className="cw-share-flow">
            <p className="cw-share-intro">Choose each note or plan to include. BHG will prepare a local preview only; nothing leaves this device.</p>
            {items.length === 0 ? <div className="cw-share-empty">Add a note or plan before preparing a preview.</div> : <div className="cw-share-options">{items.map((item) => <label key={item.id}><input type="checkbox" checked={shareIDs.includes(item.id)} onChange={() => toggleShare(item.id)} /><span><strong>{currentVersion(item).title}</strong><small>{item.kind === "plan" ? "Plan" : "Note"} · version {currentVersion(item).number}</small></span></label>)}</div>}
            <label className="cw-redaction-toggle"><input type="checkbox" checked={maskContact} onChange={(event) => { setMaskContact(event.target.checked); setSharePreviewReady(false); setPacketStatus(""); }} /><span><strong>Mask common email and phone patterns</strong><small>Review every line; pattern matching may miss details or mask unrelated numbers.</small></span></label>
            <button type="button" className="cw-button secondary" disabled={selectedForShare.length === 0} onClick={() => setSharePreviewReady(true)}>Build local preview</button>
            {sharePreviewReady && selectedForShare.some((item) => currentVersion(item).topic || currentVersion(item).validFrom || currentVersion(item).validUntil) && <section className="cw-preview cw-preview-context" aria-label="Topic and date metadata in packet"><strong>TOPIC AND DATE METADATA</strong><p className="cw-preview-boundary">Owner-entered metadata is part of the packet. Common-pattern masking also applies to topic text.</p>{selectedForShare.map((item) => <article key={item.id}><span>{maskContact ? redactCommonContact(currentVersion(item).title) : currentVersion(item).title}</span><p>{currentVersion(item).topic ? `Topic · ${maskContact ? redactCommonContact(currentVersion(item).topic) : currentVersion(item).topic}` : "No topic"}</p><p>{formatValidWindow(currentVersion(item)) || "No date window"}</p>{maskContact && <details className="cw-original"><summary>Compare original topic and date metadata</summary><p>{currentVersion(item).topic ? `Topic · ${currentVersion(item).topic}` : "No topic"}</p><p>{formatValidWindow(currentVersion(item)) || "No date window"}</p></details>}</article>)}</section>}
            {sharePreviewReady && selectedForShare.length > 0 && <section className="cw-preview" aria-label="Share packet preview">
              <div className="cw-preview-heading">
                <strong>LOCAL SHARE PREVIEW</strong>
                <span>{selectedForShare.length} {selectedForShare.length === 1 ? "item" : "items"}</span>
              </div>
              <p className="cw-preview-boundary">The JSON includes this current version's source/model reference metadata when present, or null when it has none. Source text and message bodies are not copied into that metadata block.</p>
              {selectedForShare.map((item) => <article key={item.id}>
                <span>{item.kind === "plan" ? "PLAN" : "NOTE"} · v{currentVersion(item).number}</span>
                <strong>{maskContact ? redactCommonContact(currentVersion(item).title) : currentVersion(item).title}</strong>
                <p>{maskContact ? redactCommonContact(currentVersion(item).body) : currentVersion(item).body}</p>
                {maskContact && <details className="cw-original">
                  <summary>Compare with original wording</summary>
                  <strong>{currentVersion(item).title}</strong>
                  <p>{currentVersion(item).body}</p>
                </details>}
                <ContinuityProvenanceReference provenance={currentVersion(item).provenance} maskContact={maskContact} expanded />
              </article>)}
              <p className="cw-preview-boundary">Preview only · no recipient, model, or external service is configured.</p>
              <p className="cw-preview-boundary">Reference IDs and digests do not prove source authenticity, model correctness, or durable retention. A download writes this selected current version to a JSON file on this device. Pattern masking is not a guarantee; review the file before sharing.</p>
              <button type="button" className="cw-button secondary" onClick={downloadSharePacket}>Download local JSON packet</button>
              {packetStatus && <p className="cw-packet-status" role="status">{packetStatus}</p>}
            </section>}
            <div className="cw-dialog-actions"><button type="button" className="cw-button quiet" onClick={() => setDialog(null)}>Close</button><button type="button" className="cw-button secondary" onClick={() => setImportPreviewOpen(true)}>Inspect a local preview packet</button></div>
          </div>)}
        </section>
      </div>}
      {notice && <p className="cw-toast" role="status">{notice}<button type="button" onClick={() => setNotice("")} aria-label="Dismiss">×</button></p>}
    </main>
  );
}

export default function ContinuityWorkbench() {
  if (typeof window !== "undefined" && new URLSearchParams(window.location.search).get("mode") === "session-planning") {
    return <ContinuitySessionPlanning />;
  }
  return <ProtectedContinuityWorkbench />;
}
