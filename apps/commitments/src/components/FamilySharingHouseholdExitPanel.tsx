import { useEffect, useRef, useState } from "react";
import type { ChangeEvent } from "react";
import "./family-sharing-household-exit-panel.css";

type UnknownRecord = Record<string, unknown>;

export type FamilySharingHouseholdExitImpact = {
  adult_id: string;
  compartment_id: string;
  revision: number;
  pending_invitations: number;
  active_grants: number;
  expired_grants_closed: number;
  active_devices: number;
  live_device_actions: number;
  expired_device_actions: number;
  completed_device_actions: number;
  private_items_preserved: number;
  recipient_copies: "recipient_copies_may_remain_outside_bhg_control";
  deletion_status: "no_copy_deletion_performed";
  secure_erasure_status: "not_claimed";
};

export type FamilySharingHouseholdExitReceipt = {
  adult_id: string;
  compartment_id: string;
  state: "exited";
  reviewed_revision: number;
  revision: number;
  exited_at: string;
  pending_invitations_cancelled: number;
  active_grants_revoked: number;
  expired_grants_closed: number;
  devices_revoked: number;
  device_actions_revoked: number;
  expired_device_actions: number;
  completed_device_actions_retained: number;
  private_items_preserved: number;
  recipient_copies: "recipient_copies_may_remain_outside_bhg_control";
  deletion_status: "no_copy_deletion_performed";
  secure_erasure_status: "not_claimed";
};

/**
 * The owner-session adapter derives the current adult from authenticated
 * service context. No route or identity provider is invented by this panel.
 */
export type FamilySharingHouseholdExitClient = {
  readImpact: () => Promise<unknown>;
  readReceipt: () => Promise<unknown | null>;
  exit: (request: { reviewed_revision: number; confirmed: true }) => Promise<unknown>;
};

export type FamilySharingHouseholdExitAssessment = {
  state: "reviewable" | "blocked";
  impact: FamilySharingHouseholdExitImpact | null;
  reviewKey: string | null;
  blockers: string[];
};

export type FamilySharingHouseholdExitRevalidation = {
  state: "current" | "changed" | "blocked";
  assessment: FamilySharingHouseholdExitAssessment;
  message: string;
};

function record(value: unknown): UnknownRecord | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as UnknownRecord
    : null;
}

function syntheticAdult(value: unknown): value is string {
  return typeof value === "string" && /^adult-synth-[a-zA-Z0-9_-]{1,80}$/.test(value);
}

function compartment(value: unknown): value is string {
  return typeof value === "string" && /^fcomp_[a-f0-9]{32}$/.test(value);
}

function nonNegativeInteger(value: unknown, maximum: number): value is number {
  return Number.isSafeInteger(value) && Number(value) >= 0 && Number(value) <= maximum;
}

function parseImpact(value: unknown): FamilySharingHouseholdExitImpact | null {
  const candidate = record(value);
  if (!candidate || !syntheticAdult(candidate.adult_id) || !compartment(candidate.compartment_id) ||
    !Number.isSafeInteger(candidate.revision) || Number(candidate.revision) < 1 ||
    !nonNegativeInteger(candidate.pending_invitations, 500) || !nonNegativeInteger(candidate.active_grants, 500) ||
    !nonNegativeInteger(candidate.expired_grants_closed, 500) || !nonNegativeInteger(candidate.active_devices, 8) ||
    !nonNegativeInteger(candidate.live_device_actions, 256) || !nonNegativeInteger(candidate.expired_device_actions, 256) ||
    !nonNegativeInteger(candidate.completed_device_actions, 256) || !nonNegativeInteger(candidate.private_items_preserved, 100) ||
    candidate.recipient_copies !== "recipient_copies_may_remain_outside_bhg_control" ||
    candidate.deletion_status !== "no_copy_deletion_performed" || candidate.secure_erasure_status !== "not_claimed") return null;
  return {
    adult_id: candidate.adult_id,
    compartment_id: candidate.compartment_id,
    revision: Number(candidate.revision),
    pending_invitations: Number(candidate.pending_invitations),
    active_grants: Number(candidate.active_grants),
    expired_grants_closed: Number(candidate.expired_grants_closed),
    active_devices: Number(candidate.active_devices),
    live_device_actions: Number(candidate.live_device_actions),
    expired_device_actions: Number(candidate.expired_device_actions),
    completed_device_actions: Number(candidate.completed_device_actions),
    private_items_preserved: Number(candidate.private_items_preserved),
    recipient_copies: "recipient_copies_may_remain_outside_bhg_control",
    deletion_status: "no_copy_deletion_performed",
    secure_erasure_status: "not_claimed",
  };
}

