import { useEffect, useState } from "react";
import {
  familyDualAdultApprovalErrorMessage,
  familyDualAdultApprovalExpired,
  type FamilyDualAdultApproval,
  type FamilyDualAdultApprovalClient,
  type FamilyDualAdultApprovalReceipt,
  type FamilyDualAdultApprovalRequest,
  type FamilyDualAdultApprovalState,
} from "./family-dual-adult-approval-client";
import "./family-dual-adult-approval-screen.css";

type FamilyDualAdultApprovalScreenProps = {
  request: FamilyDualAdultApprovalRequest;
  client: FamilyDualAdultApprovalClient;
  initialApproval?: FamilyDualAdultApproval | null;
  initialReceipt?: FamilyDualAdultApprovalReceipt | null;
  now?: () => Date;
};

export function familyDualAdultScreenState(approval: FamilyDualAdultApproval, now = new Date()): FamilyDualAdultApprovalState {
  if ((approval.state === "pending" || approval.state === "approved") && familyDualAdultApprovalExpired(approval, now)) return "expired";
  return approval.state;
}

export function familyDualAdultParticipantStatus(approval: FamilyDualAdultApproval, participant: "requester" | "approver", now = new Date()): string {
  const state = familyDualAdultScreenState(approval, now);
  if (state === "pending") {
    return participant === "requester" ? "pending · requester consent recorded" : "pending · owner consent needed";
  }
  return state === "consumed" ? "approved · one-use receipt recorded" : state;
}

export function familyDualAdultReceiptMatches(approval: FamilyDualAdultApproval, receipt: FamilyDualAdultApprovalReceipt | null | undefined): boolean {
  return Boolean(receipt && receipt.approval_id === approval.id && receipt.requester_adult_id === approval.requester_adult_id &&
    receipt.approver_adult_id === approval.approver_adult_id && receipt.requester_device_id === approval.requester_device_id &&
    receipt.approver_device_id === approval.approver_device_id && receipt.operation_id === approval.operation_id &&
    receipt.item_id === approval.item_id && receipt.base_version === approval.base_version && receipt.action_sha256 === approval.action_sha256);
}

export function familyDualAdultApprovalSameExactAction(expected: FamilyDualAdultApproval, current: FamilyDualAdultApproval): boolean {
  return current.id === expected.id && current.requester_adult_id === expected.requester_adult_id &&
    current.approver_adult_id === expected.approver_adult_id && current.requester_device_id === expected.requester_device_id &&
    current.approver_device_id === expected.approver_device_id && current.requester_compartment_id === expected.requester_compartment_id &&
    current.approver_compartment_id === expected.approver_compartment_id && current.operation_id === expected.operation_id &&
    current.item_id === expected.item_id && current.base_version === expected.base_version &&
    current.expected_content_sha256 === expected.expected_content_sha256 && current.purpose === expected.purpose &&
    current.proposed_title === expected.proposed_title && current.proposed_body === expected.proposed_body &&
    current.action_sha256 === expected.action_sha256 && current.created_at === expected.created_at && current.expires_at === expected.expires_at;
}

export type FamilyDualAdultWriteRecovery<T> =
  | { kind: "completed"; value: T }
  | { kind: "reloaded"; cause: unknown; current: FamilyDualAdultApproval }
  | { kind: "blocked"; cause: unknown };

export async function familyDualAdultWriteWithReadback<T>(
  expected: FamilyDualAdultApproval,
  write: () => Promise<T>,
  read: () => Promise<FamilyDualAdultApproval>,
): Promise<FamilyDualAdultWriteRecovery<T>> {
  try {
    return { kind: "completed", value: await write() };
  } catch (cause) {
    try {
      const current = await read();
      if (familyDualAdultApprovalSameExactAction(expected, current)) return { kind: "reloaded", cause, current };
    } catch {
      // Missing readback leaves the challenge state unknown and must remain blocked.
    }
    return { kind: "blocked", cause };
  }
}

