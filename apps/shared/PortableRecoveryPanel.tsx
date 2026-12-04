import { useEffect, useState } from "react";
import {
  confirmPortableArchiveDelivery,
  activatePortableRestoreOwnerAction,
  establishPortableFirstRunOwnerSession,
  enrollPortableFirstRunOwner,
  initializeNewEmptyVault,
  loadPortableFirstRunStorageStatus,
  loadPortableOwnerBootstrapStatus,
  discardPortableRestoreCandidate,
  PortableRestoreCandidateDiscardUncertainError,
  readPortableRestoreOwnerActionStatus,
  reconcilePortableRestoreOwnerAction,
  PortableRestoreActivationUncertainError,
  PortableArchiveConfirmationUncertainError,
  PortableArchiveReleaseUncertainError,
  preparePortableArchiveExport,
  preparePortableRestoreOwnerAction,
  releasePortableArchiveExport,
  requestPortableRestorePreview,
  requestNoVaultPortableArchivePreflight,
  requestPortableRestoreCandidateInventory,
  verifyPortableArchiveDelivery,
  portableRecoveryUploadLimitBytes,
  type PortableArchiveExport,
  type PortableArchivePreflight,
  type PortableFirstRunStorageStatus,
  type PortableOwnerBootstrapStatus,
  type PreparedPortableArchiveExport,
  type PortableRestorePreview,
  type PortableRestoreCandidate,
  type PortableRestoreCandidateInventory,
  type PortableRestoreActivation,
  type PreparedPortableRestoreOwnerAction,
  type PortableRestoreOwnerActionStatus,
} from "./portable-recovery";
import "./portable-recovery.css";

function downloadArchive(exported: PortableArchiveExport): void {
  const objectURL = URL.createObjectURL(exported.archive);
  const anchor = document.createElement("a");
  anchor.href = objectURL;
  anchor.download = `bhg-portable-${exported.metadata.id}.bhgpr`;
  anchor.hidden = true;
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(objectURL), 0);
}