function impactKey(impact: FamilySharingHouseholdExitImpact): string {
  return JSON.stringify([
    impact.adult_id,
    impact.compartment_id,
    impact.revision,
    impact.pending_invitations,
    impact.active_grants,
    impact.expired_grants_closed,
    impact.active_devices,
    impact.live_device_actions,
    impact.expired_device_actions,
    impact.completed_device_actions,
    impact.private_items_preserved,
    impact.recipient_copies,
    impact.deletion_status,
    impact.secure_erasure_status,
  ]);
}

export function assessFamilySharingHouseholdExit(value: unknown): FamilySharingHouseholdExitAssessment {
  const impact = parseImpact(value);
  if (!impact) {
    return {
      state: "blocked",
      impact: null,
      reviewKey: null,
      blockers: ["The current owner, compartment, revision, or exit-impact response is missing or malformed. Refresh before continuing."],
    };
  }
  return { state: "reviewable", impact, reviewKey: impactKey(impact), blockers: [] };
}

/** Rechecks the exact adult, compartment, revision, and impact immediately before exit. */
export async function revalidateFamilySharingHouseholdExitReview(
  client: FamilySharingHouseholdExitClient,
  reviewed: FamilySharingHouseholdExitAssessment,
): Promise<FamilySharingHouseholdExitRevalidation> {
  if (reviewed.state !== "reviewable" || !reviewed.impact || !reviewed.reviewKey ||
    reviewed.reviewKey !== impactKey(reviewed.impact)) {
    return {
      state: "blocked",
      assessment: assessFamilySharingHouseholdExit(null),
      message: "The saved exit review is incomplete or changed. Refresh and review the current impact; no exit request was sent.",
    };
  }

  let rawCurrent: unknown;
  try {
    rawCurrent = await client.readImpact();
  } catch {
    return {
      state: "blocked",
      assessment: assessFamilySharingHouseholdExit(null),
      message: "The current owner and compartment impact could not be re-read. Refresh before deciding; no exit request was sent.",
    };
  }

  const current = assessFamilySharingHouseholdExit(rawCurrent);
  if (current.state !== "reviewable" || !current.reviewKey) {
    return {
      state: "blocked",
      assessment: current,
      message: "The current owner, compartment, or exit impact is unavailable. Refresh before deciding; no exit request was sent.",
    };
  }
  if (current.reviewKey !== reviewed.reviewKey) {
    return {
      state: "changed",
      assessment: current,
      message: "The adult, compartment, revision, or revocation impact changed after review. Review the current exact impact and confirm again; no exit request was sent.",
    };
  }
  return { state: "current", assessment: current, message: "The exact reviewed household impact is still current." };
}

