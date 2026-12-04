import { verifyProtectedOwnerSession } from "./accepted-plan-persistence";
import { isPlaidItemID } from "./plaid-item-id";

export type LifePulsePlaidItem = {
  itemID: string;
  tokenGeneration: number;
  syncRevision: number;
  pageCount: number;
};

export type LifePulsePlaidTransactionDescription = {
  id: string;
  description: string;
  state: "pending" | "posted";
};

export type LifePulsePlaidTransactionContext = LifePulsePlaidItem & {
  projectionSHA256: string;
  items: LifePulsePlaidTransactionDescription[];
};

const MAX_ITEMS = 100;
const MAX_TRANSACTIONS_PER_ITEM = 500;

type PlaidItemResponse = {
  item_id: string;
  token_generation: number;
  sync_revision: number;
  page_count: number;
  last_synced_at?: string;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasOnlyKeys(value: Record<string, unknown>, required: string[], optional: string[] = []): boolean {
  return required.every((key) => Object.prototype.hasOwnProperty.call(value, key)) &&
    Object.keys(value).every((key) => required.includes(key) || optional.includes(key));
}

function isRevision(value: unknown, minimum = 0): value is number {
  return Number.isSafeInteger(value) && Number(value) >= minimum;
}

function isPlaidItem(value: unknown): value is PlaidItemResponse {
  if (!isRecord(value) || !hasOnlyKeys(value,
    ["item_id", "token_generation", "sync_revision", "page_count"], ["last_synced_at"])) return false;
  return isPlaidItemID(value.item_id) &&
    isRevision(value.token_generation, 1) && isRevision(value.sync_revision) &&
    isRevision(value.page_count) && Number(value.page_count) <= 100_000 &&
    (value.last_synced_at === undefined || typeof value.last_synced_at === "string" &&
      Number.isFinite(Date.parse(value.last_synced_at)));
}

function samePlaidItem(left: LifePulsePlaidItem, right: LifePulsePlaidItem): boolean {
  return left.itemID === right.itemID && left.tokenGeneration === right.tokenGeneration &&
    left.syncRevision === right.syncRevision;
}

async function requestPlaidItemIndex(fetcher: typeof fetch): Promise<LifePulsePlaidItem[]> {
  const response = await fetcher("/api/v1/finance/plaid/items", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) throw new Error("Saved Plaid Sandbox sources are unavailable to this owner session.");
  let value: unknown;
  try { value = await response.json(); }
  catch { throw new Error("BHG returned an invalid Plaid Sandbox source index."); }
  if (!isRecord(value) || !hasOnlyKeys(value, ["items"]) || !Array.isArray(value.items) || value.items.length > MAX_ITEMS ||
    !value.items.every(isPlaidItem)) throw new Error("BHG returned an invalid Plaid Sandbox source index.");
  const items = value.items as PlaidItemResponse[];
  if (new Set(items.map((item) => item.item_id)).size !== items.length) {
    throw new Error("BHG returned duplicate Plaid Sandbox source references.");
  }
  return items.map((item) => ({
    itemID: item.item_id,
    tokenGeneration: item.token_generation,
    syncRevision: item.sync_revision,
    pageCount: item.page_count,
  }));
}

export async function loadLifePulsePlaidItemIndex(fetcher: typeof fetch = fetch): Promise<LifePulsePlaidItem[]> {
  if (!await verifyProtectedOwnerSession(fetcher)) {
    throw new Error("Verify the current BHG owner session before loading Plaid Sandbox context.");
  }
  return requestPlaidItemIndex(fetcher);
}

function validPlaidTransaction(value: unknown): value is Record<string, unknown> {
  if (!isRecord(value) || !hasOnlyKeys(value,
    ["date", "name", "amount", "currency_code", "pending"], ["merchant_name", "authorized_date"])) return false;
  return typeof value.date === "string" && /^\d{4}-\d{2}-\d{2}$/u.test(value.date) &&
    typeof value.name === "string" && value.name.trim().length > 0 && value.name.length <= 240 &&
    typeof value.amount === "string" && value.amount.length <= 32 &&
    typeof value.currency_code === "string" && /^[A-Z]{3}$/u.test(value.currency_code) &&
    typeof value.pending === "boolean" &&
    (value.merchant_name === undefined || typeof value.merchant_name === "string" && value.merchant_name.length <= 160) &&
    (value.authorized_date === undefined || typeof value.authorized_date === "string" && /^\d{4}-\d{2}-\d{2}$/u.test(value.authorized_date));
}

async function sha256(value: string): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new Error("Local context verification is unavailable in this browser.");
  const bytes = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(bytes), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export async function loadLifePulsePlaidTransactionContext(
  expectedItem: LifePulsePlaidItem,
  fetcher: typeof fetch = fetch,
): Promise<LifePulsePlaidTransactionContext> {
  if (!await verifyProtectedOwnerSession(fetcher)) {
    throw new Error("Verify the current BHG owner session before opening Plaid Sandbox transaction descriptions.");
  }
  const before = await requestPlaidItemIndex(fetcher);
  const currentBefore = before.find((item) => item.itemID === expectedItem.itemID);
  if (!currentBefore || !samePlaidItem(currentBefore, expectedItem)) {
    throw new Error("The selected Plaid Sandbox source changed. Reload its index and review it before opening transactions.");
  }

  const response = await fetcher(`/api/v1/finance/plaid/items/${encodeURIComponent(expectedItem.itemID)}/transactions`, {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) throw new Error("Plaid Sandbox transaction descriptions are unavailable to this owner session.");
  let value: unknown;
  try { value = await response.json(); }
  catch { throw new Error("BHG returned an invalid Plaid Sandbox transaction projection."); }
  if (!isRecord(value) || !hasOnlyKeys(value, ["item_id", "sync_revision", "transactions"]) ||
    value.item_id !== expectedItem.itemID || value.sync_revision !== expectedItem.syncRevision ||
    !Array.isArray(value.transactions) || value.transactions.length > 10_000 || !value.transactions.every(validPlaidTransaction)) {
    throw new Error("The Plaid Sandbox transaction source changed or returned an invalid projection.");
  }
  if (value.transactions.length > MAX_TRANSACTIONS_PER_ITEM) {
    throw new Error("This Plaid Sandbox source exceeds the local context limit. No partial transactions were selected.");
  }

  const items = value.transactions.map((transaction, index) => {
    const name = String(transaction.name).trim().replaceAll(/\s+/g, " ");
    const merchant = typeof transaction.merchant_name === "string" ? transaction.merchant_name.trim().replaceAll(/\s+/g, " ") : "";
    const description = merchant && !name.toLocaleLowerCase().includes(merchant.toLocaleLowerCase())
      ? `${merchant} · ${name}` : name;
    if (description.length > 280 || /[\u0000-\u001f\u007f-\u009f]/u.test(description)) {
      throw new Error("A Plaid Sandbox description cannot be safely used as local context.");
    }
    return {
      id: `${expectedItem.itemID}:${index}`,
      description,
      state: transaction.pending === true ? "pending" as const : "posted" as const,
    };
  });
  const projectionSHA256 = await sha256(JSON.stringify(items));

  const after = await requestPlaidItemIndex(fetcher);
  const currentAfter = after.find((item) => item.itemID === expectedItem.itemID);
  if (!currentAfter || !samePlaidItem(currentAfter, expectedItem)) {
    throw new Error("The Plaid Sandbox source changed while its transaction descriptions were opened. Reload it before searching.");
  }
  return { ...expectedItem, projectionSHA256, items };
}

export async function revalidateLifePulsePlaidTransactionContexts(
  contexts: Record<string, LifePulsePlaidTransactionContext>,
  selected: Record<string, boolean>,
  fetcher: typeof fetch = fetch,
): Promise<void> {
  const selectedItemIDs = Object.values(contexts)
    .filter((context) => context.items.some((item) => selected[item.id]))
    .map((context) => context.itemID);
  if (selectedItemIDs.length === 0) return;

  const currentItems = await loadLifePulsePlaidItemIndex(fetcher);
  for (const itemID of selectedItemIDs) {
    const before = contexts[itemID];
    const current = currentItems.find((item) => item.itemID === itemID);
    if (!before || !current || !samePlaidItem(before, current)) {
      throw new Error("A selected Plaid Sandbox source changed. Its descriptions were cleared; reload and review before searching.");
    }
    const fresh = await loadLifePulsePlaidTransactionContext(current, fetcher);
    if (fresh.projectionSHA256 !== before.projectionSHA256 || fresh.items.length !== before.items.length) {
      throw new Error("A selected Plaid Sandbox transaction changed. Its descriptions were cleared; reload and review before searching.");
    }
  }
}