function formatBytes(value: number): string {
  if (value < 1024) return `${value} bytes`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KiB`;
  return `${(value / (1024 * 1024)).toFixed(1)} MiB`;
}

export function PortableRecoveryPanel() {
  const installedPackagedOrigin = typeof window !== "undefined" && window.location.origin === "http://localhost:8787";
  const [firstRun, setFirstRun] = useState<
    | { state: "checking" }
    | { state: "ready"; status: PortableFirstRunStorageStatus }
    | { state: "failed"; message: string }
  >(() => installedPackagedOrigin ? { state: "checking" } : { state: "ready", status: {
    state: "initialized", owner_session_required: true, activation_allowed: false,
  } });

  useEffect(() => {
    if (!installedPackagedOrigin) return;
    let active = true;
    void loadPortableFirstRunStorageStatus().then((status) => {
      if (active) setFirstRun({ state: "ready", status });
    }).catch((cause: unknown) => {
      if (active) setFirstRun({ state: "failed", message: cause instanceof Error ? cause.message : "BHG could not verify first-run storage state." });
    });
    return () => { active = false; };
  }, [installedPackagedOrigin]);

  if (firstRun.state === "checking") {
    return <section className="bhg-portable-recovery" aria-label="Portable recovery first-run storage">
      <p role="status">Checking whether this device has an initialized personal vault…</p>
    </section>;
  }
  if (firstRun.state === "failed") {
    return <section className="bhg-portable-recovery" aria-label="Portable recovery first-run storage">
      <p className="bhg-portable-recovery__error" role="alert">{firstRun.message} Storage actions remain locked.</p>
      <button type="button" className="bhg-portable-recovery__quiet" onClick={() => {
        setFirstRun({ state: "checking" });
        void loadPortableFirstRunStorageStatus().then((status) => setFirstRun({ state: "ready", status }))
          .catch((cause: unknown) => setFirstRun({ state: "failed", message: cause instanceof Error ? cause.message : "BHG could not verify first-run storage state." }));
      }}>Retry storage status</button>
    </section>;
  }
  if (firstRun.status.state === "no_vault") {
    return <NoVaultFirstRunPanel onInitialized={(status) => setFirstRun({ state: "ready", status })} />;
  }
  if (firstRun.status.state === "unavailable") {
    return <section className="bhg-portable-recovery" aria-label="Portable recovery first-run storage">
      <p className="bhg-portable-recovery__error" role="alert">BHG cannot verify a safe first-run storage state. Existing or interrupted storage was preserved; portable recovery actions remain locked.</p>
    </section>;
  }
  return <PortableRecoveryWorkspace />;
}

function NoVaultFirstRunPanel({ onInitialized }: { onInitialized: (status: PortableFirstRunStorageStatus) => void }) {
  const [ownerStatus, setOwnerStatus] = useState<PortableOwnerBootstrapStatus | null>(null);
  const [ownerBusy, setOwnerBusy] = useState(false);
  const [ownerError, setOwnerError] = useState("");
  const [ownerNotice, setOwnerNotice] = useState("");
  const [archiveFile, setArchiveFile] = useState<File | null>(null);
  const [recoveryKey, setRecoveryKey] = useState("");
  const [inspectConfirmed, setInspectConfirmed] = useState(false);
  const [preflightBusy, setPreflightBusy] = useState(false);
  const [preflightError, setPreflightError] = useState("");
  const [preflight, setPreflight] = useState<PortableArchivePreflight | null>(null);
  const [initializeConfirmed, setInitializeConfirmed] = useState(false);
  const [initializeBusy, setInitializeBusy] = useState(false);
  const [initializeError, setInitializeError] = useState("");

  async function refreshOwnerStatus() {
    setOwnerBusy(true);
    setOwnerError("");
    try {
      setOwnerStatus(await loadPortableOwnerBootstrapStatus());
    } catch (cause) {
      setOwnerStatus(null);
      setOwnerError(cause instanceof Error ? cause.message : "BHG could not verify the current owner session.");
    } finally {
      setOwnerBusy(false);
    }
  }

  useEffect(() => { void refreshOwnerStatus(); }, []);

  async function enrollOwner() {
    setOwnerBusy(true);
    setOwnerError("");
    setOwnerNotice("");
    try {
      await enrollPortableFirstRunOwner();
      setOwnerNotice("BHG confirmed the owner credential. Start a fresh owner session to continue.");
      setOwnerStatus(await loadPortableOwnerBootstrapStatus());
    } catch (cause) {
      setOwnerError(cause instanceof Error ? cause.message : "BHG could not enroll owner verification.");
    } finally {
      setOwnerBusy(false);
    }
  }

  async function verifyOwnerSession() {
    setOwnerBusy(true);
    setOwnerError("");
    setOwnerNotice("");
    try {
      const session = await establishPortableFirstRunOwnerSession();
      const verification = ownerStatus?.verification;
      if (!verification) throw new Error("BHG could not confirm the owner verification record.");
      setOwnerStatus({ verification, session });
      setOwnerNotice("BHG established a current owner session. It authorizes local inspection and the separate empty-vault choice only.");
    } catch (cause) {
      setOwnerError(cause instanceof Error ? cause.message : "BHG could not establish a current owner session.");
      await refreshOwnerStatus();
    } finally {
      setOwnerBusy(false);
    }
  }

  async function inspectArchive() {
    if (!ownerStatus?.session.verified || !archiveFile || !recoveryKey || !inspectConfirmed || preflightBusy) return;
    setPreflightBusy(true);
    setPreflightError("");
    setPreflight(null);
    try {
      setPreflight(await requestNoVaultPortableArchivePreflight(archiveFile, recoveryKey.trim()));
    } catch (cause) {
      setPreflightError(cause instanceof Error ? cause.message : "BHG could not inspect this archive.");
    } finally {
      setRecoveryKey("");
      setPreflightBusy(false);
    }
  }

  async function initializeEmptyVault() {
    if (!ownerStatus?.session.verified || !initializeConfirmed || initializeBusy) return;
    setInitializeBusy(true);
    setInitializeError("");
    try {
      onInitialized(await initializeNewEmptyVault());
    } catch (cause) {
      setInitializeError(cause instanceof Error ? cause.message : "BHG could not initialize an empty vault.");
    } finally {
      setInitializeBusy(false);
    }
  }

  const ownerReady = ownerStatus?.verification.available === true && ownerStatus.verification.enrolled && ownerStatus.session.verified;
  const archiveTooLarge = archiveFile !== null && archiveFile.size > portableRecoveryUploadLimitBytes;

  return <section className="bhg-portable-recovery" aria-labelledby="portable-first-run-title">
    <header className="bhg-portable-recovery__header">
      <p className="bhg-portable-recovery__eyebrow">FIRST-RUN STORAGE</p>
      <h2 id="portable-first-run-title">No personal vault is initialized on this device</h2>
      <p>BHG has not created or changed a vault. Verify a local owner session before choosing either read-only archive inspection or creation of a new empty vault.</p>
    </header>

    <section className="bhg-portable-recovery__step" aria-labelledby="portable-first-run-owner-title">
      <h3 id="portable-first-run-owner-title">Verify the local owner</h3>
      {ownerStatus ? <p>Owner credential: <strong>{ownerStatus.verification.enrolled ? "enrolled" : "not enrolled"}</strong> · current session: <strong>{ownerStatus.session.verified ? "verified" : "not verified"}</strong></p> : <p role="status">Checking the service-owned owner record…</p>}
      {ownerStatus && !ownerStatus.verification.enrolled && <>
        <p className="bhg-portable-recovery__boundary">No owner credential is enrolled in this service store. Set up the local owner authenticator, then verify it in a fresh session. This does not bind an archive to a previous device owner.</p>
        <button type="button" className="bhg-portable-recovery__button" onClick={() => void enrollOwner()} disabled={ownerBusy}>Set up owner verification</button>
      </>}
      {ownerStatus?.verification.enrolled && !ownerStatus.session.verified && <button type="button" className="bhg-portable-recovery__button" onClick={() => void verifyOwnerSession()} disabled={ownerBusy}>
        {ownerBusy ? "Waiting for Windows Security…" : "Verify owner session"}
      </button>}
      {ownerBusy && !ownerStatus && <p role="status">Waiting for the protected owner service…</p>}
      {ownerError && <p className="bhg-portable-recovery__error" role="alert">{ownerError}</p>}
      {ownerNotice && <p className="bhg-portable-recovery__notice" role="status">{ownerNotice}</p>}
      {!ownerStatus && <button type="button" className="bhg-portable-recovery__quiet" onClick={() => void refreshOwnerStatus()} disabled={ownerBusy}>Retry owner status</button>}
    </section>

    <section className="bhg-portable-recovery__step" aria-labelledby="portable-first-run-inspect-title">
      <h3 id="portable-first-run-inspect-title">Inspect an owner-supplied archive</h3>
      <p className="bhg-portable-recovery__boundary">BHG authenticates the archive and recovery key in memory and reports bounded metadata only. It does not retain a restore candidate, bind this archive to a previous owner, prove independent deletion freshness, or activate a vault. Archive and key remain your responsibility.</p>
      <p className="bhg-portable-recovery__boundary">Packaged archive uploads are limited to 32 MiB.</p>
      <label className="bhg-portable-recovery__field"><span>Portable archive file</span>
        <input type="file" accept=".bhgpr,application/vnd.bhg.portable-recovery" disabled={!ownerReady || preflightBusy} onChange={(event) => {
          const selected = event.currentTarget.files?.[0] ?? null;
          setArchiveFile(selected); setPreflight(null);
          setPreflightError(selected && selected.size > portableRecoveryUploadLimitBytes
            ? "This packaged inspection supports archives up to 32 MiB. No upload was sent."
            : "");
        }} />
      </label>
      <label className="bhg-portable-recovery__field"><span>Recovery key for this archive</span>
        <input type="password" inputMode="text" autoComplete="off" spellCheck={false} value={recoveryKey} placeholder="64 hex characters"
          disabled={!ownerReady || preflightBusy} onInput={(event) => { setRecoveryKey(event.currentTarget.value); setPreflight(null); setPreflightError(""); }} />
      </label>
      <label className="bhg-portable-recovery__consent"><input type="checkbox" checked={inspectConfirmed} disabled={!ownerReady || preflightBusy}
        onChange={(event) => { setInspectConfirmed(event.currentTarget.checked); setPreflight(null); setPreflightError(""); }} />
        <span>I own this archive or am authorized to inspect it, and request a read-only check without importing its contents.</span>
      </label>
      <button type="button" className="bhg-portable-recovery__button" onClick={() => void inspectArchive()}
        disabled={!ownerReady || !archiveFile || archiveTooLarge || !recoveryKey.trim() || !inspectConfirmed || preflightBusy}>
        {preflightBusy ? "Authenticating archive in memory…" : "Inspect archive without importing it"}
      </button>
      {preflightError && <p className="bhg-portable-recovery__error" role="alert">{preflightError}</p>}
      {preflight && <div className="bhg-portable-recovery__preview" aria-label="No-vault read-only archive inspection">
        <p><strong>Authenticated archive · ephemeral read-only inspection</strong></p>
        <dl>
          <div><dt>Archive</dt><dd><code>{preflight.archive.id}</code> · {formatBytes(preflight.archive.archive_size_bytes)}</dd></div>
          <div><dt>Archive SHA-256</dt><dd><code>{preflight.archive.archive_sha256}</code></dd></div>
          <div><dt>Database integrity</dt><dd>{preflight.database_integrity}</dd></div>
          <div><dt>Engine / schema</dt><dd>{preflight.engine_version} / {preflight.schema_version}</dd></div>
          <div><dt>Store revision / items</dt><dd>{preflight.store_revision} / {preflight.item_count}</dd></div>
          <div><dt>Content classification</dt><dd>{preflight.content_classification}</dd></div>
          <div><dt>Deletion checkpoint</dt><dd>{preflight.deletion_checkpoint_status}</dd></div>
          <div><dt>Restore candidate persisted</dt><dd>No</dd></div>
          <div><dt>Activation</dt><dd>Unavailable</dd></div>
        </dl>
        <h4>Why this inspection cannot authorize a restore</h4>
        <ul>{preflight.blockers.map((blocker, index) => <li key={`${index}-${blocker}`}>{blocker}</li>)}</ul>
      </div>}
    </section>

    <section className="bhg-portable-recovery__step" aria-labelledby="portable-first-run-init-title">
      <h3 id="portable-first-run-init-title">Create a new empty vault</h3>
      <p className="bhg-portable-recovery__boundary">This creates a new device-local vault and does not import the archive above. After initialization, the no-vault inspection path closes. Existing, inaccessible, or interrupted storage states remain protected from replacement.</p>
      <label className="bhg-portable-recovery__consent"><input type="checkbox" checked={initializeConfirmed} disabled={!ownerReady || initializeBusy}
        onChange={(event) => { setInitializeConfirmed(event.currentTarget.checked); setInitializeError(""); }} />
        <span>I understand this creates a separate empty vault and will not restore or import any archive.</span>
      </label>
      <button type="button" className="bhg-portable-recovery__button" onClick={() => void initializeEmptyVault()}
        disabled={!ownerReady || !initializeConfirmed || initializeBusy}>
        {initializeBusy ? "Creating the new empty vault…" : "Initialize new empty vault"}
      </button>
      {initializeError && <p className="bhg-portable-recovery__error" role="alert">{initializeError}</p>}
    </section>
  </section>;
}

function PortableRecoveryWorkspace() {
  const [exportConfirmed, setExportConfirmed] = useState(false);
  const [exportBusy, setExportBusy] = useState(false);
  const [exportError, setExportError] = useState("");
  const [exportNotice, setExportNotice] = useState("");
  const [prepared, setPrepared] = useState<PreparedPortableArchiveExport | null>(null);
  const [exported, setExported] = useState<PortableArchiveExport | null>(null);
  const [archiveAndKeySaved, setArchiveAndKeySaved] = useState(false);
  const [deliveryVerificationToken, setDeliveryVerificationToken] = useState("");
  const [deliveryVerificationExpiresAt, setDeliveryVerificationExpiresAt] = useState("");
  const [deliveryVerificationBusy, setDeliveryVerificationBusy] = useState(false);
  const [deliveryVerificationError, setDeliveryVerificationError] = useState("");
  const [confirmDeliveryBusy, setConfirmDeliveryBusy] = useState(false);
  const [confirmDeliveryError, setConfirmDeliveryError] = useState("");
  const [archiveFile, setArchiveFile] = useState<File | null>(null);
  const [recoveryKey, setRecoveryKey] = useState("");
  const [restoreConfirmed, setRestoreConfirmed] = useState(false);
  const [restoreBusy, setRestoreBusy] = useState(false);
  const [restoreError, setRestoreError] = useState("");
  const [restorePreview, setRestorePreview] = useState<PortableRestorePreview | null>(null);
  const [restoreReviewBusy, setRestoreReviewBusy] = useState(false);
  const [restoreReviewError, setRestoreReviewError] = useState("");
  const [preparedRestore, setPreparedRestore] = useState<PreparedPortableRestoreOwnerAction | null>(null);
  const [restoreRetentionConfirmed, setRestoreRetentionConfirmed] = useState(false);
  const [restoreActivationBusy, setRestoreActivationBusy] = useState(false);
  const [restoreActivationError, setRestoreActivationError] = useState("");
  const [restoreActivationResult, setRestoreActivationResult] = useState<PortableRestoreActivation | null>(null);
  const [restorePendingReconciliation, setRestorePendingReconciliation] = useState<PreparedPortableRestoreOwnerAction | null>(null);
  const [restoreReconciliationStatus, setRestoreReconciliationStatus] = useState<PortableRestoreOwnerActionStatus | null>(null);
  const [restoreReconciliationBusy, setRestoreReconciliationBusy] = useState(false);
  const [candidateInventory, setCandidateInventory] = useState<PortableRestoreCandidateInventory | null>(null);
  const [candidateInventoryBusy, setCandidateInventoryBusy] = useState(false);
  const [candidateInventoryError, setCandidateInventoryError] = useState("");
  const [discardCandidateID, setDiscardCandidateID] = useState("");
  const [discardCandidateIDInput, setDiscardCandidateIDInput] = useState("");
  const [discardConfirmed, setDiscardConfirmed] = useState(false);
  const [discardBusyCandidateID, setDiscardBusyCandidateID] = useState("");
  const [discardNotice, setDiscardNotice] = useState("");

  async function createExport() {
    if (!exportConfirmed || exportBusy || confirmDeliveryBusy || deliveryVerificationBusy || prepared) return;
    setExportBusy(true);
    setExportError("");
    setExportNotice("");
    setPrepared(null);
    setExported(null);
    setArchiveAndKeySaved(false);
    setDeliveryVerificationToken("");
    setDeliveryVerificationExpiresAt("");
    setDeliveryVerificationError("");
    setRecoveryKey("");
    setArchiveFile(null);
    setRestoreConfirmed(false);
    setRestorePreview(null);
    setPreparedRestore(null);
    setRestoreRetentionConfirmed(false);
    setRestoreActivationResult(null);
    setRestoreActivationError("");
    setRestoreReviewError("");
    setRestorePendingReconciliation(null);
    setRestoreReconciliationStatus(null);
    setConfirmDeliveryError("");
    try {
      const next = await preparePortableArchiveExport();
      setPrepared(next);
      setExportNotice("Review this exact archive and checkpoint. No archive or recovery key has been released yet.");
    } catch (cause) {
      setExportError(cause instanceof Error ? cause.message : "BHG could not create a portable recovery archive.");
    } finally {
      setExportBusy(false);
    }
  }

  async function releasePreparedExport(value: PreparedPortableArchiveExport) {
    if (!exportConfirmed || exportBusy || confirmDeliveryBusy || deliveryVerificationBusy) return;
    setExportBusy(true);
    setExportError("");
    setExportNotice("");
    setExported(null);
    setArchiveAndKeySaved(false);
    setDeliveryVerificationToken("");
    setDeliveryVerificationExpiresAt("");
    setDeliveryVerificationError("");
    setRecoveryKey("");
    setArchiveFile(null);
    setRestoreConfirmed(false);
    setRestorePreview(null);
    setPreparedRestore(null);
    setRestoreRetentionConfirmed(false);
    setRestoreActivationResult(null);
    setRestoreActivationError("");
    setRestoreReviewError("");
    setRestorePendingReconciliation(null);
    setRestoreReconciliationStatus(null);
    setConfirmDeliveryError("");
    try {
      const created = await releasePortableArchiveExport(value);
      downloadArchive(created);
      setPrepared(null);
      setExported(created);
      setExportNotice("The archive download started. Save the archive and one-time key separately; older copies stay current until you confirm this exact pair.");
    } catch (cause) {
      if (cause instanceof PortableArchiveReleaseUncertainError) {
        setPrepared(null);
      }
      setExportError(cause instanceof Error ? cause.message : "BHG could not release this portable recovery archive.");
    } finally {
      setExportBusy(false);
    }
  }

  async function confirmDelivery() {
    if (!exported?.metadata.owner_confirmation_required || !archiveAndKeySaved || !deliveryVerificationToken || confirmDeliveryBusy) return;
    setConfirmDeliveryBusy(true);
    setConfirmDeliveryError("");
    try {
      await confirmPortableArchiveDelivery(exported.metadata, deliveryVerificationToken);
      setExported({ ...exported, recoveryKey: "", metadata: {
          ...exported.metadata,
          freshness_status: "current-after-owner-confirmation",
          owner_confirmation_required: false,
        } });
      setArchiveAndKeySaved(false);
      setDeliveryVerificationToken("");
      setDeliveryVerificationExpiresAt("");
      setExportNotice("This archive and key are confirmed. The independent checkpoint now recognizes this exact recovery pair.");
    } catch (cause) {
      setConfirmDeliveryError(cause instanceof PortableArchiveConfirmationUncertainError
        ? `Confirmation outcome unknown. ${cause.message} The server may have committed the checkpoint despite this response. Retry this same confirmation with the existing proof; do not start a replacement export until the outcome is resolved.`
        : cause instanceof Error
          ? `${cause.message} BHG did not accept this confirmation. If the short-lived proof expired, verify the same saved file and key again.`
          : "BHG did not accept this confirmation. If the short-lived proof expired, verify the same saved file and key again.");
    } finally {
      setConfirmDeliveryBusy(false);
    }
  }

  async function verifySavedPair() {
    if (!exported?.metadata.owner_confirmation_required || !archiveFile || !recoveryKey.trim() ||
        !restoreConfirmed || deliveryVerificationBusy || confirmDeliveryBusy) return;
    setDeliveryVerificationBusy(true);
    setDeliveryVerificationError("");
    setDeliveryVerificationToken("");
    setDeliveryVerificationExpiresAt("");
    try {
      const result = await verifyPortableArchiveDelivery(exported.metadata, archiveFile, recoveryKey.trim());
      setDeliveryVerificationToken(result.verification_token);
      setDeliveryVerificationExpiresAt(result.expires_at);
      setExportNotice("BHG authenticated the selected saved file with its separately re-entered key. The previous freshness checkpoint remains current until you confirm this pair.");
    } catch (cause) {
      setDeliveryVerificationError(cause instanceof Error
        ? cause.message
        : "BHG could not authenticate this saved archive and key. The previous checkpoint remains current.");
    } finally {
      setRecoveryKey("");
      setDeliveryVerificationBusy(false);
    }
  }

  async function previewRestore() {
    if (!archiveFile || !restoreConfirmed || !recoveryKey || restoreBusy) return;
    setRestoreBusy(true);
    setRestoreError("");
    setRestorePreview(null);
    setPreparedRestore(null);
    setRestoreRetentionConfirmed(false);
    setRestoreActivationResult(null);
    setRestoreActivationError("");
    setRestoreReviewError("");
    setRestorePendingReconciliation(null);
    setRestoreReconciliationStatus(null);
    try {
      const result = await requestPortableRestorePreview(archiveFile, recoveryKey.trim());
      setRestorePreview(result);
    } catch (cause) {
      setRestoreError(cause instanceof Error ? cause.message : "BHG could not preview this archive.");
    } finally {
      setRecoveryKey("");
      setRestoreBusy(false);
    }
  }

  async function reviewRestoreOwnerAction() {
    const candidateID = restorePreview?.preview?.backup.id;
    if (!candidateID || restorePreview?.state !== "quarantined" || restoreReviewBusy || restoreActivationBusy || restoreActivationResult) return;
    setRestoreReviewBusy(true);
    setRestoreReviewError("");
    setRestoreActivationError("");
    setRestoreActivationResult(null);
    setPreparedRestore(null);
    setRestoreRetentionConfirmed(false);
    try {
      setPreparedRestore(await preparePortableRestoreOwnerAction(candidateID));
    } catch (cause) {
      setRestoreReviewError(cause instanceof Error ? cause.message : "BHG could not prepare the exact restore owner review.");
    } finally {
      setRestoreReviewBusy(false);
    }
  }

  async function activateReviewedRestore() {
    if (!preparedRestore || !restoreRetentionConfirmed || restoreActivationBusy || restoreReviewBusy) return;
    setRestoreActivationBusy(true);
    setRestoreActivationError("");
    setRestoreActivationResult(null);
    try {
      const result = await activatePortableRestoreOwnerAction(preparedRestore);
      setRestoreActivationResult(result.activation);
      setPreparedRestore(null);
      setRestoreRetentionConfirmed(false);
      setRestorePendingReconciliation(null);
      setRestoreReconciliationStatus(null);
      setRestoreError("");
    } catch (cause) {
      if (cause instanceof PortableRestoreActivationUncertainError) {
        setRestorePendingReconciliation(preparedRestore);
        setPreparedRestore(null);
        setRestoreRetentionConfirmed(false);
      }
      setRestoreActivationError(cause instanceof Error ? cause.message : "BHG could not complete the exact restore action.");
    } finally {
      setRestoreActivationBusy(false);
    }
  }

  async function checkRestoreTransaction() {
    if (!restorePendingReconciliation || restoreReconciliationBusy) return;
    setRestoreReconciliationBusy(true);
    setRestoreActivationError("");
    try {
      const status = await readPortableRestoreOwnerActionStatus(restorePendingReconciliation);
      setRestoreReconciliationStatus(status);
      if (status.state === "committed" && status.activation) {
        setRestoreActivationResult(status.activation);
        setRestorePendingReconciliation(null);
      }
    } catch (cause) {
      setRestoreActivationError(cause instanceof Error ? cause.message : "BHG could not read the exact restore transaction.");
    } finally {
      setRestoreReconciliationBusy(false);
    }
  }

  async function resumeExactRestoreTransaction() {
    if (!restorePendingReconciliation || restoreReconciliationBusy) return;
    setRestoreReconciliationBusy(true);
    setRestoreActivationError("");
    try {
      const status = await reconcilePortableRestoreOwnerAction(restorePendingReconciliation);
      setRestoreReconciliationStatus(status);
      setRestoreActivationResult(status.activation ?? null);
      setRestorePendingReconciliation(null);
    } catch (cause) {
      setRestoreActivationError(cause instanceof Error ? cause.message : "BHG could not reconcile the exact restore transaction.");
    } finally {
      setRestoreReconciliationBusy(false);
    }
  }

  async function refreshCandidateInventory() {
    if (candidateInventoryBusy || discardBusyCandidateID) return;
    setCandidateInventoryBusy(true);
    setCandidateInventoryError("");
    setDiscardNotice("");
    setDiscardCandidateID("");
    setDiscardCandidateIDInput("");
    setDiscardConfirmed(false);
    try {
      setCandidateInventory(await requestPortableRestoreCandidateInventory());
    } catch (cause) {
      setCandidateInventoryError(cause instanceof Error ? cause.message : "BHG could not read the quarantine inventory.");
    } finally {
      setCandidateInventoryBusy(false);
    }
  }

  async function discardReviewedCandidate(candidate: PortableRestoreCandidate) {
    if (!candidate.can_discard || discardCandidateID !== candidate.candidate_id ||
        discardCandidateIDInput !== candidate.candidate_id || !discardConfirmed || discardBusyCandidateID) return;
    setDiscardBusyCandidateID(candidate.candidate_id);
    setCandidateInventoryError("");
    setDiscardNotice("");
    try {
      const result = await discardPortableRestoreCandidate(candidate, discardCandidateIDInput);
      setDiscardNotice(`BHG-managed copies for ${result.candidate_id} were removed and read back. The active vault was unchanged; this was not secure erasure and owner-held archives were not affected.`);
      setDiscardCandidateID("");
      setDiscardCandidateIDInput("");
      setDiscardConfirmed(false);
      setCandidateInventory(await requestPortableRestoreCandidateInventory());
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "BHG could not verify this candidate discard.";
      setCandidateInventoryError(message);
      if (cause instanceof PortableRestoreCandidateDiscardUncertainError) {
        setDiscardNotice("The discard result is uncertain. Do not repeat the request; refresh the inventory to reconcile the exact candidate.");
        setDiscardCandidateID("");
        setDiscardCandidateIDInput("");
        setDiscardConfirmed(false);
      }
    } finally {
      setDiscardBusyCandidateID("");
    }
  }

  return (
    <section className="bhg-portable-recovery" aria-labelledby="portable-recovery-title">
      <header className="bhg-portable-recovery__header">
        <div>
          <p className="bhg-portable-recovery__eyebrow">F13 · SYNTHETIC OWNER FLOW</p>
          <h2 id="portable-recovery-title">Portable recovery</h2>
        </div>
        <span className="bhg-portable-recovery__state">Activation gated</span>
      </header>

      <p className="bhg-portable-recovery__boundary">
        This owner flow is limited to BHG's synthetic, unqualified storage candidate. Each export uses a fresh key that BHG does not retain. BHG cannot erase external copies; older archives become stale only when an independent freshness checkpoint rejects them.
      </p>
      <p className="bhg-portable-recovery__boundary">
        To check a saved copy, choose that file and enter its matching key below. A current archive can open in read-only quarantine; a stale archive is rejected without opening or creating a candidate. Neither check authorizes replacing the active vault or shows whether other external copies still exist.
      </p>

      <section className="bhg-portable-recovery__step" aria-labelledby="portable-export-title">
        <h3 id="portable-export-title">Create an encrypted archive</h3>
        <label className="bhg-portable-recovery__consent">
          <input type="checkbox" checked={exportConfirmed} disabled={exportBusy || confirmDeliveryBusy || deliveryVerificationBusy}
            onChange={(event) => {
              setExportConfirmed(event.currentTarget.checked);
              setExportError("");
              if (!event.currentTarget.checked) {
                setExported(null);
                setExportNotice("");
                setArchiveAndKeySaved(false);
                setConfirmDeliveryError("");
              }
            }} />
          <span>I confirm this is synthetic-only data and understand the one-time key and external-copy limits.</span>
        </label>
        <button type="button" className="bhg-portable-recovery__button" onClick={() => void createExport()} disabled={!exportConfirmed || exportBusy || confirmDeliveryBusy || deliveryVerificationBusy || !!prepared}>
          {exportBusy && !prepared ? "Preparing one archive…" : "Prepare one synthetic archive"}
        </button>
        {exportError && <p className="bhg-portable-recovery__error" role="alert">{exportError}</p>}
        {exportNotice && <p className="bhg-portable-recovery__notice" role="status">{exportNotice}</p>}
        {prepared && <div className="bhg-portable-recovery__confirmation" aria-label="Exact archive owner approval">
          <p><strong>Review this exact archive before owner approval</strong></p>
          <p>The archive and one-time key are still held only in the protected service memory. Your authenticator must approve this bound action before BHG releases either one.</p>
          <dl>
            <div><dt>Archive</dt><dd><code>{prepared.archive.id}.bhgpr</code></dd></div>
            <div><dt>Archive SHA-256</dt><dd><code>{prepared.archive.archive_sha256}</code></dd></div>
            <div><dt>Snapshot SHA-256</dt><dd><code>{prepared.archive.snapshot_sha256}</code></dd></div>
            <div><dt>Freshness checkpoint</dt><dd>{prepared.archive.checkpoint_sequence} · <code>{prepared.archive.checkpoint_sha256}</code></dd></div>
            <div><dt>Owner action SHA-256</dt><dd><code>{prepared.owner_approval.action_sha256}</code></dd></div>
            <div><dt>Challenge expires</dt><dd>{new Date(prepared.owner_approval.expires_at).toLocaleTimeString()}</dd></div>
          </dl>
          <button type="button" className="bhg-portable-recovery__button" onClick={() => void releasePreparedExport(prepared)}
            disabled={!exportConfirmed || exportBusy || confirmDeliveryBusy || deliveryVerificationBusy}>
            {exportBusy ? "Waiting for Windows security…" : "Approve exact archive and release one-time key"}
          </button>
        </div>}
        {exported && <div className="bhg-portable-recovery__key" aria-label="One-time recovery key">
          {exported.recoveryKey ? <>
            <p><strong>One-time recovery key</strong></p>
            <code>{exported.recoveryKey}</code>
            <p>Save this key separately from the archive now. BHG will not store or re-display it.</p>
          </> : <p role="status">The one-time key has been cleared from this panel.</p>}
          {exported.metadata.owner_confirmation_required && <div className="bhg-portable-recovery__confirmation">
            <p>Choose the downloaded archive and re-enter its separately saved key in the verification step below. This authenticates the exact pair before the freshness checkpoint can advance.</p>
            <label className="bhg-portable-recovery__consent">
              <input type="checkbox" checked={archiveAndKeySaved} disabled={confirmDeliveryBusy || deliveryVerificationBusy}
                onChange={(event) => { setArchiveAndKeySaved(event.currentTarget.checked); setConfirmDeliveryError(""); }} />
              <span>I saved this exact archive and its one-time key separately.</span>
            </label>
            <button type="button" className="bhg-portable-recovery__quiet" onClick={() => void confirmDelivery()}
              disabled={!archiveAndKeySaved || !deliveryVerificationToken || confirmDeliveryBusy || deliveryVerificationBusy}>
              {confirmDeliveryBusy ? "Confirming freshness…" : "Confirm saved archive and key"}
            </button>
            {deliveryVerificationToken && <p className="bhg-portable-recovery__notice" role="status">
              Saved pair authenticated. Proof expires {new Date(deliveryVerificationExpiresAt).toLocaleTimeString()} and can confirm only this owner session, archive, and checkpoint. The separate recovery preview has not been opened yet.
            </p>}
            {deliveryVerificationError && <p className="bhg-portable-recovery__error" role="alert">{deliveryVerificationError}</p>}
            {confirmDeliveryError && <p className="bhg-portable-recovery__error" role="alert">{confirmDeliveryError}</p>}
          </div>}
          <dl>
            <div><dt>Archive</dt><dd><code>{exported.metadata.id}.bhgpr</code></dd></div>
            <div><dt>Size</dt><dd>{formatBytes(exported.metadata.archive_size_bytes)}</dd></div>
            <div><dt>SHA-256</dt><dd><code>{exported.metadata.archive_sha256}</code></dd></div>
          </dl>
          <button type="button" className="bhg-portable-recovery__quiet" disabled={confirmDeliveryBusy || deliveryVerificationBusy} onClick={() => {
            setExported(null);
            setArchiveAndKeySaved(false);
            setDeliveryVerificationToken("");
            setDeliveryVerificationExpiresAt("");
            setDeliveryVerificationError("");
            setConfirmDeliveryError("");
            setExportNotice("The one-time key was cleared from this panel. BHG did not verify any external copy.");
          }}>Clear key from this panel</button>
        </div>}
      </section>

      <section className="bhg-portable-recovery__step" aria-labelledby="portable-restore-title">
        <h3 id="portable-restore-title">Verify a saved archive in quarantine</h3>
        <section className="bhg-portable-recovery__confirmation" aria-labelledby="portable-candidate-inventory-title">
          <h4 id="portable-candidate-inventory-title">Review BHG-managed quarantine candidates</h4>
          <p className="bhg-portable-recovery__boundary">This inventory reads the exact candidate roles and digests. Discard removes only a never-activated candidate's matching BHG-managed quarantine and generation copies. It does not change the active vault, securely erase storage, or remove owner-held archives.</p>
          <button type="button" className="bhg-portable-recovery__quiet" onClick={() => void refreshCandidateInventory()}
            disabled={candidateInventoryBusy || !!discardBusyCandidateID}>
            {candidateInventoryBusy ? "Reading exact inventory…" : "Refresh quarantine inventory"}
          </button>
          {candidateInventoryError && <p className="bhg-portable-recovery__error" role="alert">{candidateInventoryError}</p>}
          {discardNotice && <p className="bhg-portable-recovery__notice" role="status">{discardNotice}</p>}
          {candidateInventory && <div aria-label="Portable restore candidate inventory">
            {candidateInventory.candidates.length === 0 && <p role="status">No portable restore candidates are registered.</p>}
            {candidateInventory.candidates.map((candidate) => <article className="bhg-portable-recovery__preview" key={candidate.candidate_id}>
              <p><strong>{candidate.role.replaceAll("-", " ")}</strong> · <code>{candidate.candidate_id}</code></p>
              <dl>
                <div><dt>Candidate database</dt><dd>{formatBytes(candidate.database_size_bytes)} · <code>{candidate.database_sha256}</code></dd></div>
                <div><dt>Candidate key envelope</dt><dd>{formatBytes(candidate.key_envelope_size_bytes)} · <code>{candidate.key_envelope_sha256}</code></dd></div>
                <div><dt>Quarantine database copy</dt><dd>{candidate.quarantine_database_present ? `${formatBytes(candidate.quarantine_database_size_bytes)} · ${candidate.quarantine_database_sha256}` : "missing"}</dd></div>
                <div><dt>Quarantine key copy</dt><dd>{candidate.quarantine_key_present ? `${formatBytes(candidate.quarantine_key_size_bytes)} · ${candidate.quarantine_key_sha256}` : "not present; candidate uses the active key envelope"}</dd></div>
              </dl>
              {candidate.discard_blockers.length > 0 && <ul>{candidate.discard_blockers.map((blocker) => <li key={blocker}>{blocker.replaceAll("-", " ")}</li>)}</ul>}
              {candidate.can_discard && <div className="bhg-portable-recovery__confirmation" aria-label={`Discard candidate ${candidate.candidate_id}`}>
                <label className="bhg-portable-recovery__consent">
                  <input type="checkbox" checked={discardConfirmed && discardCandidateID === candidate.candidate_id}
                    disabled={candidateInventoryBusy || !!discardBusyCandidateID}
                    onChange={(event) => {
                      setDiscardCandidateID(event.currentTarget.checked ? candidate.candidate_id : "");
                      setDiscardCandidateIDInput("");
                      setDiscardConfirmed(event.currentTarget.checked);
                      setDiscardNotice("");
                    }} />
                  <span>I reviewed these exact digests and approve deletion of only the BHG-managed copies.</span>
                </label>
                <label className="bhg-portable-recovery__field">
                  <span>Type the exact candidate ID to confirm</span>
                  <input type="text" autoComplete="off" spellCheck={false} value={discardCandidateIDInput}
                    disabled={!discardConfirmed || !!discardBusyCandidateID}
                    onInput={(event) => setDiscardCandidateIDInput(event.currentTarget.value)} />
                </label>
                <button type="button" className="bhg-portable-recovery__button" onClick={() => void discardReviewedCandidate(candidate)}
                  disabled={!discardConfirmed || discardCandidateID !== candidate.candidate_id || discardCandidateIDInput !== candidate.candidate_id || !!discardBusyCandidateID}>
                  {discardBusyCandidateID === candidate.candidate_id ? "Removing exact BHG-managed copies…" : "Discard this unactivated candidate"}
                </button>
              </div>}
            </article>)}
          </div>}
        </section>
        <label className="bhg-portable-recovery__field">
          <span>Portable archive file</span>
          <input type="file" accept=".bhgpr,application/vnd.bhg.portable-recovery" disabled={restoreBusy || deliveryVerificationBusy || confirmDeliveryBusy}
            onChange={(event) => {
              setArchiveFile(event.currentTarget.files?.[0] ?? null);
              setRestorePreview(null);
              setPreparedRestore(null);
              setRestoreRetentionConfirmed(false);
              setRestoreActivationResult(null);
              setRestoreActivationError("");
              setRestoreReviewError("");
              setRestorePendingReconciliation(null);
              setRestoreReconciliationStatus(null);
              setRestoreError("");
              setDeliveryVerificationToken("");
              setDeliveryVerificationExpiresAt("");
              setDeliveryVerificationError("");
            }} />
        </label>
        <label className="bhg-portable-recovery__field">
          <span>Recovery key for this archive</span>
          <input type="password" inputMode="text" autoComplete="off" spellCheck={false} value={recoveryKey}
            placeholder="64 hex characters" disabled={restoreBusy || deliveryVerificationBusy}
            onInput={(event) => {
              setRecoveryKey(event.currentTarget.value);
              setRestorePreview(null);
              setPreparedRestore(null);
              setRestoreRetentionConfirmed(false);
              setRestoreActivationResult(null);
              setRestoreActivationError("");
              setRestoreReviewError("");
              setRestorePendingReconciliation(null);
              setRestoreReconciliationStatus(null);
              setRestoreError("");
              setDeliveryVerificationToken("");
              setDeliveryVerificationExpiresAt("");
              setDeliveryVerificationError("");
            }} />
        </label>
        <label className="bhg-portable-recovery__consent">
          <input type="checkbox" checked={restoreConfirmed} disabled={restoreBusy || deliveryVerificationBusy || confirmDeliveryBusy}
            onChange={(event) => {
              setRestoreConfirmed(event.currentTarget.checked);
              setRestorePreview(null);
              setPreparedRestore(null);
              setRestoreRetentionConfirmed(false);
              setRestoreActivationResult(null);
              setRestoreActivationError("");
              setRestoreReviewError("");
              setRestorePendingReconciliation(null);
              setRestoreReconciliationStatus(null);
              setRestoreError("");
              setDeliveryVerificationToken("");
              setDeliveryVerificationExpiresAt("");
              setDeliveryVerificationError("");
            }} />
          <span>I confirm the selected file contains synthetic test data and request BHG to authenticate it without changing the active vault.</span>
        </label>
        {exported?.metadata.owner_confirmation_required ? <button type="button" className="bhg-portable-recovery__button" onClick={() => void verifySavedPair()}
          disabled={!archiveFile || !recoveryKey.trim() || !restoreConfirmed || restoreBusy || deliveryVerificationBusy || confirmDeliveryBusy}>
          {deliveryVerificationBusy ? "Authenticating saved pair…" : "Verify saved archive and key"}
        </button> : <button type="button" className="bhg-portable-recovery__button" onClick={() => void previewRestore()}
          disabled={!archiveFile || !recoveryKey.trim() || !restoreConfirmed || restoreBusy || deliveryVerificationBusy}>
          {restoreBusy ? "Opening read-only quarantine preview…" : "Preview archive in quarantine"}
        </button>
        }
        {exported?.metadata.owner_confirmation_required && <p className="bhg-portable-recovery__boundary">This saved-pair check authenticates the archive and key in memory. After confirming it, re-enter the key and run the separate read-only quarantine preview before any future restore decision.</p>}
        {deliveryVerificationError && <p className="bhg-portable-recovery__error" role="alert">{deliveryVerificationError}</p>}
        {restoreError && <p className="bhg-portable-recovery__error" role="alert">{restoreError}</p>}
        {restorePreview && <div className="bhg-portable-recovery__preview" aria-label={restorePreview.state === "stale" ? "Portable restore stale result" : "Portable restore quarantine preview"}>
          <p><strong>{restorePreview.state === "stale" ? "Stale archive · not opened" : "Authenticated archive · quarantined"}</strong></p>
          <dl>
            <div><dt>Archive</dt><dd><code>{restorePreview.archive.id}</code></dd></div>
            <div><dt>Created</dt><dd>{new Date(restorePreview.archive.created_at).toLocaleString()}</dd></div>
            <div><dt>Checkpoint</dt><dd>{restorePreview.archive.checkpoint_sequence} · {restorePreview.preview?.deletion_checkpoint_status.replaceAll("_", " ") ?? "stale; preview withheld"}</dd></div>
            <div><dt>Database</dt><dd>{restorePreview.preview?.database_integrity ?? "not opened; archive is stale"}</dd></div>
            {restorePreview.preview && <div><dt>Schema / items</dt><dd>{restorePreview.preview.schema_version} / {restorePreview.preview.item_count}</dd></div>}
            <div><dt>Older archives</dt><dd>{restorePreview.older_archives_status.replaceAll("_", " ")}</dd></div>
          </dl>
          <div>
            <h4>Why activation is unavailable</h4>
            <ul>{restorePreview.blockers.map((blocker, index) => <li key={`${index}-${blocker}`}>{blocker}</li>)}</ul>
          </div>
          <p className="bhg-portable-recovery__boundary">No active-store replacement occurred. BHG cannot delete the source archive or other owner-held copies. After a future qualified restore, create a fresh archive and key.</p>
          {restorePreview.state === "quarantined" && restorePreview.preview && <div className="bhg-portable-recovery__confirmation" aria-label="Portable restore owner review">
            <p><strong>Review an exact candidate restore</strong></p>
            <p>BHG will keep the complete displaced encrypted vault in protected quarantine. Retirement requires a separate owner action. The owner challenge is bound to the candidate, active vault, checkpoint, and retention choice.</p>
            {!preparedRestore && !restoreActivationResult && <button type="button" className="bhg-portable-recovery__button" onClick={() => void reviewRestoreOwnerAction()}
              disabled={restoreReviewBusy || restoreActivationBusy}>
              {restoreReviewBusy ? "Revalidating candidate and checkpoint…" : "Prepare exact restore owner review"}
            </button>}
            {restoreReviewError && <p className="bhg-portable-recovery__error" role="alert">{restoreReviewError}</p>}
            {preparedRestore && <>
              <dl>
                <div><dt>Candidate</dt><dd><code>{preparedRestore.review.candidate_id}</code> · {formatBytes(preparedRestore.review.candidate_size_bytes)}</dd></div>
                <div><dt>Candidate SHA-256</dt><dd><code>{preparedRestore.review.snapshot_sha256}</code></dd></div>
                <div><dt>Active vault to retain</dt><dd>{formatBytes(preparedRestore.review.prior_vault_size_bytes)} · <code>{preparedRestore.review.prior_vault_sha256}</code></dd></div>
                <div><dt>Freshness checkpoint</dt><dd>{preparedRestore.review.checkpoint_sequence} · <code>{preparedRestore.review.checkpoint_sha256}</code></dd></div>
                <div><dt>Retention choice</dt><dd>Keep displaced encrypted generation</dd></div>
                <div><dt>Owner action SHA-256</dt><dd><code>{preparedRestore.owner_approval.action_sha256}</code></dd></div>
                <div><dt>Challenge expires</dt><dd>{new Date(preparedRestore.owner_approval.expires_at).toLocaleTimeString()}</dd></div>
              </dl>
              <label className="bhg-portable-recovery__consent">
                <input type="checkbox" checked={restoreRetentionConfirmed} disabled={restoreActivationBusy || restoreReviewBusy}
                  onChange={(event) => setRestoreRetentionConfirmed(event.currentTarget.checked)} />
                <span>I approve this exact candidate and choose to retain the displaced encrypted vault.</span>
              </label>
              <button type="button" className="bhg-portable-recovery__button" onClick={() => void activateReviewedRestore()}
                disabled={!restoreRetentionConfirmed || restoreActivationBusy || restoreReviewBusy}>
                {restoreActivationBusy ? "Verifying owner and committing candidate exchange…" : "Authenticate and approve this exact restore"}
              </button>
            </>}
            {restoreActivationError && <p className="bhg-portable-recovery__error" role="alert">{restoreActivationError}</p>}
            {restorePendingReconciliation && <div className="bhg-portable-recovery__confirmation" aria-label="Restore transaction reconciliation">
              <p><strong>Restore response needs reconciliation</strong></p>
              <p>Transaction <code>{restorePendingReconciliation.transaction_id}</code> has not been retried. Read its durable status first.</p>
              <button type="button" className="bhg-portable-recovery__quiet" onClick={() => void checkRestoreTransaction()}
                disabled={restoreReconciliationBusy}>
                {restoreReconciliationBusy ? "Reading exact status…" : "Read exact restore status"}
              </button>
              {restoreReconciliationStatus && <p role="status">Current durable state: <code>{restoreReconciliationStatus.state}</code></p>}
              {restoreReconciliationStatus && ["authorization-pending-no-journal", "recovery-required"].includes(restoreReconciliationStatus.state) && <button type="button" className="bhg-portable-recovery__button"
                onClick={() => void resumeExactRestoreTransaction()} disabled={restoreReconciliationBusy}>
                {restoreReconciliationBusy ? "Reconciling exact transaction…" : "Continue this exact authorized transaction"}
              </button>}
              {restoreReconciliationStatus?.state === "approval-spent-no-journal" && <p className="bhg-portable-recovery__error" role="alert">This approval was spent before a transaction journal was recorded. Do not retry it. Investigate the active vault status and prepare a fresh review only after resolving this exact attempt.</p>}
            </div>}
            {restoreActivationResult && <p className="bhg-portable-recovery__notice" role="status">
              The exact candidate exchange transaction committed. BHG retained the displaced encrypted generation and requires a fresh export and key. External copies were not erased. Normal product opens remain unchanged while storage integration is still gated.
            </p>}
          </div>}
        </div>}
      </section>
    </section>
  );
}