function parseReceipt(value: unknown): FamilySharingHouseholdExitReceipt | null {
  const candidate = record(value);
  if (!candidate || candidate.state !== "exited" || !syntheticAdult(candidate.adult_id) || !compartment(candidate.compartment_id) ||
    !Number.isSafeInteger(candidate.reviewed_revision) || Number(candidate.reviewed_revision) < 1 ||
    !Number.isSafeInteger(candidate.revision) || Number(candidate.revision) <= Number(candidate.reviewed_revision) ||
    typeof candidate.exited_at !== "string" || !Number.isFinite(Date.parse(candidate.exited_at)) ||
    !nonNegativeInteger(candidate.pending_invitations_cancelled, 500) || !nonNegativeInteger(candidate.active_grants_revoked, 500) ||
    !nonNegativeInteger(candidate.expired_grants_closed, 500) || !nonNegativeInteger(candidate.devices_revoked, 8) ||
    !nonNegativeInteger(candidate.device_actions_revoked, 256) || !nonNegativeInteger(candidate.expired_device_actions, 256) ||
    !nonNegativeInteger(candidate.completed_device_actions_retained, 256) || !nonNegativeInteger(candidate.private_items_preserved, 100) ||
    candidate.recipient_copies !== "recipient_copies_may_remain_outside_bhg_control" ||
    candidate.deletion_status !== "no_copy_deletion_performed" || candidate.secure_erasure_status !== "not_claimed") return null;
  return {
    adult_id: candidate.adult_id,
    compartment_id: candidate.compartment_id,
    state: "exited",
    reviewed_revision: Number(candidate.reviewed_revision),
    revision: Number(candidate.revision),
    exited_at: candidate.exited_at,
    pending_invitations_cancelled: Number(candidate.pending_invitations_cancelled),
    active_grants_revoked: Number(candidate.active_grants_revoked),
    expired_grants_closed: Number(candidate.expired_grants_closed),
    devices_revoked: Number(candidate.devices_revoked),
    device_actions_revoked: Number(candidate.device_actions_revoked),
    expired_device_actions: Number(candidate.expired_device_actions),
    completed_device_actions_retained: Number(candidate.completed_device_actions_retained),
    private_items_preserved: Number(candidate.private_items_preserved),
    recipient_copies: "recipient_copies_may_remain_outside_bhg_control",
    deletion_status: "no_copy_deletion_performed",
    secure_erasure_status: "not_claimed",
  };
}

function receiptMatchesImpact(
  receipt: FamilySharingHouseholdExitReceipt | null,
  impact: FamilySharingHouseholdExitImpact,
): receipt is FamilySharingHouseholdExitReceipt {
  return Boolean(receipt && receipt.adult_id === impact.adult_id && receipt.compartment_id === impact.compartment_id &&
    receipt.reviewed_revision === impact.revision && receipt.pending_invitations_cancelled === impact.pending_invitations &&
    receipt.active_grants_revoked === impact.active_grants && receipt.expired_grants_closed === impact.expired_grants_closed &&
    receipt.devices_revoked === impact.active_devices && receipt.device_actions_revoked === impact.live_device_actions &&
    receipt.expired_device_actions === impact.expired_device_actions && receipt.completed_device_actions_retained === impact.completed_device_actions &&
    receipt.private_items_preserved === impact.private_items_preserved && receipt.recipient_copies === impact.recipient_copies &&
    receipt.deletion_status === impact.deletion_status && receipt.secure_erasure_status === impact.secure_erasure_status);
}

/** Executes only after a checked exact preview and verifies separate receipt readback. */
export async function confirmFamilySharingHouseholdExit(
  client: FamilySharingHouseholdExitClient,
  assessment: FamilySharingHouseholdExitAssessment,
  confirmed: boolean,
): Promise<FamilySharingHouseholdExitReceipt | null> {
  if (!confirmed || assessment.state !== "reviewable" || !assessment.impact || !assessment.reviewKey) return null;
  const impact = assessment.impact;
  let response: FamilySharingHouseholdExitReceipt | null = null;
  let writeResponseUnknown = false;
  try {
    response = parseReceipt(await client.exit({ reviewed_revision: impact.revision, confirmed: true }));
  } catch {
    // The exit may have committed before its response was lost. Reconcile once
    // through the owner receipt endpoint; never resubmit the exit request here.
    writeResponseUnknown = true;
  }
  let rawReadback: unknown;
  try {
    rawReadback = await client.readReceipt();
  } catch {
    throw new Error("Exit outcome is unknown: a fresh owner receipt could not be read. No second exit was sent; refresh current state before deciding.");
  }
  const readback = parseReceipt(rawReadback);
  if (writeResponseUnknown) {
    if (receiptMatchesImpact(readback, impact)) return readback;
    throw new Error("Exit outcome is unverified: a fresh owner receipt did not match the reviewed exit. No second exit was sent; refresh current state before deciding.");
  }
  if (!receiptMatchesImpact(response, impact) || !receiptMatchesImpact(readback, impact) ||
    !response || !readback || JSON.stringify(response) !== JSON.stringify(readback)) {
    throw new Error("Exit outcome is unverified: current receipt readback did not match the reviewed exit impact.");
  }
  return readback;
}

