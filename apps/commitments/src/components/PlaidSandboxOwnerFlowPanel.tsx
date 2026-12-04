import { useState } from "react";
import { isPlaidItemID } from "../../../shared/plaid-item-id";
import { getOwnerWebAuthnCredential, serializeOwnerWebAuthnCredential } from "../ownerWebAuthn";
import "./plaid-sandbox-owner-flow.css";

type PlaidItem = {
  item_id: string;
  token_generation: number;
  sync_revision: number;
  page_count: number;
  last_synced_at?: string;
};

type PlaidTransaction = {
  date: string;
  name: string;
  merchant_name?: string;
  amount: string;
  currency_code: string;
  pending: boolean;
  authorized_date?: string;
};

type PlaidTransactionsResponse = {
  item_id: string;
  sync_revision: number;
  transactions: PlaidTransaction[];
};

type PlaidLinkHandler = { open: () => void; exit?: () => void };
type PlaidLinkAPI = {
  create: (options: {
    token: string;
    onSuccess: (publicToken: string) => void;
    onExit: (error?: { error_message?: string } | null) => void;
  }) => PlaidLinkHandler;
};

type PlaidCredentialOwnerActionOptions = {
  ceremony_id: string;
  action: { action_id: string; operation: string; policy_id: string; policy_version: number };
  options: { publicKey: { challenge: string; allowCredentials?: Array<{ id: string; type: "public-key"; transports?: AuthenticatorTransport[] }> } };
  expires_at: string;
};

declare global {
  interface Window {
    Plaid?: PlaidLinkAPI;
  }
}

let plaidLinkLoad: Promise<PlaidLinkAPI> | undefined;

function loadPlaidLink(): Promise<PlaidLinkAPI> {
  if (window.Plaid) return Promise.resolve(window.Plaid);
  if (plaidLinkLoad) return plaidLinkLoad;
  const loading = new Promise<PlaidLinkAPI>((resolve, reject) => {
    const script = document.createElement("script");
    script.src = "https://cdn.plaid.com/link/v2/stable/link-initialize.js";
    script.async = true;
    script.referrerPolicy = "no-referrer";
    script.onload = () => {
      if (window.Plaid) resolve(window.Plaid);
      else reject(new Error("Plaid Link loaded without its browser API."));
    };
    script.onerror = () => reject(new Error("Plaid Link could not be loaded from Plaid's CDN."));
    document.head.append(script);
  }).catch((error: unknown) => {
    plaidLinkLoad = undefined;
    throw error;
  });
  plaidLinkLoad = loading;
  return loading;
}

function isItem(value: unknown): value is PlaidItem {
  if (!value || typeof value !== "object") return false;
  const item = value as Partial<PlaidItem>;
  return isPlaidItemID(item.item_id) &&
    Number.isSafeInteger(item.token_generation) && (item.token_generation ?? 0) > 0 &&
    Number.isSafeInteger(item.sync_revision) && (item.sync_revision ?? -1) >= 0 &&
    Number.isInteger(item.page_count) && (item.page_count ?? -1) >= 0 && (item.page_count ?? 21) <= 20 &&
    (item.last_synced_at === undefined || typeof item.last_synced_at === "string");
}

function isTransactionsResponse(value: unknown, expectedItemID: string): value is PlaidTransactionsResponse {
  if (!value || typeof value !== "object") return false;
  const response = value as Partial<PlaidTransactionsResponse>;
  return response.item_id === expectedItemID && Number.isSafeInteger(response.sync_revision) &&
    Array.isArray(response.transactions) && response.transactions.length <= 10_000 &&
    response.transactions.every((transaction) => !!transaction && typeof transaction === "object" &&
      typeof transaction.date === "string" && typeof transaction.name === "string" &&
      typeof transaction.amount === "string" && /^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/.test(transaction.amount) &&
      typeof transaction.currency_code === "string" && /^[A-Z]{3}$/.test(transaction.currency_code) &&
      typeof transaction.pending === "boolean" &&
      (transaction.merchant_name === undefined || typeof transaction.merchant_name === "string") &&
      (transaction.authorized_date === undefined || typeof transaction.authorized_date === "string"));
}

async function readJSON<T>(response: Response): Promise<T> {
  const value = await response.json() as unknown;
  if (!response.ok) {
    const message = value && typeof value === "object" && "error" in value && typeof value.error === "string"
      ? value.error
      : "The protected Plaid request could not be completed.";
    throw new Error(message);
  }
  return value as T;
}