export function FamilyDualAdultApprovalScreen({ request, client, initialApproval = null, initialReceipt = null, now = () => new Date() }: FamilyDualAdultApprovalScreenProps) {
  const [approval, setApproval] = useState<FamilyDualAdultApproval | null>(initialApproval);
  const [receipt, setReceipt] = useState<FamilyDualAdultApprovalReceipt | null>(initialReceipt);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [reconciliationBlocked, setReconciliationBlocked] = useState(false);

  useEffect(() => {
    setApproval(initialApproval);
    setReceipt(initialReceipt);
    setConfirmed(false);
    setError("");
    setNotice("");
    setReconciliationBlocked(false);
  }, [initialApproval, initialReceipt]);

  const currentTime = now();
  const state = approval ? familyDualAdultScreenState(approval, currentTime) : null;
  const challengeActive = state === "pending" || state === "approved";
  const receiptIsExact = approval && familyDualAdultReceiptMatches(approval, receipt);
  const visibleReceipt = receiptIsExact ? receipt : null;

  async function run(action: string, operation: () => Promise<void>, recoverySession?: "requester" | "approver") {
    setBusy(action);
    setError("");
    setNotice("");
    try {
      if (recoverySession && approval) {
        const outcome = await familyDualAdultWriteWithReadback(
          approval,
          operation,
          () => client[recoverySession].read(approval.id),
        );
        if (outcome.kind === "completed") {
          setConfirmed(false);
          return;
        }
        setError(familyDualAdultApprovalErrorMessage(outcome.cause));
        setConfirmed(false);
        setReceipt(null);
        if (outcome.kind === "reloaded") {
          setApproval(outcome.current);
          setReconciliationBlocked(false);
          setNotice(`The ${action} response was uncertain. Reloaded the same exact challenge in the ${recoverySession} session; review its current state. No write was retried and no receipt was inferred.`);
        } else {
          setReconciliationBlocked(true);
          setNotice("The exact challenge state could not be confirmed after the request failed. All approval actions are blocked until its exact state can be reloaded.");
        }
        return;
      }
      await operation();
      setConfirmed(false);
    } catch (cause) {
      setError(familyDualAdultApprovalErrorMessage(cause));
      setConfirmed(false);
    } finally {
      setBusy("");
    }
  }

  function refreshFrom(session: "requester" | "approver") {
    if (!approval) return;
    void run("read", async () => {
      let current: FamilyDualAdultApproval;
      try {
        current = await client[session].read(approval.id);
      } catch (cause) {
        setReceipt(null);
        setReconciliationBlocked(true);
        throw cause;
      }
      if (!familyDualAdultApprovalSameExactAction(approval, current)) {
        setReceipt(null);
        setReconciliationBlocked(true);
        setNotice("The reloaded challenge changed its exact action or participant scope. This view remains blocked; start a new review from the current source.");
        return;
      }
      setApproval(current);
      setReconciliationBlocked(false);
      setNotice("Reloaded the current synthetic challenge. No action was retried.");
    });
  }

  function prepare() {
    void run("prepare", async () => {
      const next = await client.requester.prepare(request, true);
      setApproval(next);
      setReceipt(null);
      setReconciliationBlocked(false);
      setNotice("Prepared one exact synthetic challenge. The item owner must approve it in the separately injected approver session.");
    });
  }

  function approve() {
    if (!approval) return;
    if (reconciliationBlocked) return;
    void run("approve", async () => {
      const next = await client.approver.approve(approval.id, approval.approver_device_id, approval.action_sha256, true);
      setApproval(next);
      setNotice("The exact challenge has owner consent. No item or provider write occurred.");
    }, "approver");
  }

  function cancel(session: "requester" | "approver") {
    if (!approval) return;
    const deviceID = session === "requester" ? approval.requester_device_id : approval.approver_device_id;
    if (reconciliationBlocked) return;
    void run(`cancel-${session}`, async () => {
      const next = await client[session].cancel(approval.id, deviceID, approval.action_sha256, true);
      setApproval(next);
      setNotice("The challenge was cancelled. Its exact action cannot be approved or consumed.");
    }, session);
  }

  function revoke(session: "requester" | "approver") {
    if (!approval) return;
    const consent = session === "requester" ? approval.requester_consent : approval.approver_consent;
    const deviceID = session === "requester" ? approval.requester_device_id : approval.approver_device_id;
    if (!consent) return;
    if (reconciliationBlocked) return;
    void run(`revoke-${session}`, async () => {
      const next = await client[session].revokeConsent(approval.id, deviceID, consent.id, true);
      setApproval(next);
      setNotice("The participant consent and challenge are revoked. Future use is denied.");
    }, session);
  }

  function consume() {
    if (!approval) return;
    if (reconciliationBlocked) return;
    void run("consume", async () => {
      const next = await client.requester.consume(approval.id, approval.requester_device_id, approval.action_sha256, true);
      setReceipt(next);
      setApproval({ ...approval, state: "consumed", consumed_at: next.consumed_at });
      setNotice("The one-use synthetic receipt is recorded. This screen did not modify the Passport item or call a provider.");
    }, "requester");
  }

  return <section className="family-dual-adult-approval" aria-label="Synthetic dual-adult approval rehearsal">
    <header className="family-dual-adult-approval__header">
      <div>
        <span className="family-dual-adult-approval__eyebrow">F22 · SYNTHETIC CONTRACT PREVIEW</span>
        <h2>Dual-adult action consent</h2>
        <p>This screen rehearses two distinct synthetic participants and their exact consents. It does not authenticate people, prove device possession, persist across restart, change an item, or call a provider.</p>
      </div>
      <aside className="family-dual-adult-approval__boundary" aria-label="Qualification boundary">
        <strong>Synthetic · non-durable</strong>
        <span>The injected requester and approver clients must be separately session-bound by the host. This component makes no identity claim.</span>
      </aside>
    </header>

    <section className="family-dual-adult-approval__action" aria-label="Exact proposed action">
      <h3>Exact action and consent scope</h3>
      <dl>
        <div><dt>Requested by device record</dt><dd><code>{request.requester_device_id}</code></dd></div>
        <div><dt>Item owner adult ID</dt><dd><code>{request.approver_adult_id}</code> <span>synthetic and unverified</span></dd></div>
        <div><dt>Owner device record</dt><dd><code>{request.approver_device_id}</code></dd></div>
        <div><dt>Item compartment / source</dt><dd><code>{request.item_compartment_id} · {request.item_id}</code></dd></div>
        <div><dt>Base version and content digest</dt><dd><code>v{request.base_version} · {request.expected_content_sha256}</code></dd></div>
        <div><dt>Purpose</dt><dd>{request.purpose}</dd></div>
        <div><dt>Proposed title</dt><dd>{request.proposed_title}</dd></div>
        <div><dt>Proposed wording</dt><dd className="family-dual-adult-approval__wording">{request.proposed_body}</dd></div>
        {approval && <div><dt>Exact action digest</dt><dd><code>{approval.action_sha256}</code></dd></div>}
      </dl>
      {!approval && <>
        <label className="family-dual-adult-approval__confirm"><input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} disabled={busy !== ""} /> I reviewed this exact synthetic action, purpose, item version, and both device record IDs.</label>
        <button type="button" disabled={!confirmed || busy !== ""} onClick={prepare}>Prepare exact challenge</button>
      </>}
    </section>

    {approval && <section className="family-dual-adult-approval__challenge" aria-label="Challenge state and participants">
      <div className="family-dual-adult-approval__title"><h3>Challenge <code>{approval.id}</code></h3><strong className={`is-${state}`}>{state}</strong></div>
      {reconciliationBlocked && <p role="alert" className="family-dual-adult-approval__error">The last response could not be bound to this exact challenge. Review is blocked until the same action scope can be confirmed.</p>}
      <div className="family-dual-adult-approval__participants">
        <article aria-label="Requester participant">
          <h4>Requester participant</h4>
          <dl>
            <div><dt>Adult ID</dt><dd><code>{approval.requester_adult_id}</code></dd></div>
            <div><dt>Device record</dt><dd><code>{approval.requester_device_id}</code></dd></div>
            <div><dt>Compartment</dt><dd><code>{approval.requester_compartment_id}</code></dd></div>
            <div><dt>Participant state</dt><dd><strong>{familyDualAdultParticipantStatus(approval, "requester", currentTime)}</strong></dd></div>
            <div><dt>Consent</dt><dd>{approval.requester_consent.state} · <code>{approval.requester_consent.id}</code></dd></div>
          </dl>
        </article>
        <article aria-label="Approver participant">
          <h4>Item owner / approver participant</h4>
          <dl>
            <div><dt>Adult ID</dt><dd><code>{approval.approver_adult_id}</code></dd></div>
            <div><dt>Device record</dt><dd><code>{approval.approver_device_id}</code></dd></div>
            <div><dt>Compartment</dt><dd><code>{approval.approver_compartment_id}</code></dd></div>
            <div><dt>Participant state</dt><dd><strong>{familyDualAdultParticipantStatus(approval, "approver", currentTime)}</strong></dd></div>
            <div><dt>Consent</dt><dd>{approval.approver_consent ? `${approval.approver_consent.state} · ${approval.approver_consent.id}` : "pending owner consent"}</dd></div>
          </dl>
        </article>
      </div>
      <dl className="family-dual-adult-approval__metadata">
        <div><dt>Operation / item version</dt><dd><code>{approval.operation_id} · {approval.item_id} · base v{approval.base_version}</code></dd></div>
        <div><dt>Purpose</dt><dd>{approval.purpose}</dd></div>
        <div><dt>Exact action digest</dt><dd><code>{approval.action_sha256}</code></dd></div>
        <div><dt>Expires</dt><dd><time dateTime={approval.expires_at}>{approval.expires_at}</time></dd></div>
      </dl>
      {state === "pending" && <p className="family-dual-adult-approval__notice">The requester consent is bound to the exact action. Owner consent is still required in the separate injected approver session.</p>}
      {state === "expired" && <p role="alert" className="family-dual-adult-approval__error">This challenge expired. No approval or receipt can be created.</p>}
      {state === "cancelled" && <p role="status" className="family-dual-adult-approval__notice">This challenge was cancelled and cannot be reused.</p>}
      {state === "revoked" && <p role="alert" className="family-dual-adult-approval__error">A participant revoked consent. Further approval or consumption is denied.</p>}
      {state === "consumed" && !visibleReceipt && <p role="status" className="family-dual-adult-approval__notice">This challenge was consumed. No receipt is available in this view; replay is denied.</p>}

      <label className="family-dual-adult-approval__confirm"><input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} disabled={busy !== "" || !challengeActive || reconciliationBlocked} /> I reviewed the displayed purpose and exact action digest before this next step.</label>
      <div className="family-dual-adult-approval__controls">
        {state === "pending" && <button type="button" disabled={!confirmed || busy !== "" || reconciliationBlocked} onClick={approve}>Approve in owner session</button>}
        {challengeActive && <button type="button" className="is-danger" disabled={!confirmed || busy !== "" || reconciliationBlocked} onClick={() => cancel("requester")}>Cancel in requester session</button>}
        {challengeActive && <button type="button" className="is-danger" disabled={!confirmed || busy !== "" || reconciliationBlocked} onClick={() => cancel("approver")}>Cancel in owner session</button>}
        {challengeActive && approval.requester_consent.state === "confirmed" && <button type="button" className="is-danger" disabled={!confirmed || busy !== "" || reconciliationBlocked} onClick={() => revoke("requester")}>Revoke requester consent</button>}
        {challengeActive && approval.approver_consent?.state === "confirmed" && <button type="button" className="is-danger" disabled={!confirmed || busy !== "" || reconciliationBlocked} onClick={() => revoke("approver")}>Revoke owner consent</button>}
        {state === "approved" && !visibleReceipt && <button type="button" disabled={!confirmed || busy !== "" || reconciliationBlocked} onClick={consume}>Consume one-use rehearsal receipt</button>}
        <button type="button" disabled={busy !== ""} onClick={() => refreshFrom("requester")}>Reload in requester session</button>
        <button type="button" disabled={busy !== ""} onClick={() => refreshFrom("approver")}>Reload in owner session</button>
      </div>
      {visibleReceipt && <section className="family-dual-adult-approval__receipt" aria-label="One-use approval receipt">
        <h4>One-use synthetic receipt</h4>
        <p>This receipt confirms only the challenge metadata. It does not prove a Passport change or provider action.</p>
        <dl>
          <div><dt>Receipt challenge</dt><dd><code>{visibleReceipt.approval_id}</code></dd></div>
          <div><dt>Operation / item</dt><dd><code>{visibleReceipt.operation_id} · {visibleReceipt.item_id} · base v{visibleReceipt.base_version}</code></dd></div>
          <div><dt>Action digest</dt><dd><code>{visibleReceipt.action_sha256}</code></dd></div>
          <div><dt>Consumed at</dt><dd><time dateTime={visibleReceipt.consumed_at}>{visibleReceipt.consumed_at}</time></dd></div>
        </dl>
      </section>}
    </section>}

    {busy && <p role="status" className="family-dual-adult-approval__notice">Waiting for the injected {busy} client…</p>}
    {notice && <p role="status" className="family-dual-adult-approval__notice">{notice}</p>}
    {error && <p role="alert" className="family-dual-adult-approval__error">{error}</p>}
  </section>;
}