export function FamilySharingHouseholdExitImpactCard({ assessment, confirmed, busy, onConfirm, onExit }: {
  assessment: FamilySharingHouseholdExitAssessment;
  confirmed: boolean;
  busy: boolean;
  onConfirm: (checked: boolean) => void;
  onExit: () => void;
}) {
  const impact = assessment.impact;
  if (!impact || assessment.state !== "reviewable") return <article className="family-household-exit__card is-blocked">
    <h3>Household exit is blocked</h3>
    {assessment.blockers.map((blocker) => <p role="alert" key={blocker}>{blocker}</p>)}
  </article>;
  return <article className="family-household-exit__card">
    <p className="family-household-exit__eyebrow">Synthetic adult exit review</p>
    <h3>Review this adult's household exit</h3>
    <p>Exiting ends this adult's pending shares, active exact-item grants, and synthetic device actions. The private compartment remains available to its owner.</p>
    <dl>
      <div><dt>Adult</dt><dd>{impact.adult_id}</dd></div>
      <div><dt>Private compartment</dt><dd>{impact.compartment_id}</dd></div>
      <div><dt>Reviewed revision</dt><dd>{impact.revision}</dd></div>
      <div><dt>Pending invitations to cancel</dt><dd>{impact.pending_invitations}</dd></div>
      <div><dt>Active grants to revoke</dt><dd>{impact.active_grants}</dd></div>
      <div><dt>Expired grants to close</dt><dd>{impact.expired_grants_closed}</dd></div>
      <div><dt>Active synthetic devices to revoke</dt><dd>{impact.active_devices}</dd></div>
      <div><dt>Live device actions to revoke</dt><dd>{impact.live_device_actions}</dd></div>
      <div><dt>Expired device actions</dt><dd>{impact.expired_device_actions}</dd></div>
      <div><dt>Completed actions retained</dt><dd>{impact.completed_device_actions}</dd></div>
      <div><dt>Private items preserved</dt><dd>{impact.private_items_preserved}</dd></div>
    </dl>
    <section aria-label="Recipient copy status" className="family-household-exit__copy-status">
      <h4>Recipient copy status</h4>
      <p>Exiting blocks future BHG reads only. A copy already returned may remain outside BHG's control. The recipient can separately clear a copy retained in their BHG panel and record a local-copy acknowledgement. That acknowledgement reports only the panel action; it does not remove other copies. Secure erasure is not claimed.</p>
    </section>
    <label className="family-household-exit__confirm">
      <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event: ChangeEvent<HTMLInputElement>) => onConfirm(event.target.checked)} />
      <span>I reviewed the exact adult, private compartment, revision, sharing/device impact, and copy/deletion limits.</span>
    </label>
    <button type="button" disabled={!confirmed || busy} onClick={onExit}>{busy ? "Recording exit..." : "Confirm this adult's exit"}</button>
    <p className="family-household-exit__boundary">Synthetic service state only. This adult-exit rehearsal does not define custody, guardian, or child-account policy and does not prove real identity, device pairing, durable storage, or secure erasure.</p>
  </article>;
}

export function FamilySharingHouseholdExitReceiptCard({ receipt }: { receipt: FamilySharingHouseholdExitReceipt }) {
  return <article className="family-household-exit__card is-exited" aria-label="Household exit receipt">
    <p className="family-household-exit__eyebrow">Synthetic exit receipt</p>
    <h3>Adult exit recorded</h3>
    <dl>
      <div><dt>Adult</dt><dd>{receipt.adult_id}</dd></div>
      <div><dt>Private compartment retained</dt><dd>{receipt.compartment_id}</dd></div>
      <div><dt>Invitations cancelled</dt><dd>{receipt.pending_invitations_cancelled}</dd></div>
      <div><dt>Active grants revoked</dt><dd>{receipt.active_grants_revoked}</dd></div>
      <div><dt>Devices revoked</dt><dd>{receipt.devices_revoked}</dd></div>
      <div><dt>Live device actions revoked</dt><dd>{receipt.device_actions_revoked}</dd></div>
      <div><dt>Private items preserved</dt><dd>{receipt.private_items_preserved}</dd></div>
      <div><dt>Exit revision</dt><dd>{receipt.revision}</dd></div>
    </dl>
    <p role="status">Future BHG reads are blocked by the revoked grants. Previously returned recipient copies may remain. This exit receipt includes no copy-clear acknowledgement. A separate recipient acknowledgement can report clearing a local BHG panel copy; it cannot verify removal elsewhere. No remote copy deletion occurred; secure erasure is not claimed.</p>
    <p className="family-household-exit__boundary">Adult exit only. Custody and guardian policy remain separate and unimplemented here.</p>
  </article>;
}