function formatMoney(amount: string, currency: string): string {
  const numericAmount = Number(amount);
  if (!Number.isFinite(numericAmount)) return `${amount} ${currency}`;
  try {
    return new Intl.NumberFormat(undefined, { style: "currency", currency }).format(numericAmount);
  } catch {
    return `${amount} ${currency}`;
  }
}

function decodeBase64URL(value: string): ArrayBuffer {
  const base64 = value.replaceAll("-", "+").replaceAll("_", "/");
  const binary = window.atob(base64 + "=".repeat((4 - (base64.length % 4)) % 4));
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return bytes.buffer;
}

function prepareOwnerRequestOptions(value: PlaidCredentialOwnerActionOptions["options"]["publicKey"]): PublicKeyCredentialRequestOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    allowCredentials: value.allowCredentials?.map((credential) => ({
      ...credential,
      id: decodeBase64URL(credential.id),
    })),
  };
}

function encodeCredentialField(value: string): string {
  const bytes = new TextEncoder().encode(value);
  let binary = "";
  for (let index = 0; index < bytes.length; index += 1) binary += String.fromCharCode(bytes[index]);
  const encoded = window.btoa(binary);
  bytes.fill(0);
  binary = "";
  return encoded;
}

export function PlaidSandboxOwnerFlowPanel({ fetcher = fetch }: { fetcher?: typeof fetch }) {
  const [items, setItems] = useState<PlaidItem[]>([]);
  const [selectedItemID, setSelectedItemID] = useState("");
  const [transactions, setTransactions] = useState<PlaidTransaction[]>([]);
  const [loading, setLoading] = useState(false);
  const [savedConnectionsRead, setSavedConnectionsRead] = useState(false);
  const [message, setMessage] = useState("");
  const [confirmForgetItemID, setConfirmForgetItemID] = useState("");
  const [credentialStatus, setCredentialStatus] = useState<boolean | null>(null);
  const [credentialSlotError, setCredentialSlotError] = useState("");
  const [credentialSlotBusy, setCredentialSlotBusy] = useState(false);
  const [credentialClientID, setCredentialClientID] = useState("");
  const [credentialSecret, setCredentialSecret] = useState("");
  const [credentialSaveConfirmed, setCredentialSaveConfirmed] = useState(false);
  const [credentialSaveOptions, setCredentialSaveOptions] = useState<PlaidCredentialOwnerActionOptions | null>(null);
  const [credentialDeleteConfirmed, setCredentialDeleteConfirmed] = useState(false);
  const [credentialDeleteOptions, setCredentialDeleteOptions] = useState<PlaidCredentialOwnerActionOptions | null>(null);

  function clearCredentialInputs() {
    setCredentialClientID("");
    setCredentialSecret("");
    setCredentialSaveConfirmed(false);
    setCredentialSaveOptions(null);
  }

  async function loadCredentialStatus() {
    setCredentialSlotBusy(true);
    setCredentialSlotError("");
    try {
      const response = await fetcher("/api/v1/finance/plaid/sandbox-credentials/status", { credentials: "same-origin", cache: "no-store" });
      const status = await readJSON<{ configured: boolean; slot: string }>(response);
      if (typeof status.configured !== "boolean" || status.slot !== "fixed Plaid Sandbox app") {
        throw new Error("BHG returned an invalid Plaid Sandbox credential slot status.");
      }
      setCredentialStatus(status.configured);
    } catch (error) {
      setCredentialStatus(null);
      setCredentialSlotError(error instanceof Error ? error.message : "The protected Plaid Sandbox credential slot is unavailable.");
    } finally {
      setCredentialSlotBusy(false);
    }
  }

  function isValidCredentialActionOptions(options: PlaidCredentialOwnerActionOptions | null, operation: "save" | "delete"): options is PlaidCredentialOwnerActionOptions {
    return !!options && typeof options.ceremony_id === "string" && options.ceremony_id.length > 0 &&
      options.action?.operation === `plaid.sandbox.credential_slot.${operation}` &&
      options.action.policy_id === "plaid-sandbox-credential-slot-v1" && options.action.policy_version === 1 &&
      typeof options.options?.publicKey?.challenge === "string" && Date.parse(options.expires_at) > Date.now();
  }

  async function prepareCredentialSave() {
    if (!credentialSaveConfirmed || !credentialClientID.trim() || !credentialSecret || credentialSlotBusy) return;
    setCredentialSlotBusy(true);
    setCredentialSlotError("");
    setCredentialSaveOptions(null);
    try {
      const response = await fetcher("/api/v1/finance/plaid/sandbox-credentials/save/options", {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          client_id_base64: encodeCredentialField(credentialClientID.trim()),
          secret_base64: encodeCredentialField(credentialSecret),
          confirm_exact_sandbox_slot_save: true,
        }),
      });
      const options = await readJSON<PlaidCredentialOwnerActionOptions>(response);
      if (!isValidCredentialActionOptions(options, "save")) throw new Error("BHG did not return a fresh exact-action challenge for the fixed Plaid Sandbox slot.");
      setCredentialSaveOptions(options);
    } catch (error) {
      clearCredentialInputs();
      setCredentialSlotError(error instanceof Error ? error.message : "The exact Plaid Sandbox credential action could not be prepared.");
    } finally {
      setCredentialSlotBusy(false);
    }
  }

  async function completeCredentialSave() {
    const options = credentialSaveOptions;
    if (!isValidCredentialActionOptions(options, "save") || !credentialSaveConfirmed || !credentialClientID.trim() || !credentialSecret || credentialSlotBusy) return;
    setCredentialSlotBusy(true);
    setCredentialSlotError("");
    try {
      if (!window.PublicKeyCredential || !navigator.credentials) throw new Error("This packaged browser does not expose Windows Security verification. No credential was saved.");
      const credential = await getOwnerWebAuthnCredential(navigator.credentials, prepareOwnerRequestOptions(options.options.publicKey));
      const response = await fetcher("/api/v1/finance/plaid/sandbox-credentials/save/complete", {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          action_id: options.action.action_id,
          ceremony_id: options.ceremony_id,
          assertion: serializeOwnerWebAuthnCredential(credential),
          client_id_base64: encodeCredentialField(credentialClientID.trim()),
          secret_base64: encodeCredentialField(credentialSecret),
        }),
      });
      await readJSON(response);
      clearCredentialInputs();
      setCredentialStatus(true);
      setCredentialSlotError("");
    } catch (error) {
      clearCredentialInputs();
      setCredentialSaveOptions(null);
      setCredentialSlotError(error instanceof Error ? `${error.message} Credential fields were cleared; check the slot status before trying again.` : "The save result is uncertain; fields were cleared. Check slot status before retrying.");
    } finally {
      setCredentialSlotBusy(false);
    }
  }

  async function prepareCredentialDelete() {
    if (!credentialDeleteConfirmed || !credentialStatus || credentialSlotBusy) return;
    setCredentialSlotBusy(true);
    setCredentialSlotError("");
    setCredentialDeleteOptions(null);
    try {
      const response = await fetcher("/api/v1/finance/plaid/sandbox-credentials/delete/options", {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirm_exact_sandbox_slot_delete: true }),
      });
      const options = await readJSON<PlaidCredentialOwnerActionOptions>(response);
      if (!isValidCredentialActionOptions(options, "delete")) throw new Error("BHG did not return a fresh exact-action challenge for deleting the Plaid Sandbox credential slot.");
      setCredentialDeleteOptions(options);
    } catch (error) {
      setCredentialDeleteConfirmed(false);
      setCredentialSlotError(error instanceof Error ? error.message : "The exact Plaid Sandbox credential deletion could not be prepared.");
    } finally {
      setCredentialSlotBusy(false);
    }
  }

  async function completeCredentialDelete() {
    const options = credentialDeleteOptions;
    if (!isValidCredentialActionOptions(options, "delete") || !credentialDeleteConfirmed || !credentialStatus || credentialSlotBusy) return;
    setCredentialSlotBusy(true);
    setCredentialSlotError("");
    try {
      if (!window.PublicKeyCredential || !navigator.credentials) throw new Error("This packaged browser does not expose Windows Security verification. No credential was deleted.");
      const credential = await getOwnerWebAuthnCredential(navigator.credentials, prepareOwnerRequestOptions(options.options.publicKey));
      const response = await fetcher("/api/v1/finance/plaid/sandbox-credentials/delete/complete", {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          action_id: options.action.action_id,
          ceremony_id: options.ceremony_id,
          assertion: serializeOwnerWebAuthnCredential(credential),
        }),
      });
      await readJSON(response);
      setCredentialStatus(false);
      setCredentialDeleteConfirmed(false);
      setCredentialDeleteOptions(null);
      setCredentialSlotError("");
    } catch (error) {
      setCredentialDeleteOptions(null);
      setCredentialSlotError(error instanceof Error ? error.message : "The deletion result is uncertain; check the slot status before retrying.");
    } finally {
      setCredentialSlotBusy(false);
    }
  }

  async function loadItems(preferredItemID = selectedItemID) {
    const response = await fetcher("/api/v1/finance/plaid/items", { credentials: "same-origin", cache: "no-store" });
    const payload = await readJSON<{ items: unknown }>(response);
    if (!Array.isArray(payload.items) || !payload.items.every(isItem)) throw new Error("The protected Plaid item list had an invalid response.");
    const nextItems = payload.items;
    setItems(nextItems);
    setSavedConnectionsRead(true);
    const nextSelected = nextItems.some((item) => item.item_id === preferredItemID) ? preferredItemID : nextItems[0]?.item_id ?? "";
    setSelectedItemID(nextSelected);
    return nextSelected;
  }

  async function loadTransactions(itemID: string) {
    if (!itemID) {
      setTransactions([]);
      return;
    }
    const response = await fetcher(`/api/v1/finance/plaid/items/${encodeURIComponent(itemID)}/transactions`, {
      credentials: "same-origin", cache: "no-store",
    });
    const payload = await readJSON<unknown>(response);
    if (!isTransactionsResponse(payload, itemID)) throw new Error("The protected Plaid transaction view had an invalid response.");
    setTransactions(payload.transactions);
  }

  async function readSavedConnections() {
    setLoading(true);
    setMessage("");
    try {
      const itemID = await loadItems("");
      if (itemID) await loadTransactions(itemID);
      else setTransactions([]);
      setMessage("Saved Plaid Sandbox connections were loaded from protected local storage.");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "The protected Plaid item list is unavailable.");
    } finally {
      setLoading(false);
    }
  }

  async function connect() {
    setLoading(true);
    setMessage("");
    try {
      const response = await fetcher("/api/v1/finance/plaid/link-token", {
        method: "POST", credentials: "same-origin", cache: "no-store",
      });
      const link = await readJSON<{ link_token: string }>(response);
      if (typeof link.link_token !== "string" || link.link_token.length < 12 || link.link_token.length > 4096) {
        throw new Error("BHG received an invalid Plaid Link token.");
      }
      const plaidLink = await loadPlaidLink();
      setLoading(false);
      plaidLink.create({
        token: link.link_token,
        onExit: (error) => {
          if (error?.error_message) setMessage("Plaid Link closed before the selected account was connected.");
        },
        onSuccess: (publicToken) => {
          void (async () => {
            setLoading(true);
            try {
              const exchanged = await fetcher("/api/v1/finance/plaid/public-token/exchange", {
                method: "POST", credentials: "same-origin", cache: "no-store",
                headers: { "Content-Type": "application/json" }, body: JSON.stringify({ public_token: publicToken }),
              });
              const result = await readJSON<{ item_id: string }>(exchanged);
              if (!isPlaidItemID(result.item_id)) {
                throw new Error("Plaid returned an invalid protected Item reference.");
              }
              const sync = await fetcher(`/api/v1/finance/plaid/items/${encodeURIComponent(result.item_id)}/sync`, {
                method: "POST", credentials: "same-origin", cache: "no-store",
              });
              await readJSON(sync);
              const nextItemID = await loadItems(result.item_id);
              if (nextItemID) await loadTransactions(nextItemID);
              setMessage("The selected account was connected and its first complete transaction batch was saved.");
            } catch (error) {
              setMessage(error instanceof Error ? error.message : "The protected Plaid connection could not be completed.");
            } finally {
              setLoading(false);
            }
          })();
        },
      }).open();
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Plaid Sandbox connection could not start.");
      setLoading(false);
    }
  }

  async function syncSelectedItem() {
    if (!selectedItemID) return;
    setLoading(true);
    setMessage("");
    try {
      const response = await fetcher(`/api/v1/finance/plaid/items/${encodeURIComponent(selectedItemID)}/sync`, {
        method: "POST", credentials: "same-origin", cache: "no-store",
      });
      const result = await readJSON<{ page_count: number; added_count: number; modified_count: number; removed_count: number }>(response);
      await loadItems(selectedItemID);
      await loadTransactions(selectedItemID);
      setMessage(`Saved a complete ${result.page_count}-page update: ${result.added_count} added, ${result.modified_count} modified, ${result.removed_count} removed.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Plaid sync failed before a complete batch could be applied.");
    } finally {
      setLoading(false);
    }
  }

  async function forget(itemID: string) {
    setLoading(true);
    setMessage("");
    try {
      const response = await fetcher(`/api/v1/finance/plaid/items/${encodeURIComponent(itemID)}/forget`, {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { "Content-Type": "application/json" }, body: JSON.stringify({ confirm_local_forget: true }),
      });
      await readJSON(response);
      setConfirmForgetItemID("");
      const nextItemID = await loadItems("");
      await loadTransactions(nextItemID);
      setMessage("BHG removed the local token, transaction rows, tombstones and sync cursor. Revoke Plaid access separately in your bank/Plaid settings.");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "The local Plaid Item could not be forgotten.");
    } finally {
      setLoading(false);
    }
  }

  return (
    <section className="plaid-owner-flow" aria-labelledby="plaid-owner-flow-title">
      <div className="plaid-owner-flow__heading">
        <div><p className="wb-overline">PLAID SANDBOX · TEST DATA ONLY</p><h4 id="plaid-owner-flow-title">Try a test account connection</h4></div>
        <span className="plaid-owner-flow__badge">Owner session required</span>
      </div>
      <p className="plaid-owner-flow__disclosure">This Sandbox flow uses Plaid test institutions and synthetic transactions; it does not connect a real bank or Chime account. With your confirmation, Plaid Link requests Transactions and up to 30 days of test history. BHG stores the Sandbox Item token and complete added/modified/removed updates in its protected local store. This flow does not move money, send payments, or expose account/transaction IDs to this screen.</p>
      <details className="plaid-owner-flow__credentials">
        <summary>Set up the protected Plaid Sandbox credential slot</summary>
        <p>Enter credentials from your Plaid Sandbox dashboard. BHG binds the slot to this owner and Sandbox only. Saving requires Windows Security and makes no provider request; the credential values are never returned to this screen.</p>
        <div className="plaid-owner-flow__actions">
          <button type="button" className="wb-button secondary" onClick={() => void loadCredentialStatus()} disabled={credentialSlotBusy}>{credentialSlotBusy ? "Working…" : "Check saved Sandbox credential status"}</button>
          {credentialStatus !== null && <span role="status">{credentialStatus ? "Protected Sandbox credentials are configured." : "No protected Sandbox credentials are configured."}</span>}
        </div>
        <label>Plaid Sandbox client ID<input type="password" autoComplete="off" spellCheck={false} value={credentialClientID} onChange={(event) => setCredentialClientID(event.currentTarget.value)} disabled={credentialSlotBusy} /></label>
        <label>Plaid Sandbox secret<input type="password" autoComplete="new-password" spellCheck={false} value={credentialSecret} onChange={(event) => setCredentialSecret(event.currentTarget.value)} disabled={credentialSlotBusy} /></label>
        <label className="plaid-owner-flow__confirm-choice"><input type="checkbox" checked={credentialSaveConfirmed} onChange={(event) => { setCredentialSaveConfirmed(event.currentTarget.checked); setCredentialSaveOptions(null); }} disabled={credentialSlotBusy} /><span>I confirm these are Plaid Sandbox credentials and approve preparing this exact protected local slot.</span></label>
        <button type="button" className="wb-button secondary" onClick={() => void prepareCredentialSave()} disabled={credentialSlotBusy || !credentialSaveConfirmed || !credentialClientID.trim() || !credentialSecret}>Prepare protected save</button>
        {credentialSaveOptions && <div className="plaid-owner-flow__confirm" role="group" aria-label="Review Plaid Sandbox credential save">
          <p>Review: Windows Security will verify saving these values to the fixed Plaid Sandbox app slot for this owner. No production endpoint or institution scope can be selected here.</p>
          <button type="button" className="wb-button primary" onClick={() => void completeCredentialSave()} disabled={credentialSlotBusy}>Verify and save with Windows Security</button>
          <button type="button" className="wb-button text-button" onClick={clearCredentialInputs} disabled={credentialSlotBusy}>Cancel and clear fields</button>
        </div>}
        {credentialStatus && <>
          <label className="plaid-owner-flow__confirm-choice"><input type="checkbox" checked={credentialDeleteConfirmed} onChange={(event) => { setCredentialDeleteConfirmed(event.currentTarget.checked); setCredentialDeleteOptions(null); }} disabled={credentialSlotBusy} /><span>I confirm preparing deletion of this fixed Sandbox credential slot. Old database pages or backups may retain prior copies until their retention ends.</span></label>
          <button type="button" className="wb-button text-button" onClick={() => void prepareCredentialDelete()} disabled={credentialSlotBusy || !credentialDeleteConfirmed}>Prepare protected deletion</button>
        </>}
        {credentialDeleteOptions && <div className="plaid-owner-flow__confirm" role="group" aria-label="Review Plaid Sandbox credential deletion">
          <p>This removes the current credential slot only. It does not revoke Plaid Items or securely erase previous database pages and backups.</p>
          <button type="button" className="wb-button secondary" onClick={() => void completeCredentialDelete()} disabled={credentialSlotBusy}>Verify deletion with Windows Security</button>
          <button type="button" className="wb-button text-button" onClick={() => setCredentialDeleteOptions(null)} disabled={credentialSlotBusy}>Cancel deletion</button>
        </div>}
        {credentialSlotError && <p className="plaid-owner-flow__message" role="alert">{credentialSlotError}</p>}
      </details>
      <div className="plaid-owner-flow__actions">
        <button type="button" className="wb-button primary" onClick={() => void connect()} disabled={loading}>
          {loading ? "Working…" : "Choose a test institution in Plaid Link"}
        </button>
        {!savedConnectionsRead && <button type="button" className="wb-button secondary" onClick={() => void readSavedConnections()} disabled={loading}>Load saved test connections</button>}
        {selectedItemID && <button type="button" className="wb-button secondary" onClick={() => void syncSelectedItem()} disabled={loading}>Refresh selected account</button>}
      </div>
      {message && <p className="plaid-owner-flow__message" role="status">{message}</p>}
      {items.length > 0 && <div className="plaid-owner-flow__item-list" aria-label="Saved Plaid Items">
        <label>Saved connection
          <select value={selectedItemID} onChange={(event) => {
            const itemID = event.currentTarget.value;
            setSelectedItemID(itemID);
            void loadTransactions(itemID).catch((error: unknown) => setMessage(error instanceof Error ? error.message : "The saved activity is unavailable."));
          }}>
            {items.map((item) => <option key={item.item_id} value={item.item_id}>Plaid Item · revision {item.sync_revision}</option>)}
          </select>
        </label>
        {selectedItemID && <button type="button" className="wb-button text-button" onClick={() => setConfirmForgetItemID(selectedItemID)} disabled={loading}>Forget this local connection</button>}
      </div>}
      {confirmForgetItemID && <div className="plaid-owner-flow__confirm" role="alertdialog" aria-label="Confirm local Plaid data removal">
        <p>Remove the selected Item token, saved transactions and cursor from BHG? This does not revoke access at the bank or with Plaid.</p>
        <button type="button" className="wb-button text-button" onClick={() => setConfirmForgetItemID("")} disabled={loading}>Keep connection</button>
        <button type="button" className="wb-button secondary" onClick={() => void forget(confirmForgetItemID)} disabled={loading}>Confirm local removal</button>
      </div>}
      {selectedItemID && <div className="plaid-owner-flow__transactions" aria-label="Saved transaction activity">
        {transactions.length === 0 ? <p>No saved transactions for this Item yet.</p> : transactions.map((transaction, index) => (
          <article className="plaid-owner-flow__transaction" key={`${transaction.date}-${transaction.amount}-${index}`}>
            <div><strong>{transaction.merchant_name || transaction.name}</strong><time>{transaction.date}</time></div>
            <span>{formatMoney(transaction.amount, transaction.currency_code)}{transaction.pending ? " · pending" : ""}</span>
          </article>
        ))}
      </div>}
      <p className="plaid-owner-flow__boundary">Provider data is periodic, not real-time. Disconnecting or forgetting locally does not prove provider-side access revocation or delete external copies.</p>
    </section>
  );
}

export default PlaidSandboxOwnerFlowPanel;
