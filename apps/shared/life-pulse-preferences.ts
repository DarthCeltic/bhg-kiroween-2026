import { verifyProtectedOwnerSession } from "./accepted-plan-persistence.ts";

export type SavedLifePulseTopic = { category: string; term: string };
export type LifePulsePreferencePayload = { schema_version: 1; topics: SavedLifePulseTopic[] };
export type LifePulsePreferenceSnapshot = {
  owner_binding: string;
  store_id: string;
  store_revision: number;
  preference_revision: number;
  digest?: string;
  preferences?: LifePulsePreferencePayload;
};
export type LifePulsePreferenceWriteResult = {
  snapshot: LifePulsePreferenceSnapshot;
  receipt: { owner_binding: string; store_id: string; committed_store_revision: number; preference_revision: number; digest: string };
};
export type LifePulsePreferenceForgetResult = {
  owner_binding: string;
  store_id: string;
  store_revision: number;
  removed: boolean;
  absent_from_store: boolean;
  backups_inspected: boolean;
  complete: boolean;
};

const categories = new Set([
  "sports", "politics", "news", "local", "world", "business", "technology", "science", "culture", "entertainment",
  "health", "food", "arts", "education", "travel", "environment", "weather", "public-safety", "consumer", "hobbies", "other",
]);
const termPattern = /^[\p{L}\p{N}][\p{L}\p{N} .'&/-]{0,79}$/u;

function isRevision(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

export function isLifePulsePreferencePayload(value: unknown): value is LifePulsePreferencePayload {
  if (!value || typeof value !== "object") return false;
  const preferences = value as Partial<LifePulsePreferencePayload>;
  if (preferences.schema_version !== 1 || !Array.isArray(preferences.topics) || preferences.topics.length < 1 || preferences.topics.length > 32) return false;
  const seen = new Set<string>();
  for (const topic of preferences.topics) {
    if (!topic || typeof topic !== "object" || typeof topic.category !== "string" || typeof topic.term !== "string"
      || !categories.has(topic.category) || topic.term !== topic.term.trim() || topic.term !== topic.term.replaceAll(/\s+/gu, " ")
      || !termPattern.test(topic.term)) return false;
    const key = `${topic.category.toLocaleLowerCase()}\u0000${topic.term.toLocaleLowerCase()}`;
    if (seen.has(key)) return false;
    seen.add(key);
  }
  return true;
}

function parseLifePulsePreferenceSnapshot(value: unknown): LifePulsePreferenceSnapshot {
  if (!value || typeof value !== "object") throw new Error("BHG returned an invalid saved-interest record.");
  const snapshot = value as Partial<LifePulsePreferenceSnapshot>;
  if (typeof snapshot.owner_binding !== "string" || !/^owner:[a-f0-9]{64}$/u.test(snapshot.owner_binding)
    || typeof snapshot.store_id !== "string" || !/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/u.test(snapshot.store_id)
    || !isRevision(snapshot.store_revision) || !isRevision(snapshot.preference_revision)) {
    throw new Error("BHG returned an invalid saved-interest revision.");
  }
  if (snapshot.preferences === undefined) {
    if (snapshot.preference_revision !== 0 || snapshot.digest !== undefined) throw new Error("BHG returned an inconsistent empty saved-interest record.");
    return snapshot as LifePulsePreferenceSnapshot;
  }
  if (!isLifePulsePreferencePayload(snapshot.preferences) || snapshot.preference_revision === 0
    || typeof snapshot.digest !== "string" || !/^[a-f0-9]{64}$/u.test(snapshot.digest)) {
    throw new Error("BHG returned an invalid saved-interest payload.");
  }
  return snapshot as LifePulsePreferenceSnapshot;
}

async function readError(response: Response, fallback: string): Promise<Error> {
  try {
    const body = await response.json() as { error?: unknown };
    if (typeof body.error === "string" && body.error.trim()) return new Error(body.error);
  } catch { /* Keep the stable status message. */ }
  return new Error(fallback);
}

async function requireOwnerSession(fetcher: typeof fetch): Promise<void> {
  if (!await verifyProtectedOwnerSession(fetcher)) throw new Error("Verify the current BHG owner session before using saved interests.");
}

export async function loadProtectedLifePulsePreferences(fetcher: typeof fetch = fetch): Promise<LifePulsePreferenceSnapshot> {
  await requireOwnerSession(fetcher);
  const response = await fetcher("/api/v1/life-pulse/preferences", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) throw await readError(response, "Saved interests are unavailable in this BHG runtime.");
  return parseLifePulsePreferenceSnapshot(await response.json());
}

export async function saveProtectedLifePulsePreferences(
  baseline: LifePulsePreferenceSnapshot,
  preferences: LifePulsePreferencePayload,
  fetcher: typeof fetch = fetch,
): Promise<LifePulsePreferenceSnapshot> {
  if (!isLifePulsePreferencePayload(preferences)) throw new Error("Add one to thirty-two valid interest phrases before saving.");
  await requireOwnerSession(fetcher);
  const response = await fetcher("/api/v1/life-pulse/preferences", {
    method: "PUT", credentials: "same-origin", headers: { "Content-Type": "application/json", Accept: "application/json" }, cache: "no-store",
    body: JSON.stringify({ expected_store_id: baseline.store_id, expected_store_revision: baseline.store_revision,
      expected_preference_revision: baseline.preference_revision, preferences }),
  });
  if (!response.ok) throw await readError(response, "Saved interests could not be verified after writing.");
  const result = await response.json() as Partial<LifePulsePreferenceWriteResult>;
  const snapshot = parseLifePulsePreferenceSnapshot(result.snapshot);
  const receipt = result.receipt;
  if (!receipt || receipt.owner_binding !== baseline.owner_binding || receipt.store_id !== baseline.store_id
    || receipt.committed_store_revision !== baseline.store_revision + 1 || receipt.preference_revision !== baseline.preference_revision + 1
    || receipt.digest !== snapshot.digest || snapshot.owner_binding !== baseline.owner_binding || snapshot.store_id !== baseline.store_id
    || snapshot.store_revision < receipt.committed_store_revision || snapshot.preference_revision !== receipt.preference_revision
    || JSON.stringify(snapshot.preferences) !== JSON.stringify(preferences)) {
    throw new Error("BHG saved-interest readback did not match the phrases you reviewed.");
  }
  return snapshot;
}

export async function forgetProtectedLifePulsePreferences(
  baseline: LifePulsePreferenceSnapshot,
  fetcher: typeof fetch = fetch,
): Promise<LifePulsePreferenceSnapshot> {
  if (!baseline.preferences) throw new Error("Load a saved-interest record before removing it.");
  await requireOwnerSession(fetcher);
  const response = await fetcher("/api/v1/life-pulse/preferences", {
    method: "DELETE", credentials: "same-origin", headers: { "Content-Type": "application/json", Accept: "application/json" }, cache: "no-store",
    body: JSON.stringify({ expected_store_id: baseline.store_id, expected_store_revision: baseline.store_revision,
      expected_preference_revision: baseline.preference_revision }),
  });
  if (!response.ok) throw await readError(response, "Saved interests could not be removed from the current BHG store.");
  const result = await response.json() as Partial<LifePulsePreferenceForgetResult>;
  if (result.owner_binding !== baseline.owner_binding || result.store_id !== baseline.store_id
    || !isRevision(result.store_revision) || result.store_revision <= baseline.store_revision
    || result.removed !== true || result.absent_from_store !== true || result.backups_inspected !== false || result.complete !== false) {
    throw new Error("BHG could not verify the scope of saved-interest removal.");
  }
  return { owner_binding: baseline.owner_binding, store_id: baseline.store_id, store_revision: result.store_revision,
    preference_revision: 0 };
}