export function FamilySharingHouseholdExitPanel({ client }: { client: FamilySharingHouseholdExitClient }) {
  const [assessment, setAssessment] = useState<FamilySharingHouseholdExitAssessment | null>(null);
  const [receipt, setReceipt] = useState<FamilySharingHouseholdExitReceipt | null>(null);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const requestSequence = useRef(0);

  async function refresh() {
    const requestID = ++requestSequence.current;
    setBusy(true);
    setError("");
    setConfirmed(false);
    setReceipt(null);
    setAssessment(null);
    try {
      const existingRaw = await client.readReceipt();
      if (requestID !== requestSequence.current) return;
      if (existingRaw !== null) {
        const existing = parseReceipt(existingRaw);
        if (!existing) throw new Error("The stored household-exit receipt is malformed; current status is unknown.");
        setReceipt(existing);
        return;
      }
      const current = assessFamilySharingHouseholdExit(await client.readImpact());
      if (requestID === requestSequence.current) setAssessment(current);
    } catch (cause) {
      if (requestID === requestSequence.current) {
        setAssessment(assessFamilySharingHouseholdExit(null));
        setError(cause instanceof Error ? cause.message : "The current household state is unavailable.");
      }
    } finally {
      if (requestID === requestSequence.current) setBusy(false);
    }
  }

  useEffect(() => {
    void refresh();
    return () => { requestSequence.current += 1; };
  }, [client]);

  async function confirmExit() {
    if (!assessment || !confirmed) return;
    setBusy(true);
    setError("");
    try {
      const revalidation = await revalidateFamilySharingHouseholdExitReview(client, assessment);
      if (revalidation.state !== "current") {
        setAssessment(revalidation.assessment);
        setConfirmed(false);
        setReceipt(null);
        setError(revalidation.message);
        return;
      }
      const result = await confirmFamilySharingHouseholdExit(client, revalidation.assessment, confirmed);
      if (result) setReceipt(result);
    } catch (cause) {
      setAssessment(assessFamilySharingHouseholdExit(null));
      setReceipt(null);
      setError(cause instanceof Error ? cause.message : "Exit could not be verified. Refresh the current overview.");
      setConfirmed(false);
    } finally {
      setBusy(false);
    }
  }

  return <section className="family-household-exit" aria-label="Synthetic family household exit">
    <header>
      <p className="family-household-exit__eyebrow">Synthetic household controls</p>
      <h2>Review an adult's household exit</h2>
      <p>This flow is owner-confirmed and uses the current exact household revision. It does not delete private items or recipient-side copies.</p>
    </header>
    {busy && !assessment && !receipt && <p role="status">Loading the current household state...</p>}
    {error && <p className="family-household-exit__error" role="alert">{error}</p>}
    {receipt && <FamilySharingHouseholdExitReceiptCard receipt={receipt} />}
    {!receipt && assessment && <FamilySharingHouseholdExitImpactCard assessment={assessment} confirmed={confirmed} busy={busy} onConfirm={setConfirmed} onExit={() => void confirmExit()} />}
    {!receipt && assessment && <button type="button" className="family-household-exit__refresh" onClick={() => void refresh()} disabled={busy}>Refresh current exit impact</button>}
    <p className="family-household-exit__policy">Adult exit semantics only. Guardian, custody, and child-account rules require a separate policy and review.</p>
  </section>;
}
